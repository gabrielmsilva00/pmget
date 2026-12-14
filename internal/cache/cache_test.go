package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gabrielmsilva00/pmget/internal/pm"
)

type stubBackend struct {
	name         string
	catalogCalls int
	upgrCalls    int
	catalogErr   error
	catalog      []pm.Package
	upgr         map[string]string
}

func (s *stubBackend) Name() string                                              { return s.name }
func (s *stubBackend) SupportsSudo() bool                                        { return false }
func (s *stubBackend) SudoHint() string                                          { return "" }
func (s *stubBackend) SupportsAutoremove() bool                                  { return false }
func (s *stubBackend) SupportsRemoteSearch() bool                                { return false }
func (s *stubBackend) FetchInstalled(context.Context) (map[string]string, error) { return nil, nil }
func (s *stubBackend) FetchInfo(context.Context, string) (string, error)         { return "", nil }
func (s *stubBackend) SearchRemote(context.Context, string) ([]pm.Package, error) {
	return nil, nil
}
func (s *stubBackend) BuildAction(pm.Action, []string, bool) ([]pm.CmdSpec, error) { return nil, nil }

func (s *stubBackend) FetchCatalog(context.Context) ([]pm.Package, error) {
	s.catalogCalls++
	if s.catalogErr != nil {
		return nil, s.catalogErr
	}
	return s.catalog, nil
}

func (s *stubBackend) FetchUpgradeable(context.Context) (map[string]string, error) {
	s.upgrCalls++
	return s.upgr, nil
}

func TestCacheLifecycleAndInventoryKey(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	store := &Store{BaseDir: t.TempDir(), NowFn: func() time.Time { return now }}
	b := &stubBackend{
		name:    "apt",
		catalog: []pm.Package{{ID: "vim", Version: "9.1", Description: "editor"}},
		upgr:    map[string]string{},
	}

	ctx := context.Background()
	pkgs, err := store.LoadCatalog(ctx, b, false)
	if err != nil || len(pkgs) != 1 || b.catalogCalls != 1 {
		t.Fatalf("cold catalog = %#v, calls=%d, err=%v", pkgs, b.catalogCalls, err)
	}
	// Warm hit
	pkgs, err = store.LoadCatalog(ctx, b, false)
	if err != nil || len(pkgs) != 1 || b.catalogCalls != 1 {
		t.Fatalf("warm hit should not refetch: calls=%d, err=%v", b.catalogCalls, err)
	}
	// Explicit refresh
	if _, err := store.LoadCatalog(ctx, b, true); err != nil || b.catalogCalls != 2 {
		t.Fatalf("refresh should refetch: calls=%d, err=%v", b.catalogCalls, err)
	}
	// Failed refresh preserves valid cache on next non-refresh read
	b.catalogErr = errors.New("network error")
	if _, err := store.LoadCatalog(ctx, b, true); err == nil {
		t.Fatalf("expected error on failed refresh")
	}
	b.catalogErr = nil
	pkgs, err = store.LoadCatalog(ctx, b, false)
	if err != nil || len(pkgs) != 1 || b.catalogCalls != 3 {
		t.Fatalf("failed refresh must preserve valid cache: calls=%d, pkgs=%v, err=%v", b.catalogCalls, pkgs, err)
	}

	// TTL expiry
	now = now.Add(CatalogTTL + time.Second)
	if _, err := store.LoadCatalog(ctx, b, false); err != nil || b.catalogCalls != 4 {
		t.Fatalf("expired cache should refetch: calls=%d", b.catalogCalls)
	}

	// Empty upgrade result is cached and invalidated when installed inventory changes
	inst1 := map[string]string{"vim": "9.0"}
	if _, err := store.LoadUpgradeable(ctx, b, inst1, false); err != nil || b.upgrCalls != 1 {
		t.Fatalf("first upgrade query failed: calls=%d, err=%v", b.upgrCalls, err)
	}
	if _, err := store.LoadUpgradeable(ctx, b, inst1, false); err != nil || b.upgrCalls != 1 {
		t.Fatalf("empty upgrade result should be cached: calls=%d", b.upgrCalls)
	}
	inst2 := map[string]string{"vim": "9.1"}
	if _, err := store.LoadUpgradeable(ctx, b, inst2, false); err != nil || b.upgrCalls != 2 {
		t.Fatalf("changed inventory should miss upgrade cache: calls=%d", b.upgrCalls)
	}
}

func TestMergeInstalledIntoCatalog(t *testing.T) {
	cat := []pm.Package{
		{ID: "formula:wget", Version: "", Description: "wget"},
	}
	inst := map[string]string{
		"formula:wget": "1.25",
		"local-only":   "0.1",
	}
	merged := MergeInstalledIntoCatalog(cat, inst)
	if len(merged) != 2 {
		t.Fatalf("merged len = %d, want 2", len(merged))
	}
	if merged[0].Version != "1.25" {
		t.Fatalf("missing catalog version was not backfilled: %#v", merged[0])
	}
	if merged[1].ID != "local-only" || merged[1].Version != "0.1" {
		t.Fatalf("installed-only package missing: %#v", merged[1])
	}
}
