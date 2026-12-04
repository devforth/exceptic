package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/platform/logging"
	"github.com/devforth/exceptic/internal/sentry"
	"github.com/devforth/exceptic/internal/storage/database"
	"github.com/devforth/exceptic/internal/storage/store"
)

// Pipeline stores envelopes through the inbox: its handler accepts them,
// processors parse them, one writer stores them.
type Pipeline struct {
	handler *Handler
	store   *database.Store
	sink    StoreSink // maps parsed events and logs to records and reports them
	logger  *slog.Logger

	// MaxInboxBytes is the queue in memory; what does not fit goes to disk up
	// to MaxDiskInboxBytes (0: never), and beyond both new envelopes get 429.
	MaxInboxBytes     int64
	MaxDiskInboxBytes int64
	// MaxDatabaseBytes: the size limit (0: off), which full holds.
	MaxDatabaseBytes int64
	wasFull          atomic.Bool
	// BatchSize, BatchBytes and BatchWait bound one write, BacklogWait over a tenth of the
	// memory bound; while a cleanup deletes, CleaningBatch envelopes and a quarter of BatchBytes.
	BatchSize     int
	BatchBytes    int
	BatchWait     time.Duration
	BacklogWait   time.Duration
	CleaningBatch int
	// ParseBytes bounds the inbox bytes of the envelopes being parsed or waiting for the writer.
	ParseBytes int64
	// LogsPerMessage caps the copies of a repeated log message (0: none).
	LogsPerMessage int
	// EventsPerIssue caps the events an issue stores a minute (0: none).
	EventsPerIssue int

	stored atomic.Int64 // envelopes stored since start
	rate   storeRate    // bytes stored per second, for the Retry-After of the queue's refusals
	now    func() time.Time
	// withData are the projects with an issue or a log, read every shareRefresh (inboxShare).
	withData atomic.Pointer[map[int]bool]
	// diskInFlight holds the inbox collection's entries handed out and not stored yet.
	diskInFlight sync.Map

	// progress is closed and replaced when the writer ends a batch; writing is set during one.
	progressMutex sync.Mutex
	progress      chan struct{}
	writing       bool
}

// processed is a parsed entry; events match Envelope.Events in order.
type processed struct {
	database.Envelope
	project config.Project
	events  []*sentry.Event
}

// parseBytes is ParseBytes by default.
const parseBytes = 32 << 20

// NewPipeline builds the ingest handler, which writes to the inbox of db, and
// the pipeline that stores what it accepts while Run runs; sink maps and reports.
func NewPipeline(logger *slog.Logger, settings *config.Config, projects config.ProjectList, db *database.Store, sink StoreSink) *Pipeline {
	handler := newHandler(logger, settings, projects)
	pipeline := &Pipeline{
		handler: handler, store: db, sink: sink, logger: logger,
		MaxInboxBytes: config.MaxInboxBytes(MaxReadingBytes+parseBytes+database.EngineMemoryBytes, MaxBodyBytes), MaxDiskInboxBytes: config.MaxDiskInboxBytes(settings.Retention.MaxDatabaseBytes), LogsPerMessage: config.LogsPerMessage, EventsPerIssue: config.EventsPerIssuePerMinute, BatchSize: 512, BatchBytes: 4 << 20, BatchWait: 5 * time.Millisecond, BacklogWait: 50 * time.Millisecond, CleaningBatch: 32, ParseBytes: parseBytes,
		progress: make(chan struct{}), now: time.Now,
	}
	handler.pipeline = pipeline

	return pipeline
}

// Handler serves POST /api/{projectID}/envelope/.
func (pipeline *Pipeline) Handler() *Handler { return pipeline.handler }

// Dropped counts what ingest refused per project.
func (pipeline *Pipeline) Dropped() *DropCounter { return pipeline.handler.dropped }

