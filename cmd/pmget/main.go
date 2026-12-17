package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	"github.com/gabrielmsilva00/pmget/internal/cache"
	"github.com/gabrielmsilva00/pmget/internal/config"
	"github.com/gabrielmsilva00/pmget/internal/pm"
	"github.com/gabrielmsilva00/pmget/internal/search"
	"github.com/gabrielmsilva00/pmget/internal/tui"
	"github.com/gabrielmsilva00/pmget/internal/upgrade"
)

var version = "2.2.1"

type cliConfig struct {
	CLIMode     bool
	WSL         bool
	Refresh     bool
	UseSudo     bool
	UpdateCache bool
	Autoremove  bool
	Export      bool
	ImportFile  string
	ListPMs        bool
	SelfUpgrade    bool
	NoMouse        bool
	SearchFirst    bool
	SearchFirstSet bool
	ShowHelp       bool
	ShowVersion    bool

	RequestedPM string
	InfoPkg     string
	ShowMode    search.FilterMode
	ShowSet     bool

	InstallPkgs []string
	RemovePkgs  []string
	UpgradePkgs []string
}

func parseArgs(argv []string, envPM string) (cliConfig, error) {
	cfg := cliConfig{
		RequestedPM: envPM,
		ShowMode:    search.FilterAll,
	}

	collectMode := ""
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch arg {
		case "--wsl":
			cfg.WSL = true
		case "--refresh":
			cfg.Refresh = true
		case "-c", "--cli":
			cfg.CLIMode = true
		case "-s", "--sudo":
			cfg.UseSudo = true
		case "-u", "--update":
			cfg.UpdateCache = true
		case "--autoremove":
			cfg.Autoremove = true
			cfg.CLIMode = true
		case "--export":
			cfg.Export = true
		case "--import":
			if i+1 >= len(argv) {
				return cfg, fmt.Errorf("--import requires a file path")
			}
			i++
			cfg.ImportFile = argv[i]
			cfg.CLIMode = true
		case "--list-pms":
			cfg.ListPMs = true
		case "--self-upgrade":
			cfg.SelfUpgrade = true
		case "--no-mouse":
			cfg.NoMouse = true
		case "--search-first":
			cfg.SearchFirst = true
			cfg.SearchFirstSet = true
		case "--nav-mode", "--no-search-first":
			cfg.SearchFirst = false
			cfg.SearchFirstSet = true
		case "-v", "--version":
			cfg.ShowVersion = true
		case "-h", "--help":
			cfg.ShowHelp = true
		case "--pm":
			if i+1 >= len(argv) {
				return cfg, fmt.Errorf("--pm requires a package manager name")
			}
			i++
			cfg.RequestedPM = argv[i]
		case "--show":
			if i+1 >= len(argv) {
				return cfg, fmt.Errorf("--show requires one of: a, i, u")
			}
			i++
			switch strings.ToLower(argv[i]) {
			case "a", "all":
				cfg.ShowMode = search.FilterAll
				cfg.ShowSet = true
			case "i", "installed":
				cfg.ShowMode = search.FilterInstalled
				cfg.ShowSet = true
			case "u", "upgradeable":
				cfg.ShowMode = search.FilterUpgradeable
				cfg.ShowSet = true
			default:
				return cfg, fmt.Errorf("invalid --show mode %q (expected a, i, or u)", argv[i])
			}
		case "--info":
			if i+1 >= len(argv) {
				return cfg, fmt.Errorf("--info requires a package name")
			}
			i++
			cfg.InfoPkg = argv[i]
		case "-i", "--install":
			collectMode = "i"
		case "-r", "--remove":
			collectMode = "r"
		case "--upgrade":
			collectMode = "u"
		default:
			if strings.HasPrefix(arg, "--pm=") {
				cfg.RequestedPM = strings.TrimPrefix(arg, "--pm=")
				continue
			}
			if strings.HasPrefix(arg, "--show=") {
				v := strings.ToLower(strings.TrimPrefix(arg, "--show="))
				switch v {
				case "a", "all":
					cfg.ShowMode = search.FilterAll
					cfg.ShowSet = true
				case "i", "installed":
					cfg.ShowMode = search.FilterInstalled
					cfg.ShowSet = true
				case "u", "upgradeable":
					cfg.ShowMode = search.FilterUpgradeable
					cfg.ShowSet = true
				default:
					return cfg, fmt.Errorf("invalid --show mode %q", v)
				}
				continue
			}
			if strings.HasPrefix(arg, "-") {
				return cfg, fmt.Errorf("unknown option: %s", arg)
			}
			switch collectMode {
			case "i":
				cfg.InstallPkgs = append(cfg.InstallPkgs, arg)
			case "r":
				cfg.RemovePkgs = append(cfg.RemovePkgs, arg)
			case "u":
				cfg.UpgradePkgs = append(cfg.UpgradePkgs, arg)
			default:
				return cfg, fmt.Errorf("unexpected argument: %s", arg)
			}
		}
	}
	return cfg, nil
}

