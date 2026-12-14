package pm

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// aptBackend implements apt, nala, and Termux pkg (shared dpkg/apt-cache queries).
type aptBackend struct {
	name   string // "apt", "nala", or "pkg" (Termux)
	runner Runner
	termux bool
}

func (b *aptBackend) Name() string { return b.name }
func (b *aptBackend) SupportsSudo() bool {
	if b.termux || b.name == "pkg" {
		return false
	}
	return true
}
func (b *aptBackend) SudoHint() string {
	if b.termux || b.name == "pkg" {
		return "Unprivileged (Termux)"
	}
	return ""
}
func (b *aptBackend) SupportsAutoremove() bool   { return true }
func (b *aptBackend) SupportsRemoteSearch() bool { return false }

func (b *aptBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, "apt-cache", "search", ".", "--full")
	if err != nil {
		return nil, fmt.Errorf("apt-cache search failed: %w", err)
	}
	return parseAptCatalog(res.Stdout), nil
}

func parseAptCatalog(raw string) []Package {
	seen := make(map[string]struct{}, 4096)
	var pkgs []Package
	var name, ver, desc string

	flush := func() {
		if name != "" {
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				pkgs = append(pkgs, Package{
					ID:          name,
					Version:     ver,
					Description: desc,
				})
			}
		}
		name, ver, desc = "", "", ""
	}

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "Package: "):
			name = strings.TrimSpace(line[len("Package: "):])
		case strings.HasPrefix(line, "Version: "):
			ver = strings.TrimSpace(line[len("Version: "):])
		case strings.HasPrefix(line, "Description: "):
			desc = strings.TrimSpace(line[len("Description: "):])
		case desc == "" && strings.HasPrefix(line, "Description-en: "):
			desc = strings.TrimSpace(line[len("Description-en: "):])
		}
	}
	flush()

	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].ID < pkgs[j].ID })
	return pkgs
}

func (b *aptBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "dpkg-query", "-W", "-f=${Package}\t${Version}\n")
	if err != nil {
		return nil, fmt.Errorf("dpkg-query failed: %w", err)
	}
	return parseTSVMap(res.Stdout), nil
}

func (b *aptBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "apt", "list", "--upgradeable")
	if err != nil {
		return nil, fmt.Errorf("apt list --upgradeable failed: %w", err)
	}
	return parseAptUpgradeable(res.Stdout), nil
}

func parseAptUpgradeable(raw string) map[string]string {
	out := make(map[string]string)
	for i, line := range strings.Split(raw, "\n") {
		if i == 0 && strings.HasPrefix(line, "Listing") {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "/") {
			continue
		}
		slash := strings.IndexByte(line, '/')
		pkg := line[:slash]
		fields := strings.Fields(line)
		if pkg != "" && len(fields) >= 2 {
			out[pkg] = fields[1]
		}
	}
	return out
}

func (b *aptBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "apt-cache", "show", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("apt-cache show %s failed: %w", pkgID, err)
	}
	return filterAptInfo(res.Stdout), nil
}

