package pm

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	wingetDashRe = regexp.MustCompile(`^-[- ]+$`)
	wingetIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	chocoIDRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// wingetBackend implements Windows Package Manager (winget).
type wingetBackend struct{ runner Runner }

func (b *wingetBackend) Name() string               { return "winget" }
func (b *wingetBackend) SupportsSudo() bool         { return false }
func (b *wingetBackend) SudoHint() string           { return "Managed by WinGet / UAC" }
func (b *wingetBackend) SupportsAutoremove() bool   { return false }
func (b *wingetBackend) SupportsRemoteSearch() bool { return false }

func (b *wingetBackend) query(ctx context.Context, args ...string) (string, error) {
	full := append(args, "--source", "winget", "--accept-source-agreements", "--disable-interactivity")
	res, err := b.runner.Run(ctx, "winget", full...)
	// APPINSTALLER_CLI_ERROR_NO_APPLICATIONS_FOUND (0x8A150014, reduced mod 256 == 20).
	if res.ExitCode == 20 || uint32(res.ExitCode) == 0x8A150014 {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("winget query failed (exit %d): %s", res.ExitCode, strings.TrimSpace(res.Stdout+res.Stderr))
	}
	return res.Stdout, nil
}

// ParseWingetTable parses WinGet's localized, fixed-width UTF-8 column tables.
// mode: "packages", "installed", or "upgradeable".
func ParseWingetTable(raw, mode string) ([]Package, map[string]string) {
	var headerRunes []rune
	var colStarts []int
	inTable := false

	var pkgs []Package
	verMap := make(map[string]string)

	for _, line := range strings.Split(raw, "\n") {
		line = strings.ReplaceAll(line, "\r", "")
		line = ansiEscapeRe.ReplaceAllString(line, "")

		if wingetDashRe.MatchString(line) {
			colStarts = headerColumnOffsets(headerRunes)
			inTable = len(colStarts) >= 3
			continue
		}
		if !inTable {
			headerRunes = []rune(line)
			continue
		}

		cols := sliceRuneColumns([]rune(line), colStarts)
		if len(cols) < 3 {
			continue
		}
		name, id, ver := cols[0], cols[1], cols[2]
		if ver == "" || strings.Contains(id, "…") || strings.Contains(id, "...") || !wingetIDRe.MatchString(id) {
			continue
		}
		switch mode {
		case "packages":
			pkgs = append(pkgs, Package{ID: id, Version: ver, Description: name})
		case "installed":
			verMap[id] = ver
		case "upgradeable":
			if len(cols) >= 4 && cols[3] != "" {
				verMap[id] = cols[3]
			}
		}
	}
	return pkgs, verMap
}

func headerColumnOffsets(header []rune) []int {
	var starts []int
	inWord := false
	for i, r := range header {
		if r != ' ' {
			if !inWord {
				starts = append(starts, i)
				inWord = true
			}
		} else {
			inWord = false
		}
	}
	return starts
}

func sliceRuneColumns(row []rune, starts []int) []string {
	cols := make([]string, len(starts))
	n := len(row)
	for i, start := range starts {
		if start >= n {
			cols[i] = ""
			continue
		}
		end := n
		if i+1 < len(starts) && starts[i+1] < end {
			end = starts[i+1]
		}
		cols[i] = strings.TrimSpace(string(row[start:end]))
	}
	return cols
}

var _ = utf8.RuneCountInString

func (b *wingetBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	out, err := b.query(ctx, "search", "--query", "")
	if err != nil {
		return nil, err
	}
	pkgs, _ := ParseWingetTable(out, "packages")
	return pkgs, nil
}

func (b *wingetBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	out, err := b.query(ctx, "list")
	if err != nil {
		return nil, err
	}
	_, m := ParseWingetTable(out, "installed")
	return m, nil
}

func (b *wingetBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	out, err := b.query(ctx, "list", "--upgrade-available")
	if err != nil {
		return nil, err
	}
	_, m := ParseWingetTable(out, "upgradeable")
	return m, nil
}

func (b *wingetBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "winget", "show", "--id", pkgID, "--exact", "--source", "winget", "--accept-source-agreements", "--disable-interactivity")
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("winget show %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *wingetBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *wingetBackend) BuildAction(action Action, pkgs []string, _ bool) ([]CmdSpec, error) {
	switch action {
	case ActionUpdate:
		return []CmdSpec{{Program: "winget", Args: []string{"source", "update", "--disable-interactivity"}}}, nil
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
			args := []string{verb, "--id", pkg, "--exact", "--source", "winget", "--accept-source-agreements", "--disable-interactivity"}
			if action != ActionRemove {
				args = append(args, "--accept-package-agreements")
			}
			specs = append(specs, CmdSpec{Program: "winget", Args: args})
		}
		return specs, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for winget", action)
	}
}

// chocoBackend implements Chocolatey CLI 2+ on Windows.
type chocoBackend struct{ runner Runner }

func (b *chocoBackend) Name() string               { return "choco" }
func (b *chocoBackend) SupportsSudo() bool         { return false }
func (b *chocoBackend) SudoHint() string           { return "Run elevated terminal for Chocolatey" }
func (b *chocoBackend) SupportsAutoremove() bool   { return false }
func (b *chocoBackend) SupportsRemoteSearch() bool { return false }

