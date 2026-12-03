package ingest

import (
	"context"
	"net/http"
	"time"

	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/platform/logging"
	"github.com/devforth/exceptic/internal/storage/store"
)

// shareRefresh is how often the projects with stored data are read again;
// a project whose data was all deleted counts as active for at most that long.
const shareRefresh = time.Minute

// errInboxFull: memory and disk hold their bounds; errOverShare: the project
// holds its share of it (inboxShare), while the other projects are still
// accepted. A project with nothing queued is always accepted, so the shares
// count only under load (database.InboxLimit, checked and added under one lock).
var (
	errInboxFull = &requestError{status: http.StatusTooManyRequests, message: "server busy", dropAs: dropQueueFull}
	errOverShare = &requestError{status: http.StatusTooManyRequests, message: "server busy: the project's share of the queue is full", dropAs: dropQueueShare}
)

// inboxShare is the bytes of the inbox a project may hold: the whole queue (queueBytes)
// split among the active projects by their disk shares (100% weighs 1, 50%
// a half), the project itself always counted. Active: not paused, and
// connected (FirstContact, which a DSN reset clears) or holding data.
// The floor is config.MinInboxSharePercent of the queue; a project with
// nothing queued gets one envelope of any size in.
func (pipeline *Pipeline) inboxShare(project config.Project) int64 {
	active := pipeline.withData.Load()
	own := shareWeight(project)
	total := own

	for _, other := range pipeline.handler.projects.List() {
		if other.ID == project.ID || other.Paused {
			continue
		}

		_, connected := pipeline.store.FirstContact(other.ID)

		if connected || (active != nil && (*active)[other.ID]) {
			total += shareWeight(other)
		}
	}

	queue := pipeline.queueBytes()
	share := min(int64(float64(queue)*float64(own)/float64(total)*config.InboxShareFactor), queue)

	return max(share, queue*config.MinInboxSharePercent/100)
}

// shareWeight is the project's disk share in percent.
func shareWeight(project config.Project) int64 {
	return int64(store.Project{DiskShare: project.DiskShare}.Share())
}

// refreshShares reads the projects with data at once, then every shareRefresh until ctx ends.
func (pipeline *Pipeline) refreshShares(ctx context.Context) {
	ticker := time.NewTicker(shareRefresh)

	defer ticker.Stop()

	for {
		pipeline.readWithData(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// readWithData reads the projects with an issue (from the issue counts) or a
// log (one seek each); a failure, or a panic, keeps the last set.
func (pipeline *Pipeline) readWithData(ctx context.Context) {
	defer func() {
		if recovered := recover(); recovered != nil {
			pipeline.logger.Error("read projects with data panicked", "err", logging.PanicError(recovered))
		}
	}()

	projects := pipeline.handler.projects.List()
	ids := make([]int, len(projects))

	for index, project := range projects {
		ids[index] = project.ID
	}

	issues, err := pipeline.store.IssueProjects(ctx)

	if err != nil {
		pipeline.logger.Error("read projects with issues", "err", err)

		return
	}

	logs, err := pipeline.store.LogProjects(ctx, ids)

	if err != nil {
		pipeline.logger.Error("read projects with logs", "err", err)

		return
	}

	active := map[int]bool{}

	for _, id := range append(issues, logs...) {
		active[id] = true
	}

	pipeline.withData.Store(&active)
}

// queueBytes is the whole queue: memory and disk.
func (pipeline *Pipeline) queueBytes() int64 {
	return pipeline.MaxInboxBytes + pipeline.MaxDiskInboxBytes
}