// WaitStored waits until the inbox is empty and no batch is being written:
// every envelope accepted before the call is stored or dropped and reported,
// its notifications queued (sending them is asynchronous).
func (pipeline *Pipeline) WaitStored(ctx context.Context) error {
	for {
		pipeline.progressMutex.Lock()
		progress, settled := pipeline.progress, !pipeline.writing && pipeline.store.InboxBytes() == 0
		pipeline.progressMutex.Unlock()

		if settled {
			return nil
		}

		select {
		case <-progress:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// setWriting marks a batch being written; its end wakes WaitStored.
func (pipeline *Pipeline) setWriting(writing bool) {
	pipeline.progressMutex.Lock()
	defer pipeline.progressMutex.Unlock()

	pipeline.writing = writing

	if !writing {
		close(pipeline.progress)
		pipeline.progress = make(chan struct{})
	}
}

// accept keeps body in the inbox, within the queue's bounds.
func (pipeline *Pipeline) accept(project config.Project, envelope *sentry.Envelope, body []byte) (map[string]string, error) {
	limit := database.InboxLimit{Total: pipeline.MaxInboxBytes, Disk: pipeline.MaxDiskInboxBytes, Own: pipeline.inboxShare(project),
		SharedFrom: pipeline.queueBytes() * config.InboxSharesFromPercent / 100}
	_, err := pipeline.store.AppendWithin(project.ID, pipeline.handler.now(), body, limit)

	var share *database.ShareError

	switch {
	case errors.Is(err, database.ErrInboxFull):
		return nil, errInboxFull.waiting(pipeline.fullWait(database.MemorySize(body), errors.Is(err, database.ErrInboxHeld)))
	case errors.As(err, &share):
		return nil, errOverShare.waiting(pipeline.shareWait(share, database.MemorySize(body)))
	case errors.Is(err, database.ErrInboxClosed):
		return nil, errStopping
	}

	if err != nil {
		return nil, err
	}

	response := map[string]string{}

	if envelope.Header.EventID != "" {
		response["id"] = envelope.Header.EventID
	}

	return response, nil
}

// markContact records the project's first request with its key, once; a
// failure only logs, since the envelope can still be stored.
func (pipeline *Pipeline) markContact(projectID int, key string, at time.Time) {
	if _, err := pipeline.store.MarkContact(projectID, key, at); err != nil {
		pipeline.logger.Error("mark project connected", "project", projectID, "err", err)
	}
}

func (pipeline *Pipeline) Run(ctx context.Context) {
	workers := runtime.GOMAXPROCS(0)

	// Envelopes wait in the inbox; results may gather a whole batch while one is written, ParseBytes bounding their bytes.
	entries := make(chan database.InboxEntry, workers*2)
	results := make(chan processed, pipeline.BatchSize)

	budget := semaphore.NewWeighted(pipeline.ParseBytes)

	var processors sync.WaitGroup

	for range workers {
		processors.Go(func() { pipeline.processEntries(entries, results, budget) })
	}

	writerDone, sharesDone := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(sharesDone)

		pipeline.refreshShares(ctx)
	}()

	// The writer retries a failed batch until the queue is stored or the drain gave up.
	writing, stopWriting := context.WithCancel(context.Background())

	go func() {
		defer close(writerDone)

		pipeline.write(writing, results, budget)
	}()

	pipeline.dispatch(ctx, entries)
	stopTimer := pipeline.drain(stopWriting)

	close(entries)
	processors.Wait()
	close(results)
	<-writerDone
	stopTimer()
	stopWriting()
	<-sharesDone
}

// dispatch hands the memory inbox's entries and the inbox collection's (what
// did not fit in memory) a page of each in turn, until ctx ends.
func (pipeline *Pipeline) dispatch(ctx context.Context, entries chan<- database.InboxEntry) {
	var diskAfter uint64

	for {
		fromMemory, ok := pipeline.handMemory(ctx, entries)

		if !ok {
			return
		}

		fromDisk, ok := pipeline.handDisk(ctx, entries, &diskAfter)

		if !ok {
			return
		}

		if fromMemory+fromDisk > 0 {
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-pipeline.store.InboxReady():
		}
	}
}

// drain spills the queue not taken to disk and waits for the rest, at most config.DrainTime; the writer
// stops at that deadline, or at once when the rest was not stored by then (stopTimer ends the wait).
func (pipeline *Pipeline) drain(stopWriting context.CancelFunc) (stopTimer func() bool) {
	deadline := time.Now().Add(config.DrainTime)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)

	defer cancel()

	pipeline.store.CloseInbox()
	// A compaction cannot be cut short; the last batches go past it.
	pipeline.store.EndHolds()

	if spilled, err := pipeline.store.SpillInbox(); err != nil {
		pipeline.logger.Error("queue not written to disk at shutdown", "err", err)
	} else if spilled > 0 {
		pipeline.logger.Info("queue written to disk, stored at the next start", "bytes", spilled)
	}

	for pipeline.store.MemoryInboxBytes() > 0 && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Millisecond):
		}
	}

	if ctx.Err() != nil {
		stopWriting()
	}

	// The inbox collection's entries in flight (not in MemoryInboxBytes) are stored until the deadline.
	return time.AfterFunc(time.Until(deadline), stopWriting).Stop
}

