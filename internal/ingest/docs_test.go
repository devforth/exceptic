package ingest

import (
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/storage/store"
)

type docValue = fixtures.DocValue

// TestDocsIngestValues: what the documents say of ingest's own limits comes from here.
func TestDocsIngestValues(t *testing.T) {
	fixtures.DocValues(t, "docs/sdk.md",
		docValue{Phrase: "(more than {} breadcrumbs)", Value: maxBreadcrumbs},
		docValue{Phrase: "and, for the last {} hours, why", Value: dropHours},
	)
	fixtures.DocValues(t, "docs/ui.md",
		docValue{Phrase: "What was sent in the last {} hours and not stored, by reason", Value: dropHours},
		docValue{Phrase: "(first time in {} hours)", Value: dropHours},
		docValue{Phrase: "until none is dropped for {} days", Value: int(store.DroppedQuiet / (24 * time.Hour))},
	)
}
