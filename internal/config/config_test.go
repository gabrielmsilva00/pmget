package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")

	p, err := Load(path)
	if err != nil || p != Default() {
		t.Fatalf("missing file should yield defaults, got %+v, %v", p, err)
	}

	want := Prefs{PM: "flatpak", Sudo: true, Info: false, Filter: "installed", Auth: "pkexec"}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got != want {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, want)
	}
}

func TestPartialAndCorruptFiles(t *testing.T) {
	dir := t.TempDir()
	partial := filepath.Join(dir, "partial.json")
	if err := os.WriteFile(partial, []byte(`{"pm":"snap"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Load(partial)
	if err != nil || p.PM != "snap" || !p.Info || p.Filter != "all" || p.Auth != "auto" {
		t.Fatalf("absent fields must keep defaults, got %+v, %v", p, err)
	}

	corrupt := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corrupt, []byte(`{nope`), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := Load(corrupt); err == nil || p != Default() {
		t.Fatalf("corrupt file must report an error and return defaults, got %+v, %v", p, err)
	}
}