func filterAptInfo(raw string) string {
	skipPrefixes := []string{
		"Section:", "Priority:", "Installed", "Essential:",
		"SHA1:", "SHA256:", "SHA512:", "MD5sum:",
		"Description-md5:", "Filename:", "Size:", "Task:",
	}
	var b strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		skip := false
		for _, p := range skipPrefixes {
			if strings.HasPrefix(line, p) {
				skip = true
				break
			}
		}
		if !skip {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

func (b *aptBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *aptBackend) BuildAction(action Action, pkgs []string, useSudo bool) ([]CmdSpec, error) {
	effSudo := useSudo && b.SupportsSudo()
	isRoot := b.runner.IsRoot()
	wrap := func(prog string, args ...string) CmdSpec {
		return WrapSudo(CmdSpec{Program: prog, Args: args}, effSudo, isRoot)
	}
	if b.name == "pkg" {
		switch action {
		case ActionInstall:
			if len(pkgs) == 0 {
				return nil, nil
			}
			return []CmdSpec{wrap("pkg", append([]string{"install", "-y"}, pkgs...)...)}, nil
		case ActionRemove:
			if len(pkgs) == 0 {
				return nil, nil
			}
			return []CmdSpec{wrap("pkg", append([]string{"uninstall", "-y"}, pkgs...)...)}, nil
		case ActionUpgrade:
			if len(pkgs) == 0 {
				return nil, nil
			}
			return []CmdSpec{wrap("pkg", append([]string{"install", "-y"}, pkgs...)...)}, nil
		case ActionUpdate:
			return []CmdSpec{wrap("pkg", "update", "-y")}, nil
		case ActionAutoremove:
			return []CmdSpec{wrap("pkg", "autoclean"), wrap("apt", "autoremove", "-y")}, nil
		default:
			return nil, fmt.Errorf("unsupported action %q for pkg", action)
		}
	}
	switch action {
	case ActionInstall, ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(b.name, append([]string{"install", "-y"}, pkgs...)...)}, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(b.name, append([]string{"remove", "-y"}, pkgs...)...)}, nil
	case ActionUpdate:
		return []CmdSpec{
			wrap(b.name, "clean"),
			wrap(b.name, "update"),
		}, nil
	case ActionAutoremove:
		return []CmdSpec{wrap(b.name, "autoremove", "-y")}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for %s", action, b.name)
	}
}

// dnfBackend implements Fedora/RHEL dnf.
type dnfBackend struct{ runner Runner }

func (b *dnfBackend) Name() string               { return "dnf" }
func (b *dnfBackend) SupportsSudo() bool         { return true }
func (b *dnfBackend) SudoHint() string           { return "" }
func (b *dnfBackend) SupportsAutoremove() bool   { return true }
func (b *dnfBackend) SupportsRemoteSearch() bool { return false }

func (b *dnfBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, "dnf", "repoquery", "--qf", "%{name}\t%{version}-%{release}\t%{summary}")
	if err != nil {
		return nil, fmt.Errorf("dnf repoquery failed: %w", err)
	}
	return parseTSVPackages(res.Stdout), nil
}

func (b *dnfBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "rpm", "-qa", "--queryformat", "%{NAME}\t%{VERSION}-%{RELEASE}\n")
	if err != nil {
		return nil, fmt.Errorf("rpm -qa failed: %w", err)
	}
	return parseTSVMap(res.Stdout), nil
}

func (b *dnfBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "dnf", "list", "updates", "-q")
	if err != nil && res.ExitCode != 100 && res.Stdout == "" {
		return nil, fmt.Errorf("dnf list updates failed: %w", err)
	}
	return parseDnfUpgradeable(res.Stdout), nil
}

func parseDnfUpgradeable(raw string) map[string]string {
	out := make(map[string]string)
	for i, line := range strings.Split(raw, "\n") {
		if i == 0 && strings.Contains(strings.ToLower(line), "available") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			name = name[:dot]
		}
		out[name] = fields[1]
	}
	return out
}

func (b *dnfBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "dnf", "info", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("dnf info %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *dnfBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *dnfBackend) BuildAction(action Action, pkgs []string, useSudo bool) ([]CmdSpec, error) {
	isRoot := b.runner.IsRoot()
	wrap := func(args ...string) CmdSpec {
		return WrapSudo(CmdSpec{Program: "dnf", Args: args}, useSudo, isRoot)
	}
	switch action {
	case ActionInstall:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"install", "-y"}, pkgs...)...)}, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"remove", "-y"}, pkgs...)...)}, nil
	case ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"upgrade", "-y"}, pkgs...)...)}, nil
	case ActionUpdate:
		return []CmdSpec{wrap("clean", "all"), wrap("makecache")}, nil
	case ActionAutoremove:
		return []CmdSpec{wrap("autoremove", "-y")}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for dnf", action)
	}
}

