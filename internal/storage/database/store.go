// Package database is the store (store.Store) on the kv layer: every collection is declared in schema.go.
package database

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/kv"
	"github.com/devforth/exceptic/internal/storage/store"
)

// Store is the database; time marks are also kept in memory.
type Store struct {
	db      *kv.DB
	dataDir string // empty in memory
	schema  *kv.Schema
	collections
	formatKey kv.Key
	// closedKey holds when unsynced batches were last brought to disk by a synced write of it (syncToDisk).
	closedKey kv.Key
	// olderKey holds how far older_event is filled (fillOlderEvents); olderReady once it is.
	olderKey      kv.Key
	olderReady    atomic.Bool
	issueStaleKey kv.Key

	// inboxBytes is the memory inbox's bytes; inboxProjects each project's in
	// memory and on disk (InboxBytesOf), inboxMemory its part in memory.
	inboxBytes    atomic.Int64
	inboxMutex    sync.Mutex
	inboxProjects map[int]int64
	inboxMemory   map[int]int64

	// minute is the cap of events an issue stores a minute; used only inside updates.
	minute minuteCounts

	history runHistory

	// lastUsage is the last diskUsage measured, for HeldEstimate.
	lastUsage atomic.Pointer[diskUsage]

	marksMutex sync.RWMutex
	marks      []timeMark

	// messageStart is the oldest stored sequence per log message; used only inside updates.
	messageStart map[string]uint64
	// goneProjects are deleted projects (marked in project_purge), whose events
	// and logs are no longer stored; used only inside updates.
	goneProjects map[int]bool

	// contacted is the first contact of each project (project_contact), so
	// ingest marks a project with no database access after the first time.
	contactsMutex sync.RWMutex
	contacted     map[int]time.Time

	// checkedAt is Written at the last wake.
	cleanupWake chan struct{}
	// compactionWake ticks when a run ends that waits for its compaction.
	compactionWake chan struct{}
	// purgeWake ticks when the size check stopped a purge it started, to finish it.
	purgeWake chan struct{}
	checkedAt atomic.Int64
	// lastAppend is when the newest envelope came or a batch was stored, in
	// Unix nanoseconds; zero before the first.
	lastAppend atomic.Int64
	// ingested is the bytes of envelopes offered and stored per recent second (quiet).
	ingested ingestRate
	// orphansSweptAt is when the last orphan sweep finished, or the store
	// opened, in Unix nanoseconds of its clock (SweepOrphans).
	orphansSweptAt atomic.Int64
	// backups counts running backups: their snapshot keeps deleted records on disk.
	backups atomic.Int32
	// backupsStarted counts every backup started, so a compaction tells one
	// that started and ended meanwhile (backupSince).
	backupsStarted atomic.Int64
	// ingestWrites: Write reads it, a compaction holds it (holdIngest), since goleveldb repeats a
	// range compaction while new files come; heldEnd closes at its end, ending (EndHolds) lets Write past.
	ingestWrites sync.RWMutex
	heldMutex    sync.Mutex
	heldParts    int
	heldEnd      chan struct{}
	ending       chan struct{}
	endOnce      sync.Once

	// memory is the ingest inbox: envelopes accepted and not stored yet;
	// diskInbox the inbox collection's bytes: what memory did not hold, or a stop spilled.
	memory    memoryInbox
	diskInbox atomic.Int64
	// lastSync is when an ingest batch last waited for the disk (syncDue), in Unix nanoseconds.
	lastSync atomic.Int64
	// unsyncedAt is when a batch was last written without a sync; syncTimer
	// syncs it within about a second (wroteUnsynced).
	unsyncedAt atomic.Int64
	syncMutex  sync.Mutex
	syncTimer  *time.Timer
	// cleaning counts the cleanup runs deleting now (Cleaning).
	cleaning atomic.Int32

	// CompactionHoldsIngest (config.Retention.CompactionHoldsIngest): a
	// compaction holds ingest's writes through its parts (holdForCompaction). Set before the lane starts.
	CompactionHoldsIngest bool

	now func() time.Time
	// compactFault, for tests, fails compactions with its error.
	compactFault func() error
	// whileCompacting, for tests, runs inside every compaction part.
	whileCompacting func()
	// cleanupDone is told of every run done that deleted something (OnCleanupDone).
	cleanupDone func(CleanupRun)
	// projectPurged is told of every project purged (OnProjectPurged).
	projectPurged func(id int)

	closeOnce sync.Once
	closeErr  error
	closed    atomic.Bool
}

var _ store.Store = (*Store)(nil)

// Open opens the database in dataDir.
func Open(dataDir string) (*Store, error) {
	location := Location(dataDir)
	engine, err := openEngine(location)

	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	database, err := open(engine)

	if errors.Is(err, errFormat) {
		return nil, fmt.Errorf("%w: move %s away to start over", err, location)
	}

	if err != nil {
		return nil, err
	}

	database.dataDir = dataDir

	return database, nil
}

// errFormat: the database was written in another format.
var errFormat = errors.New("the database has another format")

