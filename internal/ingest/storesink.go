package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/devforth/exceptic/internal/ingest/grouping"
	"github.com/devforth/exceptic/internal/notify"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/platform/textutil"
	"github.com/devforth/exceptic/internal/sentry"
	"github.com/devforth/exceptic/internal/storage/store"
)

// StoreSink groups events into issues and maps events and logs to the records
// the pipeline stores, then reports what storing changed. It is the bridge
// between the Sentry format and the store, which knows nothing about Sentry.
type StoreSink struct {
	Logger *slog.Logger
	// Notifier is told about new and regressed issues. Nil sends nothing.
	Notifier Notifier
	// Link gives the address of a web app path for notifications
	// (config.Notifications.Link); nil or empty means no link.
	Link func(path string) string
	// Recording gives the log levels stored (a project may set its own); logs
	// of other levels are dropped, events of every level are stored. The zero
	// value stores every level.
	Recording config.Recording

	// issueLines is made by the first report and read only by the writer; the
	// methods take a pointer, so processors never copy the field it writes.
	issueLines *issueLines
}

// Notifier queues alerts without blocking ingest (see package notify).
type Notifier interface {
	Notify(notification notify.Notification)
}

// eventRecord maps an event to what is stored; events of every level are.
func (sink *StoreSink) eventRecord(project config.Project, event *sentry.Event, received time.Time) store.NewEvent {
	// Stored under its canonical name: filters and notifications know only those.
	event.Level = config.EventLevel(event.Level)

	trace := event.Trace()

	return store.NewEvent{
		ProjectID:    project.ID,
		EventID:      event.EventID,
		Fingerprint:  grouping.Fingerprint(event),
		Title:        event.Title(),
		Culprit:      grouping.Culprit(event),
		Level:        event.Level,
		Environment:  event.Environment,
		Release:      event.Release,
		TraceID:      trace.TraceID,
		SpanID:       trace.SpanID,
		ParentSpanID: trace.ParentSpanID,
		Timestamp:    event.Timestamp.Time,
		ReceivedAt:   received,
		Payload:      event.Raw,
	}
}

// report logs what storing an event changed and notifies of new and
// regressed issues. Only the writer calls it.
func (sink *StoreSink) report(project config.Project, event *sentry.Event, result store.SaveResult, receivedAt time.Time) {
	title := textutil.Shorten(event.Title(), loggedTitleLength)
	attributes := []any{"project", project.Name, "issue_id", result.IssueID, "event_id", event.EventID, "title", title}

	switch {
	case result.Duplicate:
		sink.Logger.Debug("duplicate event ignored", attributes...)
	case result.NewIssue:
		sink.Logger.Log(context.Background(), sink.issueLevel(project), "new issue", attributes...)
		sink.notify(notify.NewIssue, project, result.IssueID, event, receivedAt)
	case result.Regression:
		sink.Logger.Log(context.Background(), sink.issueLevel(project), "issue regressed", attributes...)
		sink.notify(notify.Regression, project, result.IssueID, event, receivedAt)
	case result.NotStored:
		sink.Logger.Debug("event counted, not stored: its issue is over its events a minute", attributes...)
	default:
		sink.Logger.Debug("event stored", attributes...)
	}
}

// issueLevel is Info for the first issueLinesPerMinute new or regressed
// issues of a project in a minute, Debug for the rest.
func (sink *StoreSink) issueLevel(project config.Project) slog.Level {
	if sink.issueLines == nil {
		sink.issueLines = &issueLines{logger: sink.Logger}
	}

	if sink.issueLines.allow(project) {
		return slog.LevelInfo
	}

	return slog.LevelDebug
}

func (sink *StoreSink) notify(kind notify.Kind, project config.Project, issueID string, event *sentry.Event, receivedAt time.Time) {
	if sink.Notifier == nil {
		return
	}

	issueURL := ""

	if sink.Link != nil {
		issueURL = sink.Link("/issues/" + issueID)
	}

	sink.Notifier.Notify(notify.Notification{
		Kind:         kind,
		ProjectID:    project.ID,
		Project:      project.Name,
		ProjectColor: project.Color,
		IssueID:      issueID,
		IssueURL:     issueURL,
		Title:        event.Title(),
		Culprit:      grouping.Culprit(event),
		Level:        event.Level,
		Environment:  event.Environment,
		Release:      event.Release,
		Time:         receivedAt,
		EventID:      event.EventID,
	})
}

// logRecords maps logs to what is stored, without the levels not recorded
// for the project.
func (sink *StoreSink) logRecords(project config.Project, logs []sentry.Log) ([]store.NewLog, error) {
	records := make([]store.NewLog, 0, len(logs))
	levels := sink.Recording.LogLevelsFor(project.LogLevels)

	for _, record := range logs {
		level := config.LogLevelOf(record.Level, record.SeverityNumber)

		if !config.Records(levels, level) {
			continue
		}

		attributes, err := json.Marshal(record.Attributes)

		if err != nil {
			return nil, fmt.Errorf("log attributes: %w", err)
		}

		records = append(records, store.NewLog{
			ProjectID:      project.ID,
			Timestamp:      record.Timestamp.Time,
			Level:          level,
			SeverityNumber: record.SeverityNumber,
			Body:           record.Body,
			TraceID:        record.TraceID,
			SpanID:         record.SpanID,
			Attributes:     attributes,
			Fingerprint:    grouping.LogFingerprint(record.Body),
		})
	}

	return records, nil
}

// A flood of new issues must not fill the host's disk with log lines: a
// project gets this many Info lines a minute, then one line with the count.
const issueLinesPerMinute = 10

// loggedTitleLength cuts a logged title, which may hold 16 KB.
const loggedTitleLength = 200

// issueLines counts the Info lines of new and regressed issues per project
// in a minute that starts with the first of them.
type issueLines struct {
	logger *slog.Logger

	mutex   sync.Mutex
	window  int  // the number of the current minute, ended by a timer
	running bool // a minute counts
	logged  map[int]int
	held    map[int]heldLines
}

// heldLines are a project's lines logged at Debug in the minute.
type heldLines struct {
	project string
	count   int
}

// allow says whether a new or regressed issue of the project gets an Info line.
func (lines *issueLines) allow(project config.Project) bool {
	lines.mutex.Lock()
	defer lines.mutex.Unlock()

	if !lines.running {
		lines.window++
		lines.running = true
		lines.logged = map[int]int{}
		lines.held = map[int]heldLines{}
		window := lines.window

		time.AfterFunc(time.Minute, func() { lines.end(window) })
	}

	if lines.logged[project.ID] < issueLinesPerMinute {
		lines.logged[project.ID]++

		return true
	}

	held := lines.held[project.ID]
	held.project = project.Name
	held.count++
	lines.held[project.ID] = held

	return false
}

// end logs the count of each project's lines held at Debug in the minute.
func (lines *issueLines) end(window int) {
	lines.mutex.Lock()
	defer lines.mutex.Unlock()

	if !lines.running || lines.window != window {
		return
	}

	for _, held := range lines.held {
		lines.logger.Info("more new and regressed issues in the last minute, logged at debug level", "project", held.project, "count", held.count)
	}

	lines.running, lines.logged, lines.held = false, nil, nil
}
