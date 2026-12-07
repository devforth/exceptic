package store

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The cleanup by size has CleanupSteps steps (docs/configuration.md); the
// first CleanupAlwaysSteps run in full, the rest only while needed.
const (
	CleanupSteps       = 11
	CleanupAlwaysSteps = 3
	// CleanupRunsKept is how many of the latest runs the store keeps.
	CleanupRunsKept = 100
)

// Statuses of a cleanup run.
const (
	CleanupRunning = "running"
	CleanupDone    = "done"
	CleanupFailed  = "failed"
)

// Statuses of the compaction after a run.
const (
	CompactionPending = "pending"
	CompactionDone    = "done"
	// CompactionSkipped: nothing it deleted from was left to compact, or a project's run stayed under config.StalePercent of the data.
	CompactionSkipped = "skipped"
	CompactionFailed  = "failed"
	// CompactionAttempts: a failed compaction stays pending for the next passes of its job, failed after this many.
	CompactionAttempts = 3
)

// CleanupCompaction is the compaction of what a run deleted from, a pass of
// its own on the database lane after the run: the files keep the deleted
// records until it is done.
type CleanupCompaction struct {
	Status      string        `json:"status"`
	StartedAt   time.Time     `json:"started_at,omitzero"`
	Duration    time.Duration `json:"duration,omitempty"`
	FilesBefore int64         `json:"files_before,omitempty"`
	FilesAfter  int64         `json:"files_after,omitempty"`
	// Freed: the deleted records it compacted away, on disk, or what the
	// files lost when that is more; data arriving meanwhile may keep the
	// files from shrinking. 0 in compactions stored before it.
	Freed int64 `json:"freed,omitempty"`
	// Attempts made; Error the last one's while it is retried or failed.
	Attempts int    `json:"attempts,omitempty"`
	Error    string `json:"error,omitempty"`
	// Running: an attempt started and has not recorded its end; still set
	// at the next pass, it was interrupted.
	Running bool `json:"running,omitempty"`
	// Progress of one not done yet: it goes in parts, and a pass that
	// yields to the size check leaves the rest to the next.
	Progress *CompactionProgress `json:"progress,omitempty"`
}

// CompactionProgress is where a compaction made in parts is.
type CompactionProgress struct {
	StartedAt   time.Time     `json:"started_at"`
	FilesBefore int64         `json:"files_before"`
	Took        time.Duration `json:"took,omitempty"` // in its passes, the time between them left out
	// Stale is the stale mark (kv.Collection.StaleMark) of each collection
	// it compacts when it started: what of it no other compaction took off
	// is taken off their counts once it is done.
	Stale map[string]int64 `json:"stale"`
	// Below: the keys ordered by arrival are compacted up to this sequence;
	// newer ones hold nothing it frees.
	Below   uint64 `json:"below"`
	Reached []byte `json:"reached,omitempty"` // the end of the parts done
}

