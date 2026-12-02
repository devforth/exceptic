package app

import (
	"context"
	"log/slog"

	"github.com/devforth/exceptic/internal/ingest"
	"github.com/devforth/exceptic/internal/notify"
	"github.com/devforth/exceptic/internal/platform/background"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/database"
)

// droppedTotalsJob saves the dropped totals: one small write a minute, so it alone starts beside the others.
const droppedTotalsJob = "dropped totals"

// lanes is every periodic job of the server (schedule: config/schedule.go;
// the database lane: database.Store.Lane).
// Besides them, the ingest pipeline, the notifier's dispatcher and workers and
// the HTTP server run as long as the server does.
func lanes(db *database.Store, notifier *notify.Notifier, dropped *ingest.DropCounter, maxBytes int64, logger *slog.Logger) []background.Lane {
	return []background.Lane{
		db.Lane(maxBytes, logger),
		{Name: "notifications", Jobs: []background.Job{
			{Name: "outbox cleanup", First: config.OutboxCleanupDelay, Every: config.OutboxCleanupInterval, Timeout: config.OutboxCleanupTimeout,
				Run: notifier.CleanOutbox},
		}},
		{Name: "ingest", Jobs: []background.Job{
			{Name: droppedTotalsJob, First: config.DroppedSaveInterval, Every: config.DroppedSaveInterval, Timeout: config.DroppedSaveTimeout,
				Run: func(ctx context.Context) error { return dropped.SaveTotals(ctx, db.AddDropped) }},
		}},
	}
}