// pacmanBackend implements pacman, paru, and yay (Arch family).
type pacmanBackend struct {
	name   string // "pacman", "paru", "yay"
	runner Runner
}

func (b *pacmanBackend) Name() string { return b.name }

// paru and yay refuse to run as root and invoke sudo internally when needed.
func (b *pacmanBackend) SupportsSudo() bool { return b.name == "pacman" }
func (b *pacmanBackend) SudoHint() string {
	if b.name == "pacman" {
		return ""
	}
	return "Invokes sudo internally"
}
func (b *pacmanBackend) SupportsAutoremove() bool   { return b.name != "pacman" }
func (b *pacmanBackend) SupportsRemoteSearch() bool { return b.name != "pacman" }

func (b *pacmanBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, b.name, "-Sl")
	if err != nil {
		return nil, fmt.Errorf("%s -Sl failed: %w", b.name, err)
	}
	return parsePacmanCatalog(res.Stdout), nil
}

func parsePacmanCatalog(raw string) []Package {
	seen := make(map[string]struct{}, 4096)
	var pkgs []Package
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		repo, name, ver := fields[0], fields[1], fields[2]
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		pkgs = append(pkgs, Package{
			ID:          name,
			Version:     ver,
			Description: "[" + repo + "] " + name,
		})
	}
	return pkgs
}

func (b *pacmanBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, b.name, "-Q")
	if err != nil {
		return nil, fmt.Errorf("%s -Q failed: %w", b.name, err)
	}
	out := make(map[string]string)
	for _, line := range strings.Split(res.Stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			out[fields[0]] = fields[1]
		}
	}
	return out, nil
}

func (b *pacmanBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, b.name, "-Qu")
	// pacman -Qu returns exit code 1 when there are no updates available.
	if err != nil && res.ExitCode != 1 {
		return nil, fmt.Errorf("%s -Qu failed: %w", b.name, err)
	}
	out := make(map[string]string)
	for _, line := range strings.Split(res.Stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 4 {
			out[fields[0]] = fields[3]
		}
	}
	return out, nil
}

func (b *pacmanBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, b.name, "-Si", pkgID)
	if err == nil && strings.TrimSpace(res.Stdout) != "" {
		return strings.TrimSpace(res.Stdout), nil
	}
	res, err = b.runner.Run(ctx, b.name, "-Qi", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("%s info %s failed: %w", b.name, pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *pacmanBackend) SearchRemote(ctx context.Context, query string) ([]Package, error) {
	if b.name == "pacman" || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	res, err := b.runner.Run(ctx, b.name, "-Ss", query)
	if err != nil && res.Stdout == "" {
		return nil, nil
	}
	return parseAurSearch(res.Stdout), nil
}

func parseAurSearch(raw string) []Package {
	lines := strings.Split(raw, "\n")
	var pkgs []Package
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r")
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.Contains(fields[0], "/") {
			continue
		}
		parts := strings.SplitN(fields[0], "/", 2)
		repo, name, ver := parts[0], parts[1], fields[1]
		desc := "[" + repo + "]"
		if i+1 < len(lines) && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t")) {
			desc = "[" + repo + "] " + strings.TrimSpace(lines[i+1])
			i++
		}
		pkgs = append(pkgs, Package{ID: name, Version: ver, Description: desc})
	}
	return pkgs
}