func forwardToWSLIfRequested(argv []string) (handled bool, exitCode int) {
	hasWSL := false
	forwarded := make([]string, 0, len(argv))
	for _, a := range argv {
		if a == "--wsl" {
			hasWSL = true
			continue
		}
		forwarded = append(forwarded, a)
	}
	if !hasWSL || runtime.GOOS != "windows" {
		return false, 0
	}

	wslPath, err := exec.LookPath("wsl.exe")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error: --wsl requires WSL and an installed Linux distribution.")
		return true, 1
	}

	args := []string{"--exec", "pmget"}
	args = append(args, forwarded...)
	cmd := exec.Command(wslPath, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if envPM := os.Getenv("PMGET_PM"); envPM != "" {
		cmd.Env = append(os.Environ(), "WSLENV=PMGET_PM/u", "PMGET_PM="+envPM)
	}
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return true, exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "Error launching pmget in WSL: %v\n", err)
		return true, 1
	}
	return true, 0
}

func printHelp() {
	fmt.Printf(`pmget v%s - Unified Package Manager TUI & CLI
https://github.com/%s
License: Apache-2.0

Install / Upgrade:
  curl -fsSL https://raw.githubusercontent.com/%s/main/install.sh | bash
  pmget --self-upgrade

Usage:
  pmget                       Launch interactive mouse-navigable TUI
  pmget -c [OPTIONS]          Non-interactive CLI mode
  pmget --self-upgrade        Upgrade pmget binary from GitHub Releases

Options:
  -c, --cli                   CLI mode (non-interactive)
  --pm MANAGER                Select backend: %s
                              (overrides PMGET_PM and saved preference)
  --list-pms                  List all detected package managers on this system
  --wsl                       On Windows, execute pmget inside default WSL distro
  --refresh                   Bypass catalog and upgrade caches
  -s, --sudo                  Use privilege elevation (Linux system managers)
  -u, --update                Update package manager metadata cache
  --show [a|i|u]              Initial filter: (a)ll, (i)nstalled, (u)pgradeable
  -i PKG..., --install PKG... Install package(s) (CLI mode)
  -r PKG..., --remove PKG...  Remove package(s) (CLI mode)
  --upgrade PKG...            Upgrade package(s) (CLI mode)
  --autoremove                Remove unused dependencies / clean cache (CLI mode)
  --info PKG                  Show detailed package metadata
  --export                    Print installed package IDs (one per line)
  --import FILE               Install packages listed in FILE (one per line)
  --no-mouse                  Disable terminal mouse reporting (mobile/SSH fallback)
  --search-first              Default to Search-First typing mode (default)
  --nav-mode                  Start in Shortcut/Nav mode (press / to search)
  --self-upgrade              Download and install latest GitHub Release binary
  -v, --version               Show version
  -h, --help                  Show this help

TUI Controls (Search-First Mode):
  Type                        Live fuzzy search (Backspace / Ctrl+W / Ctrl+K clear)
  ↑/↓, PgUp/PgDn, Wheel       Navigate list · Alt+1/2/3/4 or click filter tabs
  Space / ← / → / Dbl-Click   Stage or cycle action (Install / Upgrade / Remove)
  Enter / Click [Apply]       Confirm modal (Enter Jobs · F TTY · A Auth mode)
  Ctrl+U / Ctrl+R / Alt+M     Select all upgrades / Refresh / Update metadata
  Tab / Ctrl+P / Ctrl+V / F1  Toggle sudo / Switch PM / Toggle info preview / Help
  Ctrl+Y / Alt+Y / Ctrl+E     Copy name / Copy CLI command / Export installed list
  Click job / Right-Click job Open full log viewer (Ctrl+L) / Stop or dismiss job
  Esc / Ctrl+C                Clear search (or quit when search is empty)

Preferences:
  Saved automatically to ~/.config/pmget/config.json (override dir via PMGET_CONFIG_DIR).
  Privilege elevation never reads passwords in pmget (sudo ticket -> SUDO_ASKPASS -> pkexec -> TTY).
`, version, upgrade.Repo, upgrade.Repo, strings.Join(pm.AllSupported, ", "))
}

func readImportFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var pkgs []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pkgs = append(pkgs, line)
	}
	return pkgs, sc.Err()
}

func runCLI(ctx context.Context, b pm.Backend, cfg cliConfig) error {
	useSudo := cfg.UseSudo && b.SupportsSudo()
	if cfg.UseSudo && !b.SupportsSudo() {
		fmt.Fprintf(os.Stderr, "%s manages its own privileges (%s); --sudo is ignored.\n", b.Name(), b.SudoHint())
	}

	if cfg.ImportFile != "" {
		imported, err := readImportFile(cfg.ImportFile)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", cfg.ImportFile, err)
		}
		cfg.InstallPkgs = append(cfg.InstallPkgs, imported...)
	}

	sudoTag := ""
	if useSudo {
		sudoTag = " [sudo]"
	}
	fmt.Printf("pmget (%s)%s\n", b.Name(), sudoTag)

	var firstErr error
	runStep := func(label string, action pm.Action, pkgs []string) {
		specs, err := b.BuildAction(action, pkgs, useSudo)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		if len(specs) == 0 {
			return
		}
		fmt.Printf("%s: %s\n", label, strings.Join(pkgs, " "))
		if err := pm.ExecuteSpecs(ctx, specs); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}

	ranAny := false
	if len(cfg.RemovePkgs) > 0 {
		ranAny = true
		runStep("Removing", pm.ActionRemove, cfg.RemovePkgs)
	}
	if len(cfg.InstallPkgs) > 0 {
		ranAny = true
		runStep("Installing", pm.ActionInstall, cfg.InstallPkgs)
	}
	if len(cfg.UpgradePkgs) > 0 {
		ranAny = true
		runStep("Upgrading", pm.ActionUpgrade, cfg.UpgradePkgs)
	}
	if cfg.Autoremove {
		ranAny = true
		if !b.SupportsAutoremove() {
			return fmt.Errorf("%s does not support --autoremove", b.Name())
		}
		specs, err := b.BuildAction(pm.ActionAutoremove, nil, useSudo)
		if err != nil {
			return err
		}
		fmt.Printf("Running autoremove (%s)...\n", b.Name())
		if err := pm.ExecuteSpecs(ctx, specs); err != nil {
			firstErr = err
		}
	}
	if !ranAny && !cfg.UpdateCache {
		fmt.Println("No packages selected.")
	}
	return firstErr
}

