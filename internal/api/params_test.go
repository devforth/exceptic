package api

import (
	"slices"
	"strconv"
	"testing"
)

func TestOffsetPage(t *testing.T) {
	view := func(row int) string { return strconv.Itoa(row) }

	page := offsetPage([]int{1, 2, 3}, 40, 2, view)

	if !slices.Equal(page.Items, []string{"1", "2"}) || page.NextCursor != "42" {
		t.Fatalf("page with more: %+v", page)
	}

	last := offsetPage([]int{1, 2}, 40, 2, view)

	if !slices.Equal(last.Items, []string{"1", "2"}) || last.NextCursor != "" {
		t.Fatalf("last page: %+v", last)
	}

	if empty := offsetPage(nil, 0, 2, view); empty.Items == nil || empty.NextCursor != "" {
		t.Fatalf("empty page: %+v", empty)
	}
}