// OpenMemory opens a store kept in memory, for tests.
func OpenMemory() (*Store, error) { return open(openMemoryEngine()) }

// storeFormat is the version of what this package writes. A database of
// another format is refused at start rather than misread; there are no
// migrations yet, so a change of format means starting over. 2: issues
// have indexes and record counts (they no longer need to be held in memory).
const storeFormat = "2"

func open(engine kv.Engine) (*Store, error) {
	schema := kv.NewSchema()
	formatKey := schema.Reserve(formatName)
	database := &Store{schema: schema, collections: defineCollections(schema), formatKey: formatKey, closedKey: schema.Reserve("closed"), olderKey: schema.Reserve("older_events"), issueStaleKey: schema.Reserve(issueStaleName), now: time.Now, messageStart: map[string]uint64{},
		goneProjects: map[int]bool{}, inboxProjects: map[int]int64{}, inboxMemory: map[int]int64{}, cleanupWake: make(chan struct{}, 1),
		compactionWake: make(chan struct{}, 1), purgeWake: make(chan struct{}, 1), ending: make(chan struct{}), memory: memoryInbox{entries: map[uint64]inboxRecord{}, ready: make(chan struct{}, 1)}}
	database.orphansSweptAt.Store(database.now().UnixNano())

	db, err := kv.OpenDB(engine, schema)

	if err == nil {
		database.db = db
		err = database.checkFormat(formatKey)
	}

	if err == nil {
		err = db.Recount()
	}

	if err == nil {
		err = errors.Join(database.loadInboxSize(), database.loadMarks(), database.loadPurges(), database.loadContacts(), database.loadOlder(), database.loadIssueStale())
	}

	if err != nil {
		_ = engine.Close()

		return nil, err
	}

	return database, nil
}

// checkFormat writes the format into a new database and refuses one written in another.
func (database *Store) checkFormat(key kv.Key) error {
	stored, err := database.db.Get(key)

	switch {
	case err == nil:
		return sameFormat(stored)
	case !errors.Is(err, kv.ErrNotFound):
		return err
	}

	if !database.db.Fresh() {
		return fmt.Errorf("%w: written by a development version before format %s", errFormat, storeFormat)
	}

	return database.db.Update(true, func(batch *kv.Batch) error {
		batch.Put(key, []byte(storeFormat))

		return nil
	})
}

// formatName reserves the key of the format.
const formatName = "format"

// sameFormat refuses a format other than storeFormat.
func sameFormat(stored []byte) error {
	if string(stored) != storeFormat {
		return fmt.Errorf("%w: %s, this version reads %s", errFormat, stored, storeFormat)
	}

	return nil
}

// readFormat checks the format of a database opened only to read.
func readFormat(reader kv.Reader) error {
	stored, err := reader.Get(kv.NewSchema().Reserve(formatName))

	switch {
	case errors.Is(err, kv.ErrNotFound):
		return fmt.Errorf("%w: none recorded", errFormat)
	case err != nil:
		return err
	}

	return sameFormat(stored)
}

// Close closes the database; calling it again returns the first result.
func (database *Store) Close() error {
	database.closeOnce.Do(func() {
		database.closed.Store(true)
		database.stopSyncTimer()
		database.closeErr = errors.Join(database.syncToDisk(), database.db.Close())
	})

	return database.closeErr
}

// syncToDisk writes closedKey with a sync, which brings the batches written without one (Write) to disk.
func (database *Store) syncToDisk() error {
	return database.db.Update(true, func(batch *kv.Batch) error {
		batch.Put(database.closedKey, []byte(time.Now().UTC().Format(time.RFC3339)))

		return nil
	})
}

// Ping reads the format key, so a closed store or a failing disk answers
// with an error, as does a store whose last write failed.
func (database *Store) Ping(context.Context) error {
	if err := database.db.WriteError(); err != nil {
		return fmt.Errorf("writes fail: %w", err)
	}

	_, err := database.db.Get(database.formatKey)

	return err
}

// DatabaseSize returns the engine's size on disk.
func (database *Store) DatabaseSize(context.Context) (int64, error) { return database.db.Size() }

// SetClock replaces the store's clock (tests).
func (database *Store) SetClock(now func() time.Time) { database.now = now }

// levelRank returns a level's place in config.LogLevels, so lower levels sort first.
func levelRank(level string) byte {
	return byte(slices.Index(config.LogLevels, config.LogLevel(level)))
}

var allRanks = func() []byte {
	ranks := make([]byte, len(config.LogLevels))

	for index := range ranks {
		ranks[index] = byte(index)
	}

	return ranks
}()

const day = 24 * time.Hour

// dayOf returns the number of days since 1970-01-01 (UTC).
func dayOf(at time.Time) int32 { return int32(at.UTC().Unix() / int64(day/time.Second)) }

func dayStart(number int32) time.Time {
	return time.Unix(int64(number)*int64(day/time.Second), 0).UTC()
}

// notFound maps the layer's "not found" to the store's.
func notFound(err error) error {
	if errors.Is(err, kv.ErrNotFound) {
		return store.ErrNotFound
	}

	return err
}