func (b *pacmanBackend) BuildAction(action Action, pkgs []string, useSudo bool) ([]CmdSpec, error) {
	effSudo := useSudo && b.SupportsSudo()
	isRoot := b.runner.IsRoot()
	wrap := func(args ...string) CmdSpec {
		return WrapSudo(CmdSpec{Program: b.name, Args: args}, effSudo, isRoot)
	}
	switch action {
	case ActionInstall, ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"-S", "--noconfirm"}, pkgs...)...)}, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"-R", "--noconfirm"}, pkgs...)...)}, nil
	case ActionUpdate:
		if b.name == "pacman" {
			return []CmdSpec{wrap("-Sc", "--noconfirm"), wrap("-Sy")}, nil
		}
		return []CmdSpec{wrap("-Sy")}, nil
	case ActionAutoremove:
		if b.name == "paru" {
			return []CmdSpec{wrap("-c", "--noconfirm")}, nil
		}
		if b.name == "yay" {
			return []CmdSpec{wrap("-Yc", "--noconfirm")}, nil
		}
		return nil, fmt.Errorf("autoremove not supported directly for pacman")
	default:
		return nil, fmt.Errorf("unsupported action %q for %s", action, b.name)
	}
}

// zypperBackend implements openSUSE zypper.
type zypperBackend struct{ runner Runner }

func (b *zypperBackend) Name() string               { return "zypper" }
func (b *zypperBackend) SupportsSudo() bool         { return true }
func (b *zypperBackend) SudoHint() string           { return "" }
func (b *zypperBackend) SupportsAutoremove() bool   { return false }
func (b *zypperBackend) SupportsRemoteSearch() bool { return false }

func (b *zypperBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, "zypper", "packages")
	if err != nil {
		return nil, fmt.Errorf("zypper packages failed: %w", err)
	}
	return parseZypperCatalog(res.Stdout), nil
}

func parseZypperCatalog(raw string) []Package {
	var pkgs []Package
	seen := make(map[string]struct{})
	for i, line := range strings.Split(raw, "\n") {
		if i < 4 {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 4 {
			continue
		}
		name := strings.TrimSpace(parts[2])
		ver := strings.TrimSpace(parts[3])
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		pkgs = append(pkgs, Package{ID: name, Version: ver, Description: name})
	}
	return pkgs
}

func (b *zypperBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "rpm", "-qa", "--queryformat", "%{NAME}\t%{VERSION}-%{RELEASE}\n")
	if err != nil {
		return nil, fmt.Errorf("rpm -qa failed: %w", err)
	}
	return parseTSVMap(res.Stdout), nil
}

func (b *zypperBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "zypper", "list-updates")
	if err != nil {
		return nil, fmt.Errorf("zypper list-updates failed: %w", err)
	}
	out := make(map[string]string)
	for i, line := range strings.Split(res.Stdout, "\n") {
		if i < 4 {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 5 {
			continue
		}
		name := strings.TrimSpace(parts[2])
		ver := strings.TrimSpace(parts[4])
		if name != "" && ver != "" {
			out[name] = ver
		}
	}
	return out, nil
}

func (b *zypperBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "zypper", "info", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("zypper info %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *zypperBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *zypperBackend) BuildAction(action Action, pkgs []string, useSudo bool) ([]CmdSpec, error) {
	isRoot := b.runner.IsRoot()
	wrap := func(args ...string) CmdSpec {
		return WrapSudo(CmdSpec{Program: "zypper", Args: args}, useSudo, isRoot)
	}
	switch action {
	case ActionInstall:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"install", "-y"}, pkgs...)...)}, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"remove", "-y"}, pkgs...)...)}, nil
	case ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"update", "-y"}, pkgs...)...)}, nil
	case ActionUpdate:
		return []CmdSpec{wrap("clean", "-a"), wrap("refresh")}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for zypper", action)
	}
}

// apkBackend implements Alpine Linux apk.
type apkBackend struct{ runner Runner }

func (b *apkBackend) Name() string               { return "apk" }
func (b *apkBackend) SupportsSudo() bool         { return true }
func (b *apkBackend) SudoHint() string           { return "" }
func (b *apkBackend) SupportsAutoremove() bool   { return false }
func (b *apkBackend) SupportsRemoteSearch() bool { return false }