func (b *chocoBackend) query(ctx context.Context, args ...string) (string, error) {
	full := append(args, "--limit-output", "--no-color")
	res, err := b.runner.Run(ctx, "choco", full...)
	// Enhanced exit code 2 means no results or outdated packages found.
	if err != nil && res.ExitCode != 2 {
		return "", fmt.Errorf("choco query failed (exit %d): %s", res.ExitCode, strings.TrimSpace(res.Stdout+res.Stderr))
	}
	return res.Stdout, nil
}

// ParseChocoTable parses Chocolatey --limit-output pipe-delimited output.
func ParseChocoTable(raw, mode string) ([]Package, map[string]string) {
	var pkgs []Package
	verMap := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		parts := strings.Split(line, "|")
		if len(parts) < 2 || !chocoIDRe.MatchString(parts[0]) {
			continue
		}
		switch mode {
		case "packages":
			pkgs = append(pkgs, Package{ID: parts[0], Version: parts[1], Description: parts[0]})
		case "installed":
			verMap[parts[0]] = parts[1]
		case "upgradeable":
			if len(parts) >= 4 && strings.ToLower(strings.TrimSpace(parts[3])) != "true" {
				verMap[parts[0]] = parts[2]
			}
		}
	}
	return pkgs, verMap
}

func (b *chocoBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	out, err := b.query(ctx, "search")
	if err != nil {
		return nil, err
	}
	pkgs, _ := ParseChocoTable(out, "packages")
	return pkgs, nil
}

func (b *chocoBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	out, err := b.query(ctx, "list")
	if err != nil {
		return nil, err
	}
	_, m := ParseChocoTable(out, "installed")
	return m, nil
}

func (b *chocoBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	out, err := b.query(ctx, "outdated")
	if err != nil {
		return nil, err
	}
	_, m := ParseChocoTable(out, "upgradeable")
	return m, nil
}

func (b *chocoBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "choco", "info", pkgID, "--no-color")
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("choco info %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *chocoBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *chocoBackend) BuildAction(action Action, pkgs []string, _ bool) ([]CmdSpec, error) {
	// 1641/3010 (and mod-256 105/194) mean success with reboot initiated/required.
	accept := []int{1641, 3010, 105, 194}
	switch action {
	case ActionUpdate:
		return nil, nil // Chocolatey refreshes repository metadata on each query.
	case ActionInstall, ActionRemove, ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		verb := string(action)
		if action == ActionRemove {
			verb = "uninstall"
		}
		args := append([]string{verb}, pkgs...)
		args = append(args, "--yes", "--no-progress")
		return []CmdSpec{{Program: "choco", Args: args, AcceptCodes: accept}}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for choco", action)
	}
}

// scoopBackend implements Scoop on Windows.
type scoopBackend struct{ runner Runner }

func (b *scoopBackend) Name() string               { return "scoop" }
func (b *scoopBackend) SupportsSudo() bool         { return false }
func (b *scoopBackend) SudoHint() string           { return "User-scoped (Scoop)" }
func (b *scoopBackend) SupportsAutoremove() bool   { return true }
func (b *scoopBackend) SupportsRemoteSearch() bool { return false }

func (b *scoopBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, "scoop", "search")
	if err != nil && res.Stdout == "" {
		return nil, fmt.Errorf("scoop search failed: %w", err)
	}
	return parseScoopTable(res.Stdout), nil
}

func parseScoopTable(raw string) []Package {
	var pkgs []Package
	inTable := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.ReplaceAll(line, "\r", ""))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "---") {
			inTable = true
			continue
		}
		if !inTable {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		desc := ""
		if len(fields) >= 3 {
			desc = "[" + fields[2] + "]"
			if len(fields) >= 4 {
				desc += " " + strings.Join(fields[3:], " ")
			}
		}
		pkgs = append(pkgs, Package{ID: fields[0], Version: fields[1], Description: desc})
	}
	return pkgs
}

func (b *scoopBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "scoop", "list")
	if err != nil && res.Stdout == "" {
		return nil, fmt.Errorf("scoop list failed: %w", err)
	}
	out := make(map[string]string)
	for _, p := range parseScoopTable(res.Stdout) {
		out[p.ID] = p.Version
	}
	return out, nil
}

func (b *scoopBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "scoop", "status")
	if err != nil && res.Stdout == "" {
		return map[string]string{}, nil
	}
	out := make(map[string]string)
	inTable := false
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(strings.ReplaceAll(line, "\r", ""))
		if strings.HasPrefix(line, "---") {
			inTable = true
			continue
		}
		if !inTable || line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[1] != fields[2] {
			out[fields[0]] = fields[2]
		}
	}
	return out, nil
}

func (b *scoopBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "scoop", "info", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("scoop info %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *scoopBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *scoopBackend) BuildAction(action Action, pkgs []string, _ bool) ([]CmdSpec, error) {
	switch action {
	case ActionInstall:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{{Program: "scoop", Args: append([]string{"install"}, pkgs...)}}, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{{Program: "scoop", Args: append([]string{"uninstall"}, pkgs...)}}, nil
	case ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{{Program: "scoop", Args: append([]string{"update"}, pkgs...)}}, nil
	case ActionUpdate:
		return []CmdSpec{{Program: "scoop", Args: []string{"update"}}}, nil
	case ActionAutoremove:
		return []CmdSpec{{Program: "scoop", Args: []string{"cleanup", "*"}}}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for scoop", action)
	}
}
