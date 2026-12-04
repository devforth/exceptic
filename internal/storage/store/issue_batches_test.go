package store

import (
	"slices"
	"strings"
	"testing"
)

// A batch is 1 to the bound given, every ID valid; duplicates go, the order stays.
func TestNormalizeIssueIDs(t *testing.T) {
	ids, err := NormalizeIssueIDs([]string{"issue002", "issue001", "issue002"}, 3)

	if err != nil || !slices.Equal(ids, []string{"issue002", "issue001"}) {
		t.Errorf("normalized %v, %v", ids, err)
	}

	for label, input := range map[string][]string{
		"none":       nil,
		"over":       {"issue001", "issue002", "issue003", "issue004"},
		"invalid id": {"not-an-id"},
	} {
		if _, err := NormalizeIssueIDs(input, 3); err == nil {
			t.Errorf("%s: accepted", label)
		}
	}

	if _, err := NormalizeIssueIDs([]string{"issue001", "issue002"}, 1); err == nil || !strings.Contains(err.Error(), "between 1 and 1") {
		t.Errorf("over a bound of 1: %v", err)
	}
}
