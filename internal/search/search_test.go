package search

import (
	"testing"

	"github.com/gabrielmsilva00/pmget/internal/pm"
)

func TestFilterAndRanking(t *testing.T) {
	catalog := []pm.Package{
		{ID: "libcurl4", Version: "8.5", Description: "easy-to-use client-side URL transfer library"},
		{ID: "curl", Version: "8.5", Description: "command line tool for transferring data with URL syntax"},
		{ID: "curlie", Version: "1.7", Description: "frontend to curl"},
		{ID: "ripgrep", Version: "14.1", Description: "recursively searches directories for a regex pattern"},
	}
	installed := map[string]string{"curl": "8.4", "ripgrep": "14.1"}
	upgradeable := map[string]string{"curl": "8.5"}
	items := BuildIndex(catalog, installed, upgradeable)

	// Exact match ranks first
	idx := Filter(items, FilterAll, nil, "curl")
	if len(idx) != 3 || items[idx[0]].Pkg.ID != "curl" || items[idx[1]].Pkg.ID != "curlie" {
		t.Fatalf("unexpected ranking for 'curl': %v", idx)
	}

	// Multi-token description match
	idx = Filter(items, FilterAll, nil, "regex pattern")
	if len(idx) != 1 || items[idx[0]].Pkg.ID != "ripgrep" {
		t.Fatalf("unexpected multi-token result: %v", idx)
	}

	// Mode filters
	if got := Filter(items, FilterInstalled, nil, ""); len(got) != 2 {
		t.Fatalf("installed filter len = %d, want 2", len(got))
	}
	if got := Filter(items, FilterUpgradeable, nil, ""); len(got) != 1 || items[got[0]].Pkg.ID != "curl" {
		t.Fatalf("upgradeable filter = %v", got)
	}
	states := map[string]State{"ripgrep": StateRemove}
	if got := Filter(items, FilterPending, states, ""); len(got) != 1 || items[got[0]].Pkg.ID != "ripgrep" {
		t.Fatalf("pending filter = %v", got)
	}
}
