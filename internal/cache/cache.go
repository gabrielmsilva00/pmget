package cache

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gabrielmsilva00/pmget/internal/pm"
)

const (
	CatalogTTL       = 1 * time.Hour
	UpgradeableTTL   = 60 * time.Second
	RemoteVersionTTL = 6 * time.Hour
)

// Store manages per-backend XDG disk caches with atomic writes.
type Store struct {
	BaseDir string
	NowFn   func() time.Time
}

// DefaultStore creates a Store rooted at $PMGET_CACHE_DIR, $XDG_CACHE_HOME/pmget,
// or os.UserCacheDir()/pmget.
func DefaultStore() *Store {
	base := os.Getenv("PMGET_CACHE_DIR")
	if base == "" {
		if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
			base = filepath.Join(xdg, "pmget")
		} else if dir, err := os.UserCacheDir(); err == nil && dir != "" {
			base = filepath.Join(dir, "pmget")
		} else if home, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(home, ".cache", "pmget")
		}
	}
	return &Store{BaseDir: base, NowFn: time.Now}
}

func (s *Store) now() time.Time {
	if s.NowFn != nil {
		return s.NowFn()
	}
	return time.Now()
}

func (s *Store) pmDir(pmName string) string {
	return filepath.Join(s.BaseDir, pmName)
}

func (s *Store) readFresh(dir, key string, ttl time.Duration, allowEmpty bool) (string, bool) {
	dataPath := filepath.Join(dir, key+".v2")
	timePath := dataPath + ".time"

	rawTime, err := os.ReadFile(timePath)
	if err != nil {
		return "", false
	}
	savedSec, err := strconv.ParseInt(strings.TrimSpace(string(rawTime)), 10, 64)
	if err != nil {
		return "", false
	}
	nowSec := s.now().Unix()
	if nowSec < savedSec || time.Duration(nowSec-savedSec)*time.Second >= ttl {
		return "", false
	}
	data, err := os.ReadFile(dataPath)
	if err != nil {
		return "", false
	}
	if len(data) == 0 && !allowEmpty {
		return "", false
	}
	return string(data), true
}

func (s *Store) writeAtomic(dir, key, content string) {
	if s.BaseDir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	dataPath := filepath.Join(dir, key+".v2")
	timePath := dataPath + ".time"

	tmp, err := os.CreateTemp(dir, key+".*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, dataPath); err != nil {
		os.Remove(tmpName)
		return
	}
	_ = os.WriteFile(timePath, []byte(strconv.FormatInt(s.now().Unix(), 10)+"\n"), 0o644)
}

// Invalidate removes timestamp files for pmName so the next load refreshes cleanly.
func (s *Store) Invalidate(pmName string) {
	if s.BaseDir == "" {
		return
	}
	dir := s.pmDir(pmName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".time") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// InvalidateUpgrades removes only upgrade cache timestamps for pmName.
func (s *Store) InvalidateUpgrades(pmName string) {
	if s.BaseDir == "" {
		return
	}
	dir := s.pmDir(pmName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "upgrades-") && strings.HasSuffix(e.Name(), ".time") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// LoadCatalog returns cached catalog packages or fetches fresh ones on miss/refresh.
// Failed fetches never overwrite a valid cached entry.
func (s *Store) LoadCatalog(ctx context.Context, b pm.Backend, refresh bool) ([]pm.Package, error) {
	dir := s.pmDir(b.Name())
	if !refresh {
		if raw, ok := s.readFresh(dir, "catalog", CatalogTTL, false); ok {
			return decodePackages(raw), nil
		}
	}
	pkgs, err := b.FetchCatalog(ctx)
	if err != nil {
		return nil, err
	}
	if len(pkgs) > 0 {
		s.writeAtomic(dir, "catalog", encodePackages(pkgs))
	}
	return pkgs, nil
}

// LoadUpgradeable returns cached upgradeable packages keyed by installed inventory hash.
func (s *Store) LoadUpgradeable(ctx context.Context, b pm.Backend, installed map[string]string, refresh bool) (map[string]string, error) {
	if len(installed) == 0 {
		return map[string]string{}, nil
	}
	dir := s.pmDir(b.Name())
	key := "upgrades-" + inventoryHash(installed)
	if !refresh {
		if raw, ok := s.readFresh(dir, key, UpgradeableTTL, true); ok {
			return decodeVersionMap(raw), nil
		}
	}
	upgr, err := b.FetchUpgradeable(ctx)
	if err != nil {
		return nil, err
	}
	s.writeAtomic(dir, key, encodeVersionMap(upgr))
	return upgr, nil
}

// LoadRemoteVersion caches the latest remote pmget version for RemoteVersionTTL.
func (s *Store) LoadRemoteVersion(ctx context.Context, fetch func(context.Context) (string, error)) (string, error) {
	dir := filepath.Join(s.BaseDir, "_meta")
	if raw, ok := s.readFresh(dir, "version", RemoteVersionTTL, false); ok {
		return strings.TrimSpace(raw), nil
	}
	ver, err := fetch(ctx)
	if err != nil {
		return "", err
	}
	if ver != "" {
		s.writeAtomic(dir, "version", ver+"\n")
	}
	return ver, nil
}

// MergeInstalledIntoCatalog ensures every installed package appears in the list
// (even if absent from remote repositories) and backfills missing catalog versions.
func MergeInstalledIntoCatalog(catalog []pm.Package, installed map[string]string) []pm.Package {
	seen := make(map[string]int, len(catalog)+len(installed))
	out := make([]pm.Package, len(catalog))
	copy(out, catalog)
	for i := range out {
		seen[out[i].ID] = i
		if out[i].Version == "" {
			if iv, ok := installed[out[i].ID]; ok {
				out[i].Version = iv
			}
		}
	}
	var extras []pm.Package
	for id, ver := range installed {
		if _, ok := seen[id]; !ok {
			extras = append(extras, pm.Package{ID: id, Version: ver, Description: id})
		}
	}
	if len(extras) > 0 {
		sort.Slice(extras, func(i, j int) bool { return extras[i].ID < extras[j].ID })
		out = append(out, extras...)
	}
	return out
}

func inventoryHash(installed map[string]string) string {
	keys := make([]string, 0, len(installed))
	for k := range installed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		fmt.Fprintf(h, "%s=%s\n", k, installed[k])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func sanitizeField(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func encodePackages(pkgs []pm.Package) string {
	var b strings.Builder
	b.Grow(len(pkgs) * 48)
	for _, p := range pkgs {
		b.WriteString(sanitizeField(p.ID))
		b.WriteByte('\t')
		b.WriteString(sanitizeField(p.Version))
		b.WriteByte('\t')
		b.WriteString(sanitizeField(p.Description))
		b.WriteByte('\n')
	}
	return b.String()
}

func decodePackages(raw string) []pm.Package {
	var pkgs []pm.Package
	sc := bufio.NewScanner(strings.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		p := pm.Package{ID: parts[0]}
		if len(parts) > 1 {
			p.Version = parts[1]
		}
		if len(parts) > 2 {
			p.Description = parts[2]
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

func encodeVersionMap(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(sanitizeField(k))
		b.WriteByte('\t')
		b.WriteString(sanitizeField(m[k]))
		b.WriteByte('\n')
	}
	return b.String()
}

func decodeVersionMap(raw string) map[string]string {
	m := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "\t")
		if ok && k != "" {
			m[k] = v
		}
	}
	return m
}