// CleanupRun is one cleanup by size: what it aims at, where it is and what
// it did. The steps are those of docs/configuration.md (Retention).
type CleanupRun struct {
	Sequence uint64 `json:"seq"`
	// Project is the one project a run cleans down to its disk share; 0: all of them.
	Project int `json:"project,omitempty"`
	// Share is that project's disk share when the run started, in percent.
	Share     int           `json:"share,omitempty"`
	Status    string        `json:"status"`
	StartedAt time.Time     `json:"started_at"`
	Duration  time.Duration `json:"duration"`
	Limit     int64         `json:"limit"`
	// The sizes of the data its scope holds, as the cleanup measures it.
	SizeBefore int64 `json:"size_before"`
	Compacted  int64 `json:"compacted"` // once compacted, before deleting (only a run the files started compacts first)
	SizeAfter  int64 `json:"size_after"`
	// Files: what the files took after compacting, when they started the run
	// (over CleanupFilesPercent of the limit with the data under its start); 0 otherwise.
	Files int64 `json:"files,omitempty"`
	// CompactedFrom and CompactedTo: the files before and after the compaction
	// before deleting (a run the files started), CompactedIn its time; 0 without one.
	CompactedFrom int64         `json:"compacted_from,omitempty"`
	CompactedTo   int64         `json:"compacted_to,omitempty"`
	CompactedIn   time.Duration `json:"compacted_in,omitempty"`
	Goal          int64         `json:"goal"` // of the byte counters
	// Counted: the bytes counted when deleting started. The run frees Counted
	// less Goal and stops: data arriving meanwhile is new and no part of it.
	// 0 in runs stored before it, which free down to Goal whatever arrives.
	Counted int64 `json:"counted,omitempty"`
	// Ratio: bytes on disk per byte counted when deleting started; 0 in runs stored before it.
	Ratio    float64       `json:"ratio,omitempty"`
	Reached  int           `json:"reached"`            // the step it is at; once done, the last one that ran
	Order    string        `json:"order,omitempty"`    // the steps it started with; under others a resumed run ends
	Position []byte        `json:"position,omitempty"` // where that step goes on
	Steps    []CleanupStep `json:"steps"`
	// Times: the time of every step it ran, those that deleted nothing too,
	// saved with each batch; none in runs stored before it (their steps have
	// a Duration).
	Times []StepTime `json:"times,omitempty"`
	Error string     `json:"error,omitempty"`
	// Compaction: of a run that deleted something; nil otherwise and in runs
	// stored before it, which compacted within the run.
	Compaction *CleanupCompaction `json:"compaction,omitempty"`
}

// Need is what the run had to free once compacted, in bytes on disk: the
// data down to stopPercent of the limit and, for a run the files started,
// the files back under the limit.
func (run CleanupRun) Need(stopPercent int) int64 {
	need := run.Compacted - run.Limit*int64(stopPercent)/100

	if run.Files > 0 {
		need = max(need, run.Files-run.Limit)
	}

	return max(need, 0)
}

// Left is the data the run started with (once compacted) less what it
// freed, both on disk. Data arriving meanwhile is not in it, so it shows what the run did.
func (run CleanupRun) Left() int64 {
	var freed int64

	for _, step := range run.Steps {
		freed += step.Freed
	}

	// Compacting frees, never adds: more is data that arrived meanwhile.
	start := run.Compacted

	if run.SizeBefore > 0 {
		start = min(start, run.SizeBefore)
	}

	return max(start-int64(float64(freed)*run.Ratio), 0)
}

// CleanupStep is a step that deleted something: bytes freed (before
// compression) and what went, per project. Duration is its time in runs
// stored before Times, and in thinning (ReduceAging).
type CleanupStep struct {
	Number   int                    `json:"number"` // as in docs/configuration.md
	Name     string                 `json:"name"`
	Freed    int64                  `json:"freed"`
	Duration time.Duration          `json:"duration"`
	Projects map[int]*CleanupCounts `json:"projects"`
}

// StepTime is the time of a step's batches: Deleting with the write lock
// held, Waited for the lock (ingest writing meanwhile), Wrote the batches to
// the files.
type StepTime struct {
	Number   int           `json:"number"`
	Name     string        `json:"name"`
	Deleting time.Duration `json:"deleting"`
	Waited   time.Duration `json:"waited"`
	Wrote    time.Duration `json:"wrote"`
}

// Took is all of it.
func (step StepTime) Took() time.Duration { return step.Deleting + step.Waited + step.Wrote }

// AddTime adds time to the step numbered number (its entry made the first time).
func (run *CleanupRun) AddTime(number int, name string, spent StepTime) {
	run.Times = slices.Clone(run.Times)
	index := slices.IndexFunc(run.Times, func(step StepTime) bool { return step.Number == number })

	if index < 0 {
		run.Times = append(run.Times, StepTime{Number: number, Name: name})
		index = len(run.Times) - 1
	}

	step := &run.Times[index]
	step.Deleting += spent.Deleting
	step.Waited += spent.Waited
	step.Wrote += spent.Wrote
}

