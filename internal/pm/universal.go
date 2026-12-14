package pm

import (
	"context"
	"fmt"
	"regexp"
	"runtime"
	"strings"
)

// brewBackend implements Homebrew (formulae on Linux/macOS, plus casks on macOS).
type brewBackend struct {
	runner Runner
	goos   string
}

func (b *brewBackend) Name() string               { return "brew" }
func (b *brewBackend) SupportsSudo() bool         { return false }
func (b *brewBackend) SudoHint() string           { return "Managed by Homebrew" }
func (b *brewBackend) SupportsAutoremove() bool   { return true }
func (b *brewBackend) SupportsRemoteSearch() bool { return false }

func (b *brewBackend) kinds() []string {
	if b.goos == "darwin" {
		return []string{"formula", "cask"}
	}
	return []string{"formula"}
}

var brewTokenRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@+._/-]*$`)

func (b *brewBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	var pkgs []Package
	for _, kind := range b.kinds() {
		res, err := b.runner.Run(ctx, "brew", "search", "--"+kind, "/.*/")
		if err != nil {
			return nil, fmt.Errorf("brew search --%s failed: %w", kind, err)
		}
		for _, line := range strings.Split(res.Stdout, "\n") {
			tok := strings.TrimSpace(line)
			if !brewTokenRe.MatchString(tok) {
				continue
			}
			pkgs = append(pkgs, Package{
				ID:          kind + ":" + tok,
				Version:     "",
				Description: tok,
			})
		}
	}
	return pkgs, nil
}

func (b *brewBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	out := make(map[string]string)
	for _, kind := range b.kinds() {
		res, err := b.runner.Run(ctx, "brew", "list", "--"+kind, "--versions")
		if err != nil {
			return nil, fmt.Errorf("brew list --%s failed: %w", kind, err)
		}
		for _, line := range strings.Split(res.Stdout, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				out[kind+":"+fields[0]] = fields[len(fields)-1]
			}
		}
	}
	return out, nil
}

func (b *brewBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	out := make(map[string]string)
	for _, kind := range b.kinds() {
		res, err := b.runner.Run(ctx, "brew", "outdated", "--"+kind, "--verbose")
		if err != nil {
			return nil, fmt.Errorf("brew outdated --%s failed: %w", kind, err)
		}
		for _, line := range strings.Split(res.Stdout, "\n") {
			if strings.Contains(line, "[pinned at ") {
				continue
			}
			var sep string
			if strings.Contains(line, " < ") {
				sep = " < "
			} else if strings.Contains(line, " != ") {
				sep = " != "
			} else {
				continue
			}
			left, right, _ := strings.Cut(line, sep)
			fields := strings.Fields(left)
			if len(fields) == 0 {
				continue
			}
			ver := strings.TrimSpace(right)
			if ver != "" {
				out[kind+":"+fields[0]] = ver
			}
		}
	}
	return out, nil
}

func (b *brewBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	var args []string
	switch {
	case strings.HasPrefix(pkgID, "formula:"):
		args = []string{"info", "--formula", strings.TrimPrefix(pkgID, "formula:")}
	case strings.HasPrefix(pkgID, "cask:"):
		args = []string{"info", "--cask", strings.TrimPrefix(pkgID, "cask:")}
	default:
		args = []string{"info", pkgID}
	}
	res, err := b.runner.Run(ctx, "brew", args...)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("brew info %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *brewBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *brewBackend) BuildAction(action Action, pkgs []string, _ bool) ([]CmdSpec, error) {
	switch action {
	case ActionUpdate:
		return []CmdSpec{{Program: "brew", Args: []string{"update"}}}, nil
	case ActionAutoremove:
		return []CmdSpec{
			{Program: "brew", Args: []string{"autoremove"}},
			{Program: "brew", Args: []string{"cleanup"}},
		}, nil
	case ActionInstall, ActionRemove, ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		verb := string(action)
		if action == ActionRemove {
			verb = "uninstall"
		}
		specs := make([]CmdSpec, 0, len(pkgs))
		for _, pkg := range pkgs {
			switch {
			case strings.HasPrefix(pkg, "formula:"):
				specs = append(specs, CmdSpec{Program: "brew", Args: []string{verb, "--formula", strings.TrimPrefix(pkg, "formula:")}})
			case strings.HasPrefix(pkg, "cask:"):
				specs = append(specs, CmdSpec{Program: "brew", Args: []string{verb, "--cask", strings.TrimPrefix(pkg, "cask:")}})
			default:
				specs = append(specs, CmdSpec{Program: "brew", Args: []string{verb, pkg}})
			}
		}
		return specs, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for brew", action)
	}
}

// flatpakBackend implements Flatpak on Linux.
type flatpakBackend struct{ runner Runner }

func (b *flatpakBackend) Name() string               { return "flatpak" }
func (b *flatpakBackend) SupportsSudo() bool         { return false }
func (b *flatpakBackend) SudoHint() string           { return "Managed by Polkit / Flatpak" }
func (b *flatpakBackend) SupportsAutoremove() bool   { return true }
func (b *flatpakBackend) SupportsRemoteSearch() bool { return false }

func (b *flatpakBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, "flatpak", "remote-ls", "--app", "--columns=application,version,name,description")
	if err != nil {
		return nil, fmt.Errorf("flatpak remote-ls failed: %w", err)
	}
	return parseFlatpakCatalog(res.Stdout), nil
}

func parseFlatpakCatalog(raw string) []Package {
	seen := make(map[string]struct{}, 1024)
	var pkgs []Package
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		id := strings.TrimSpace(parts[0])
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ver, name, summary := "", "", ""
		if len(parts) > 1 {
			ver = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			name = strings.TrimSpace(parts[2])
		}
		if len(parts) > 3 {
			summary = strings.TrimSpace(parts[3])
		}
		desc := name
		if name != "" && summary != "" {
			desc = name + " — " + summary
		} else if summary != "" {
			desc = summary
		}
		pkgs = append(pkgs, Package{ID: id, Version: ver, Description: desc})
	}
	return pkgs
}

func (b *flatpakBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "flatpak", "list", "--app", "--columns=application,version")
	if err != nil {
		return nil, fmt.Errorf("flatpak list failed: %w", err)
	}
	return parseTSVMap(res.Stdout), nil
}

func (b *flatpakBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "flatpak", "remote-ls", "--updates", "--app", "--columns=application,version")
	if err != nil {
		return nil, fmt.Errorf("flatpak remote-ls --updates failed: %w", err)
	}
	return parseTSVMap(res.Stdout), nil
}

func (b *flatpakBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "flatpak", "info", pkgID)
	if err == nil && strings.TrimSpace(res.Stdout) != "" {
		return strings.TrimSpace(res.Stdout), nil
	}
	res, err = b.runner.Run(ctx, "flatpak", "remote-info", "flathub", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("flatpak info %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *flatpakBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *flatpakBackend) BuildAction(action Action, pkgs []string, _ bool) ([]CmdSpec, error) {
	switch action {
	case ActionInstall:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{{Program: "flatpak", Args: append([]string{"install", "-y"}, pkgs...)}}, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{{Program: "flatpak", Args: append([]string{"uninstall", "-y"}, pkgs...)}}, nil
	case ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{{Program: "flatpak", Args: append([]string{"update", "-y"}, pkgs...)}}, nil
	case ActionUpdate:
		return []CmdSpec{{Program: "flatpak", Args: []string{"update", "--appstream"}}}, nil
	case ActionAutoremove:
		return []CmdSpec{{Program: "flatpak", Args: []string{"uninstall", "--unused", "-y"}}}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for flatpak", action)
	}
}

// snapBackend implements Ubuntu Snap packages.
type snapBackend struct{ runner Runner }

func (b *snapBackend) Name() string               { return "snap" }
func (b *snapBackend) SupportsSudo() bool         { return true }
func (b *snapBackend) SudoHint() string           { return "" }
func (b *snapBackend) SupportsAutoremove() bool   { return false }
func (b *snapBackend) SupportsRemoteSearch() bool { return true }

func (b *snapBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, "snap", "find", "")
	if err != nil && res.Stdout == "" {
		return nil, fmt.Errorf("snap find failed: %w", err)
	}
	return parseSnapFind(res.Stdout), nil
}

func (b *snapBackend) SearchRemote(ctx context.Context, query string) ([]Package, error) {
	res, err := b.runner.Run(ctx, "snap", "find", query)
	if err != nil && res.Stdout == "" {
		return nil, nil
	}
	return parseSnapFind(res.Stdout), nil
}

func parseSnapFind(raw string) []Package {
	var pkgs []Package
	inTable := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !inTable {
			if strings.HasPrefix(trimmed, "Name ") || strings.HasPrefix(trimmed, "Name\t") {
				inTable = true
			}
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 4 {
			continue
		}
		name, ver := fields[0], fields[1]
		desc := ""
		if len(fields) >= 5 {
			desc = strings.Join(fields[4:], " ")
		}
		pkgs = append(pkgs, Package{ID: name, Version: ver, Description: desc})
	}
	return pkgs
}

func (b *snapBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "snap", "list")
	if err != nil {
		return nil, fmt.Errorf("snap list failed: %w", err)
	}
	return parseSnapTableMap(res.Stdout), nil
}

func (b *snapBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "snap", "refresh", "--list")
	// "All snaps up to date." exits 0 with empty stdout or stderr message.
	if err != nil && res.Stdout == "" {
		return map[string]string{}, nil
	}
	return parseSnapTableMap(res.Stdout), nil
}

func parseSnapTableMap(raw string) map[string]string {
	out := make(map[string]string)
	inTable := false
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !inTable {
			if strings.HasPrefix(trimmed, "Name ") || strings.HasPrefix(trimmed, "Name\t") {
				inTable = true
			}
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 {
			out[fields[0]] = fields[1]
		}
	}
	return out
}

func (b *snapBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "snap", "info", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("snap info %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *snapBackend) BuildAction(action Action, pkgs []string, useSudo bool) ([]CmdSpec, error) {
	isRoot := b.runner.IsRoot()
	wrap := func(args ...string) CmdSpec {
		return WrapSudo(CmdSpec{Program: "snap", Args: args}, useSudo, isRoot)
	}
	switch action {
	case ActionInstall:
		if len(pkgs) == 0 {
			return nil, nil
		}
		specs := make([]CmdSpec, 0, len(pkgs))
		for _, p := range pkgs {
			specs = append(specs, wrap("install", p))
		}
		return specs, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"remove"}, pkgs...)...)}, nil
	case ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"refresh"}, pkgs...)...)}, nil
	case ActionUpdate:
		return []CmdSpec{wrap("refresh", "--list")}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for snap", action)
	}
}

func newBrewBackend(r Runner) *brewBackend {
	return &brewBackend{runner: r, goos: runtime.GOOS}
}