func (pipeline *Pipeline) hand(ctx context.Context, entries chan<- database.InboxEntry, entry database.InboxEntry) bool {
	select {
	case entries <- entry:
		return true
	case <-ctx.Done():
		return false
	}
}

// handMemory hands a page of the memory inbox; false once ctx ended (what
// was not handed goes back to the queue).
func (pipeline *Pipeline) handMemory(ctx context.Context, entries chan<- database.InboxEntry) (int, bool) {
	taken := pipeline.store.TakeInbox(pipeline.BatchSize)

	for index, entry := range taken {
		if !pipeline.hand(ctx, entries, entry) {
			pipeline.store.ReturnInbox(taken[index:])

			return index, false
		}
	}

	return len(taken), ctx.Err() == nil
}

// handDisk hands up to a page of the inbox collection's entries not in flight,
// going on from after and from the start again once at its end.
func (pipeline *Pipeline) handDisk(ctx context.Context, entries chan<- database.InboxEntry, after *uint64) (int, bool) {
	if pipeline.store.DiskInboxBytes() == 0 {
		*after = 0

		return 0, true
	}

	handed, wrapped := 0, *after == 0

	for {
		pending, err := pipeline.store.Pending(*after, pipeline.BatchSize)

		if err != nil {
			pipeline.logger.Error("read inbox", "err", err)

			return handed, true
		}

		for _, entry := range pending {
			*after = entry.Sequence

			if _, busy := pipeline.diskInFlight.LoadOrStore(entry.Sequence, true); busy {
				continue
			}

			if !pipeline.hand(ctx, entries, entry) {
				pipeline.diskInFlight.Delete(entry.Sequence)

				return handed, false
			}

			handed++
		}

		switch {
		case handed > 0 || len(pending) == pipeline.BatchSize:
			if handed > 0 {
				return handed, true
			}
		case wrapped:
			*after = 0

			return 0, true
		default:
			*after, wrapped = 0, true
		}
	}
}

// processEntries reads and parses entries while their bytes fit the budget; the writer frees them.
func (pipeline *Pipeline) processEntries(entries <-chan database.InboxEntry, results chan<- processed, budget *semaphore.Weighted) {
	for entry := range entries {
		weight := pipeline.weight(entry.Size)
		_ = budget.Acquire(context.Background(), weight) // never fails: weight <= ParseBytes, no deadline

		if result, ok := pipeline.processOrDrop(entry); ok {
			results <- result
		} else {
			budget.Release(weight)
			pipeline.diskInFlight.Delete(entry.Sequence)
		}
	}
}

// weight is an envelope's share of ParseBytes; a larger one takes all of it.
func (pipeline *Pipeline) weight(size int) int64 {
	return min(int64(size), pipeline.ParseBytes)
}

// processOrDrop processes an entry; one that panics would panic again at
// every scan and start, so it is logged and only leaves the inbox.
func (pipeline *Pipeline) processOrDrop(entry database.InboxEntry) (result processed, ok bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			pipeline.logger.Error("envelope dropped: processing it panicked", "project_id", entry.ProjectID, "err", logging.PanicError(recovered))

			result, ok = processed{Envelope: inboxEnvelope(entry)}, true
		}
	}()

	return pipeline.process(entry)
}

// inboxEnvelope is what deletes an entry from the inbox, with no records yet.
func inboxEnvelope(entry database.InboxEntry) database.Envelope {
	return database.Envelope{Sequence: entry.Sequence, InboxSize: entry.Size, InboxProject: entry.ProjectID}
}

