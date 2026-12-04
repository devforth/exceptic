package store

import (
	"strconv"
	"testing"
)

func TestCleanupCountsText(t *testing.T) {
	counts := CleanupCounts{Logs: 1200, Thinned: 3}

	if text := counts.String(); text != "1200 logs, 3 events thinned" {
		t.Fatalf("String() = %q", text)
	}

	withSeparators := func(count int64) string {
		if count < 1000 {
			return strconv.FormatInt(count, 10)
		}

		return strconv.FormatInt(count/1000, 10) + "," + strconv.FormatInt(count%1000+1000, 10)[1:]
	}

	if text := counts.Text(withSeparators); text != "1,200 logs, 3 events thinned" {
		t.Fatalf("Text() = %q", text)
	}
}