// TimeOf is the time of the step numbered number: its Times entry, or for a
// run stored before Times its Duration.
func (run CleanupRun) TimeOf(number int) time.Duration {
	for _, step := range run.Times {
		if step.Number == number {
			return step.Took()
		}
	}

	for _, step := range run.Steps {
		if step.Number == number {
			return step.Duration
		}
	}

	return 0
}

// ToFree is what the run still has to free, in bytes counted, with countedNow
// the bytes counted now: what it set out to free at its start less what its
// steps freed, or for a run stored before Counted, down to its Goal.
func (run CleanupRun) ToFree(countedNow int64) int64 {
	if run.Counted == 0 {
		return countedNow - run.Goal
	}

	var freed int64

	for _, step := range run.Steps {
		freed += step.Freed
	}

	return run.Counted - run.Goal - freed
}

// StepsTook is the time of a run's steps, those that deleted nothing too: what
// it took working. The rest of its Duration went between its passes (the
// server stopped, the size check's other jobs, waiting for its next pass).
func (run CleanupRun) StepsTook() time.Duration {
	var took time.Duration

	for _, step := range run.Times {
		took += step.Took()
	}

	if len(run.Times) > 0 {
		return took
	}

	for _, step := range run.Steps {
		took += step.Duration
	}

	return took
}

// OtherProjects stands for the projects a viewer or a connection does not
// see, in a step as it is shown to them: their counts in one "Other" row.
const OtherProjects = -1

// AllProjectsLabel names the scope of a run over all projects.
const AllProjectsLabel = "all projects"

// ProjectName labels a project's data: "Other" for OtherProjects, its name
// when found ("name (deleted)" while deleted), else "#<id>" (purged).
func ProjectName(id int, name string, found, deleted bool) string {
	switch {
	case id == OtherProjects:
		return "Other"
	case found && deleted:
		return name + " (deleted)"
	case found:
		return name
	default:
		return "#" + strconv.Itoa(id)
	}
}

// StepProjects are the projects of a step's counts in the order they are
// shown: by id, OtherProjects last.
func StepProjects(counts map[int]*CleanupCounts) []int {
	ids := slices.Sorted(maps.Keys(counts))

	if len(ids) > 0 && ids[0] == OtherProjects {
		ids = append(ids[1:], OtherProjects)
	}

	return ids
}

// CleanupCounts is what a step did to one project.
type CleanupCounts struct {
	Logs    int `json:"logs,omitempty"`
	Events  int `json:"events,omitempty"`
	Thinned int `json:"thinned,omitempty"`
	Issues  int `json:"issues,omitempty"`
	// StatusChanges of missing issues; one with no events left counts as project 0.
	StatusChanges int `json:"status_changes,omitempty"`
}

func (counts *CleanupCounts) Add(other CleanupCounts) {
	counts.Logs += other.Logs
	counts.Events += other.Events
	counts.Thinned += other.Thinned
	counts.Issues += other.Issues
	counts.StatusChanges += other.StatusChanges
}

// String reads "120 logs, 3 events, 5 events thinned".
func (counts CleanupCounts) String() string {
	return counts.Text(func(count int64) string { return strconv.FormatInt(count, 10) })
}

// Text is String with each count written by format.
func (counts CleanupCounts) Text(format func(int64) string) string {
	var parts []string

	for _, part := range []struct {
		count int
		name  string
	}{{counts.Logs, "logs"}, {counts.Events, "events"}, {counts.Thinned, "events thinned"}, {counts.Issues, "issues"}, {counts.StatusChanges, "status changes"}} {
		if part.count > 0 {
			parts = append(parts, format(int64(part.count))+" "+part.name)
		}
	}

	return strings.Join(parts, ", ")
}
