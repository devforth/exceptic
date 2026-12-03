package ingest

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/fixtures"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/database"
	"github.com/devforth/exceptic/internal/storage/store"
)

type docValue = fixtures.DocValue

// TestDocsIngestValues: what the documents say of ingest's own limits comes from here.
func TestDocsIngestValues(t *testing.T) {
	fixtures.DocValues(t, "docs/sdk.md",
		docValue{Phrase: "(more than {} breadcrumbs)", Value: maxBreadcrumbs},
		docValue{Phrase: "and, for the last {} hours, why", Value: dropHours},
	)

	// The queue NewPipeline sizes in memory (config.MaxInboxBytes) at a given Go memory limit.
	fixed := int64(MaxReadingBytes + parseBytes + database.EngineMemoryBytes)
	queue := func(limit int64) int64 {
		previous := debug.SetMemoryLimit(limit)

		defer debug.SetMemoryLimit(previous)

		return config.MaxInboxBytes(fixed, MaxBodyBytes)
	}

	fixtures.DocValues(t, "docs/configuration.md",
		docValue{Phrase: "the server's fixed buffers ({} MB:", Value: fixed >> 20},
		docValue{Phrase: "MB: {} MB at the default", Value: queue(config.DefaultMemoryLimit) >> 20},
		docValue{Phrase: "`200MiB`, {} MB with `--memory", Value: queue(composeMemory(t)*config.ContainerMemoryPercent/100) >> 20},
		docValue{Phrase: "MB with `--memory {}m`", Value: composeMemory(t) >> 20},
		docValue{Phrase: "part of that rate): 1 to {} seconds", Value: queueRetryMax},
		docValue{Phrase: "seconds, {} when nothing was stored", Value: queueRetryDefault},
		docValue{Phrase: "stored in the last {} seconds", Value: rateIdle},
		docValue{Phrase: "and at least {} while a compaction holds", Value: queueRetryDefault},
	)
	fixtures.DocValues(t, "docs/ui.md",
		docValue{Phrase: "What was sent in the last {} hours and not stored, by reason", Value: dropHours},
		docValue{Phrase: "(first time in {} hours)", Value: dropHours},
		docValue{Phrase: "until none is dropped for {} days", Value: int(store.DroppedQuiet / (24 * time.Hour))},
	)
}

// composeMemory is the container's memory limit in compose.yml.
func composeMemory(t *testing.T) int64 {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(fixtures.Root(), "compose.yml"))

	if err != nil {
		t.Fatal(err)
	}

	match := regexp.MustCompile(`mem_limit: (\d+)m`).FindSubmatch(content)

	if match == nil {
		t.Fatal("compose.yml: no mem_limit")
	}

	megabytes, err := strconv.ParseInt(string(match[1]), 10, 64)

	if err != nil {
		t.Fatal(err)
	}

	return megabytes << 20
}