// process reads an entry's body and parses it; a malformed one only leaves the inbox.
// An entry already stored gives nothing.
func (pipeline *Pipeline) process(entry database.InboxEntry) (processed, bool) {
	body, found, err := pipeline.store.InboxBody(entry.Sequence)

	if err != nil {
		pipeline.logger.Error("read inbox", "err", err)
	}

	if !found {
		return processed{}, false
	}

	result := processed{Envelope: inboxEnvelope(entry)}
	project, ok := pipeline.handler.projects.List().ByID(entry.ProjectID)

	if !ok {
		pipeline.logger.Debug("envelope of a deleted project dropped", "project_id", entry.ProjectID)

		return result, true
	}

	result.project = project
	envelope, err := sentry.ParseEnvelope(body)

	if err != nil {
		pipeline.logger.Debug("malformed envelope dropped", "project", project.Name, "err", err)

		return result, true
	}

	events, logs, err := parseItems(pipeline.logger, project, envelope, entry.Received)

	if err != nil {
		pipeline.logger.Debug("malformed envelope dropped", "project", project.Name, "err", err)

		return result, true
	}

	for _, event := range events {
		result.Events = append(result.Events, pipeline.sink.eventRecord(project, event, entry.Received))
		result.events = append(result.events, event)
	}

	if result.Logs, err = pipeline.sink.logRecords(project, logs); err != nil {
		pipeline.logger.Debug("logs dropped", "project", project.Name, "err", err)
	}

	result.LogsPerMessage = pipeline.LogsPerMessage
	result.EventsPerIssue = pipeline.EventsPerIssue

	return result, true
}

// write commits results in batches and reports the stored events; once ctx
// ended, a batch not tried yet is lost (lose), logged once at the end.
func (pipeline *Pipeline) write(ctx context.Context, results <-chan processed, budget *semaphore.Weighted) {
	var lost lostEnvelopes

	defer lost.log(pipeline.logger)

	for first := range results {
		batch := []processed{first}
		size := first.InboxSize
		wait, most, bytes := pipeline.BatchWait, pipeline.BatchSize, pipeline.BatchBytes

		// A cleanup's batches wait for each of ours: short ones (a full batch from
		// the parsed backlog made its steps 3 times longer, waiting, under a flood).
		switch {
		case pipeline.store.Cleaning():
			most, bytes = pipeline.CleaningBatch, pipeline.BatchBytes/4
		case pipeline.store.InboxBytes() > pipeline.MaxInboxBytes/10:
			// With a backlog fuller batches rewrite each issue and its indexes once for more events.
			wait = pipeline.BacklogWait
		}

		timer := time.NewTimer(wait)

	collect:
		for len(batch) < most && size < bytes {
			select {
			case next, ok := <-results:
				if !ok {
					break collect
				}

				batch = append(batch, next)
				size += next.InboxSize
			case <-timer.C:
				break collect
			}
		}

		timer.Stop()
		pipeline.setWriting(true)
		pipeline.commit(ctx, batch, budget, &lost)
		pipeline.setWriting(false)
	}
}

// commit stores a batch, frees what its envelopes held and reports the stored events.
func (pipeline *Pipeline) commit(ctx context.Context, batch []processed, budget *semaphore.Weighted, lost *lostEnvelopes) {
	saved, stored := pipeline.storeBatch(ctx, batch)
	// Cut while written one envelope at a time, the batch stored its first ones.
	done := batch[:len(saved)]

	if !stored {
		pipeline.lose(batch[len(saved):], lost)
	}

	for _, envelope := range batch {
		budget.Release(pipeline.weight(envelope.InboxSize))
		pipeline.diskInFlight.Delete(envelope.Sequence)
	}

	if len(done) == 0 {
		return
	}

	pipeline.stored.Add(int64(len(done)))

	var bytes int64

	for _, envelope := range done {
		bytes += int64(envelope.InboxSize)
	}

	pipeline.rate.add(pipeline.now(), bytes)

	for index, envelope := range done {
		for position, result := range saved[index] {
			pipeline.report(envelope, position, result)
		}
	}
}

// lostEnvelopes counts the envelopes in memory not stored at shutdown.
type lostEnvelopes struct {
	envelopes int
	bytes     int64
}

func (lost lostEnvelopes) log(logger *slog.Logger) {
	if lost.envelopes > 0 {
		logger.Warn("envelopes being stored at shutdown lost", "envelopes", lost.envelopes, "bytes", lost.bytes, "within", config.DrainTime)
	}
}

// lose counts a batch not stored at shutdown: its entries in memory are lost,
// counted as dropped busy; those of the inbox collection are stored at the next start.
func (pipeline *Pipeline) lose(batch []processed, lost *lostEnvelopes) {
	now := pipeline.now()

	for _, envelope := range batch {
		if _, onDisk := pipeline.diskInFlight.Load(envelope.Sequence); onDisk {
			continue
		}

		lost.envelopes++
		lost.bytes += int64(envelope.InboxSize)

		if envelope.project.ID != 0 {
			pipeline.Dropped().add(envelope.project, dropBusy, dropEvents, int64(len(envelope.Events)), now)
			pipeline.Dropped().add(envelope.project, dropBusy, dropLogs, int64(len(envelope.Logs)), now)
		}
	}
}