func main() {
	if handled, code := forwardToWSLIfRequested(os.Args[1:]); handled {
		os.Exit(code)
	}

	cfg, err := parseArgs(os.Args[1:], os.Getenv("PMGET_PM"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
		os.Exit(1)
	}

	if cfg.ShowHelp {
		printHelp()
		return
	}
	if cfg.ShowVersion {
		fmt.Printf("pmget v%s\n", version)
		return
	}
	if cfg.SelfUpgrade {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := upgrade.SelfUpgrade(ctx, version, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
			os.Exit(1)
		}
		return
	}

	runner := pm.ExecRunner{}
	if cfg.ListPMs {
		all := pm.DetectAll(runner, runtime.GOOS)
		if len(all) == 0 {
			fmt.Println("No supported package managers detected.")
			os.Exit(1)
		}
		for i, b := range all {
			mark := " "
			if i == 0 {
				mark = "*"
			}
			priv := "sudo"
			if !b.SupportsSudo() {
				priv = b.SudoHint()
			}
			fmt.Printf("%s %-10s (%s)\n", mark, b.Name(), priv)
		}
		return
	}

	prefs := config.Default()
	cfgPath, cfgPathErr := config.Path()
	if cfgPathErr == nil && cfgPath != "" {
		loaded, loadErr := config.Load(cfgPath)
		if loadErr != nil {
			fmt.Fprintf(os.Stderr, "pmget: warning: %v (using defaults)\n", loadErr)
		} else {
			prefs = loaded
		}
	}

	backend, allBackends, err := resolveBackendWithPrefs(cfg.RequestedPM, prefs.PM, runner, runtime.GOOS)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	store := cache.DefaultStore()

	if cfg.InfoPkg != "" {
		info, err := backend.FetchInfo(ctx, cfg.InfoPkg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(info)
		return
	}

	if cfg.Export {
		installed, err := backend.FetchInstalled(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
			os.Exit(1)
		}
		ids := make([]string, 0, len(installed))
		for id := range installed {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Println(id)
		}
		return
	}

	if cfg.UpdateCache {
		fmt.Printf("Updating %s metadata...\n", backend.Name())
		specs, err := backend.BuildAction(pm.ActionUpdate, nil, backend.SupportsSudo())
		if err != nil {
			fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
			os.Exit(1)
		}
		if len(specs) == 0 {
			fmt.Printf("%s refreshes metadata automatically.\n", backend.Name())
		} else if err := pm.ExecuteSpecs(ctx, specs); err != nil {
			fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
			os.Exit(1)
		}
		store.Invalidate(backend.Name())
		cfg.Refresh = true
	}

	if cfg.CLIMode {
		if err := runCLI(ctx, backend, cfg); err != nil {
			os.Exit(1)
		}
		store.InvalidateUpgrades(backend.Name())
		return
	}

	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(os.Stderr, "pmget: interactive TUI requires a terminal (use -c for CLI mode)")
		os.Exit(1)
	}

	tuiOpts := buildTUIOptions(cfg, prefs, cfgPath, backend, allBackends, store, runner)
	model := tui.NewModel(tuiOpts)

	progOpts := []tea.ProgramOption{tea.WithAltScreen()}
	if !cfg.NoMouse {
		progOpts = append(progOpts, tea.WithMouseAllMotion())
	}
	prog := tea.NewProgram(model, progOpts...)
	finalAny, err := prog.Run()
	if finalModel, ok := finalAny.(tui.Model); ok {
		finalModel.StopJobs()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "pmget: %v\n", err)
		os.Exit(1)
	}
}

func resolveBackendWithPrefs(requested, savedPM string, r pm.Runner, goos string) (pm.Backend, []pm.Backend, error) {
	if requested != "" {
		return pm.Resolve(requested, r, goos)
	}
	if savedPM != "" {
		if b, all, err := pm.Resolve(savedPM, r, goos); err == nil {
			return b, all, nil
		}
	}
	return pm.Resolve("", r, goos)
}

func buildTUIOptions(cfg cliConfig, prefs config.Prefs, cfgPath string, backend pm.Backend, allBackends []pm.Backend, store *cache.Store, runner pm.Runner) tui.Options {
	initialFilter := cfg.ShowMode
	if !cfg.ShowSet {
		if f, ok := search.ParseFilterMode(prefs.Filter); ok {
			initialFilter = f
		}
	}
	initialAuth := pm.AuthAuto
	if a, ok := pm.ParseAuthPreference(prefs.Auth); ok {
		initialAuth = a
	}
	var saveFn func(config.Prefs) error
	if cfgPath != "" {
		saveFn = func(p config.Prefs) error {
			return config.Save(cfgPath, p)
		}
	}
	sf := prefs.SearchFirst
	if cfg.SearchFirstSet {
		sf = cfg.SearchFirst
	}
	return tui.Options{
		Version:       version,
		OSLabel:       pm.OSLabel(),
		Backend:       backend,
		AllBackends:   allBackends,
		Store:         store,
		Runner:        runner,
		InitialFilter: initialFilter,
		InitialSudo:   cfg.UseSudo || prefs.Sudo,
		InitialAuth:   initialAuth,
		SearchFirst:   &sf,
		PreviewClosed: !prefs.Info,
		SavedPM:       prefs.PM,
		ForceRefresh:  cfg.Refresh,
		SavePrefs:     saveFn,
	}
}
