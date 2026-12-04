package database

import (
	"testing"

	"github.com/devforth/exceptic/internal/fixtures"
)

// TestDocsQuietValues: when docs/configuration.md says ingest is quiet comes from here.
func TestDocsQuietValues(t *testing.T) {
	fixtures.DocValues(t, "docs/configuration.md",
		fixtures.DocValue{Phrase: "(nothing came for {} seconds, or", Value: int(defaultQuietFor.Seconds())},
		fixtures.DocValue{Phrase: "or under {} KiB a second received", Value: defaultQuietBytes / quietSeconds >> 10},
		fixtures.DocValue{Phrase: "stored over the last {} seconds)", Value: quietSeconds},
	)
}
