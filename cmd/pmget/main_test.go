package main

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/gabrielmsilva00/pmget/internal/config"
	"github.com/gabrielmsilva00/pmget/internal/pm"
	"github.com/gabrielmsilva00/pmget/internal/search"
)

type stubRunner struct {
	available map[string]bool
}

func (s stubRunner) Run(context.Context, string, ...string) (pm.RunResult, error) {
	return pm.RunResult{}, nil
}

func (s stubRunner) LookPath(file string) (string, error) {
	if s.available[file] {
		return "/mock/" + file, nil
	}
	return "", errors.New("not found")
}

func (s stubRunner) IsRoot() bool { return false }

func TestParseArgs(t *testing.T) {
	cfg, err := parseArgs([]string{"--info", "Git.Git", "--pm", "winget"}, "")
	if err != nil || cfg.RequestedPM != "winget" || cfg.InfoPkg != "Git.Git" || cfg.ShowSet {
		t.Fatalf("unexpected parse: %#v, err=%v", cfg, err)
	}

	cfg, err = parseArgs([]string{"-c", "-s", "-i", "vim", "htop", "-r", "nano", "--upgrade", "curl"}, "apt")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !cfg.CLIMode || !cfg.UseSudo || cfg.RequestedPM != "apt" {
		t.Fatalf("flags mismatch: %#v", cfg)
	}
	if !reflect.DeepEqual(cfg.InstallPkgs, []string{"vim", "htop"}) ||
		!reflect.DeepEqual(cfg.RemovePkgs, []string{"nano"}) ||
		!reflect.DeepEqual(cfg.UpgradePkgs, []string{"curl"}) {
		t.Fatalf("pkg lists mismatch: %#v", cfg)
	}

	cfg, err = parseArgs([]string{"--show", "u", "--refresh", "--wsl"}, "")
	if err != nil || cfg.ShowMode != search.FilterUpgradeable || !cfg.ShowSet || !cfg.Refresh || !cfg.WSL {
		t.Fatalf("show/refresh/wsl mismatch: %#v, err=%v", cfg, err)
	}

	if _, err := parseArgs([]string{"--show", "bogus"}, ""); err == nil {
		t.Fatal("expected error for invalid --show")
	}
	if _, err := parseArgs([]string{"--unknown"}, ""); err == nil {
		t.Fatal("expected error for unknown flag")
	}
}

func TestResolveBackendAndBuildTUIOptions(t *testing.T) {
	r := stubRunner{available: map[string]bool{"apt": true, "flatpak": true}}

	// Saved PM is used when no CLI/env override is given.
	b, all, err := resolveBackendWithPrefs("", "flatpak", r, "linux")
	if err != nil || b.Name() != "flatpak" || len(all) != 2 {
		t.Fatalf("saved PM not selected: b=%v len=%d err=%v", b, len(all), err)
	}

	// Explicit --pm overrides saved PM.
	b, _, err = resolveBackendWithPrefs("apt", "flatpak", r, "linux")
	if err != nil || b.Name() != "apt" {
		t.Fatalf("explicit --pm should override saved PM: b=%v err=%v", b, err)
	}

	// Uninstalled saved PM falls back gracefully to auto-detect.
	b, _, err = resolveBackendWithPrefs("", "pacman", r, "linux")
	if err != nil || b.Name() != "apt" {
		t.Fatalf("missing saved PM should fall back to auto-detect: b=%v err=%v", b, err)
	}

	// Saved prefs populate TUI options unless overridden by explicit CLI flags.
	prefs := config.Prefs{PM: "flatpak", Sudo: true, Info: false, Filter: "installed", Auth: "sudo"}
	opts := buildTUIOptions(cliConfig{}, prefs, "", b, all, nil, r)
	if !opts.InitialSudo || !opts.PreviewClosed || opts.InitialFilter != search.FilterInstalled || opts.InitialAuth != pm.AuthSudo || opts.SavedPM != "flatpak" {
		t.Fatalf("saved prefs not mapped to TUI options: %+v", opts)
	}

	// Explicit --show u overrides saved filter.
	opts = buildTUIOptions(cliConfig{ShowMode: search.FilterUpgradeable, ShowSet: true}, prefs, "", b, all, nil, r)
	if opts.InitialFilter != search.FilterUpgradeable {
		t.Fatalf("explicit --show should override saved filter, got %v", opts.InitialFilter)
	}
}
