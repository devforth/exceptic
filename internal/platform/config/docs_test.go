package config_test

import (
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/platform/config"
)

func TestDocsRetentionValues(t *testing.T) {
	fixtures.DocValues(t, "docs/configuration.md",
		fixtures.DocValue{Phrase: "a deleted project's data is kept {} days", Value: int(config.DeletedProjectKeep / (24 * time.Hour))},
	)
}