// report reports one stored event; a panic loses only that report, not the writer.
func (pipeline *Pipeline) report(envelope processed, position int, result store.SaveResult) {
	defer func() {
		if recovered := recover(); recovered != nil {
			pipeline.logger.Error("reporting a stored event panicked", "project", envelope.project.Name, "issue_id", result.IssueID, "err", logging.PanicError(recovered))
		}
	}()

	pipeline.sink.report(envelope.project, envelope.events[position], result, envelope.Events[position].ReceivedAt)
}

// storeBatch retries every second until ctx ends (a batch after it is not tried), then it is lost. A record
// that cannot be encoded fails every retry, so the batch is then written one envelope at a time, dropping that one;
// cut by ctx, it returns the results of those stored before.
func (pipeline *Pipeline) storeBatch(ctx context.Context, batch []processed) ([][]store.SaveResult, bool) {
	if ctx.Err() != nil {
		return nil, false
	}

	envelopes := make([]database.Envelope, len(batch))

	for index, entry := range batch {
		envelopes[index] = entry.Envelope
	}

	for {
		saved, err := pipeline.store.Write(envelopes)

		if err == nil {
			return saved, true
		}

		if unencodable(err) {
			if len(batch) > 1 {
				return pipeline.storeOneByOne(ctx, batch)
			}

			return pipeline.drop(ctx, batch[0], err)
		}

		pipeline.logger.Error("store batch, will retry", "envelopes", len(batch), "err", err)

		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(time.Second):
		}
	}
}

func (pipeline *Pipeline) storeOneByOne(ctx context.Context, batch []processed) ([][]store.SaveResult, bool) {
	results := make([][]store.SaveResult, len(batch))

	for index := range batch {
		saved, stored := pipeline.storeBatch(ctx, batch[index:index+1])

		if !stored {
			return results[:index], false
		}

		results[index] = saved[0]
	}

	return results, true
}

// drop deletes the inbox entry of an envelope that cannot be stored.
func (pipeline *Pipeline) drop(ctx context.Context, entry processed, reason error) ([][]store.SaveResult, bool) {
	pipeline.logger.Error("envelope dropped: it cannot be stored", "project", entry.project.Name, "err", reason)

	empty := processed{Envelope: database.Envelope{Sequence: entry.Sequence, InboxSize: entry.InboxSize, InboxProject: entry.InboxProject}, project: entry.project}

	if _, stored := pipeline.storeBatch(ctx, []processed{empty}); !stored {
		return nil, false
	}

	return [][]store.SaveResult{nil}, true
}

// unencodable reports a record that JSON cannot encode, which no retry fixes.
func unencodable(err error) bool {
	var (
		marshaler   *json.MarshalerError
		unsupported *json.UnsupportedValueError
	)

	return errors.As(err, &marshaler) || errors.As(err, &unsupported)
}

// full is the categories the size limit closes now: logs from
// config.FullLogsPercent of it, events too from FullEventsPercent, so a flood
// faster than the cleanup cannot take the database past its limit. Closing
// and opening are logged once each.
func (pipeline *Pipeline) full() [categoryCount]bool {
	var closed [categoryCount]bool

	if pipeline.MaxDatabaseBytes == 0 {
		return closed
	}

	held := pipeline.store.HeldEstimate()
	closed[categoryLogs] = held*100 >= pipeline.MaxDatabaseBytes*config.FullLogsPercent
	closed[categoryEvents] = held*100 >= pipeline.MaxDatabaseBytes*config.FullEventsPercent

	if was := pipeline.wasFull.Swap(closed[categoryLogs]); was != closed[categoryLogs] {
		if closed[categoryLogs] {
			pipeline.logger.Warn("database full: new logs are refused until the cleanup brings the data under the limit, events too past their share",
				"held", config.FormatSize(held), "limit", config.FormatSize(pipeline.MaxDatabaseBytes), "events_from_percent", config.FullEventsPercent)
		} else {
			pipeline.logger.Info("database under its limit again: logs and events are accepted", "held", config.FormatSize(held))
		}
	}

	return closed
}
