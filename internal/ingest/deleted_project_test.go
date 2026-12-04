package ingest

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/storage/projects"
	"github.com/devforth/exceptic/internal/storage/storetest"
)

// A deleted project's DSN is refused as an unknown project's is (403), and
// works again after a restore.
func TestDeletedProjectIsRefused(t *testing.T) {
	ctx := context.Background()
	db := storetest.Open(t)
	storetest.AddProjects(t, db, fixtures.Projects())
	registry, err := projects.Open(ctx, db)

	if err != nil {
		t.Fatal(err)
	}

	server := serveTestPipeline(t, testSettings(), db, registry, StoreSink{Logger: slog.New(slog.DiscardHandler)})
	send := func() int {
		return server.send(newRequest(http.MethodPost, envelopeURL("1", fixtures.BackendKey), []byte(simpleEnvelope))).Code
	}

	if err := registry.Delete(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if code := send(); code != http.StatusForbidden {
		t.Fatalf("a deleted project's DSN: %d, want 403", code)
	}

	if err := registry.Restore(ctx, 1, ""); err != nil {
		t.Fatal(err)
	}

	if code := send(); code != http.StatusOK {
		t.Fatalf("a restored project's DSN: %d, want 200", code)
	}

	if events, _ := server.stored(); len(events) != 1 {
		t.Fatalf("%d events stored after the restore, want 1", len(events))
	}
}