func (b *apkBackend) FetchCatalog(ctx context.Context) ([]Package, error) {
	res, err := b.runner.Run(ctx, "apk", "search", "-v")
	if err != nil {
		return nil, fmt.Errorf("apk search failed: %w", err)
	}
	return parseApkCatalog(res.Stdout), nil
}

func splitApkNameVersion(token string) (string, string) {
	for i := 0; i < len(token)-1; i++ {
		if token[i] == '-' && token[i+1] >= '0' && token[i+1] <= '9' {
			return token[:i], token[i+1:]
		}
	}
	return token, ""
}

func parseApkCatalog(raw string) []Package {
	var pkgs []Package
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		left, desc, hasDesc := strings.Cut(line, " - ")
		name, ver := splitApkNameVersion(strings.TrimSpace(left))
		if name == "" {
			continue
		}
		if !hasDesc {
			desc = ""
		}
		pkgs = append(pkgs, Package{ID: name, Version: ver, Description: strings.TrimSpace(desc)})
	}
	return pkgs
}

func (b *apkBackend) FetchInstalled(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "apk", "info", "-v")
	if err != nil {
		return nil, fmt.Errorf("apk info -v failed: %w", err)
	}
	out := make(map[string]string)
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, ver := splitApkNameVersion(line)
		if name != "" {
			out[name] = ver
		}
	}
	return out, nil
}

func (b *apkBackend) FetchUpgradeable(ctx context.Context) (map[string]string, error) {
	res, err := b.runner.Run(ctx, "apk", "version", "-u")
	if err != nil {
		return nil, fmt.Errorf("apk version -u failed: %w", err)
	}
	out := make(map[string]string)
	for _, line := range strings.Split(res.Stdout, "\n") {
		left, right, ok := strings.Cut(line, " < ")
		if !ok {
			continue
		}
		name, _ := splitApkNameVersion(strings.TrimSpace(left))
		if name != "" {
			out[name] = strings.TrimSpace(right)
		}
	}
	return out, nil
}

func (b *apkBackend) FetchInfo(ctx context.Context, pkgID string) (string, error) {
	res, err := b.runner.Run(ctx, "apk", "info", "-a", pkgID)
	if err != nil && res.Stdout == "" {
		return "", fmt.Errorf("apk info -a %s failed: %w", pkgID, err)
	}
	return strings.TrimSpace(res.Stdout), nil
}

func (b *apkBackend) SearchRemote(context.Context, string) ([]Package, error) { return nil, nil }

func (b *apkBackend) BuildAction(action Action, pkgs []string, useSudo bool) ([]CmdSpec, error) {
	isRoot := b.runner.IsRoot()
	wrap := func(args ...string) CmdSpec {
		return WrapSudo(CmdSpec{Program: "apk", Args: args}, useSudo, isRoot)
	}
	switch action {
	case ActionInstall:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"add"}, pkgs...)...)}, nil
	case ActionRemove:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"del"}, pkgs...)...)}, nil
	case ActionUpgrade:
		if len(pkgs) == 0 {
			return nil, nil
		}
		return []CmdSpec{wrap(append([]string{"upgrade"}, pkgs...)...)}, nil
	case ActionUpdate:
		return []CmdSpec{wrap("cache", "clean"), wrap("update")}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q for apk", action)
	}
}

func parseTSVMap(raw string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if parts[0] == "" {
			continue
		}
		ver := ""
		if len(parts) > 1 {
			ver = strings.TrimSpace(parts[1])
		}
		out[strings.TrimSpace(parts[0])] = ver
	}
	return out
}

func parseTSVPackages(raw string) []Package {
	var pkgs []Package
	seen := make(map[string]struct{})
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		name := strings.TrimSpace(parts[0])
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		ver, desc := "", ""
		if len(parts) > 1 {
			ver = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			desc = strings.TrimSpace(parts[2])
		}
		pkgs = append(pkgs, Package{ID: name, Version: ver, Description: desc})
	}
	return pkgs
}
