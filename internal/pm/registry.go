package pm

import (
	"fmt"
	"runtime"
	"strings"
)

// AllSupported lists every package manager supported by pmget v2.
var AllSupported = []string{
	"pkg", "nala", "apt", "dnf", "paru", "yay", "pacman", "zypper", "apk",
	"flatpak", "snap", "brew", "winget", "choco", "scoop",
}

// CandidatesForOS returns detection priority order for the given GOOS.
func CandidatesForOS(goos string) []string {
	if goos == "android" || (goos == runtime.GOOS && IsTermux()) {
		return []string{"pkg", "apt", "nala", "brew", "dnf", "paru", "yay", "pacman", "zypper", "apk", "flatpak", "snap", "winget", "scoop", "choco"}
	}
	switch goos {
	case "windows":
		return []string{"winget", "scoop", "choco", "brew", "nala", "apt", "dnf", "paru", "yay", "pacman", "zypper", "apk", "flatpak", "snap"}
	case "darwin":
		return []string{"brew", "nala", "apt", "dnf", "paru", "yay", "pacman", "zypper", "apk", "flatpak", "snap", "winget", "scoop", "choco"}
	default:
		return []string{"nala", "apt", "dnf", "paru", "yay", "pacman", "zypper", "apk", "flatpak", "snap", "brew", "winget", "scoop", "choco"}
	}
}

// NewByName constructs a Backend by name using r.
func NewByName(name string, r Runner, goos string) (Backend, error) {
	if goos == "" {
		goos = runtime.GOOS
	}
	onTermux := goos == "android" || (goos == runtime.GOOS && IsTermux())
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "pkg":
		return &aptBackend{name: "pkg", runner: r, termux: true}, nil
	case "nala":
		return &aptBackend{name: "nala", runner: r, termux: onTermux}, nil
	case "apt":
		return &aptBackend{name: "apt", runner: r, termux: onTermux}, nil
	case "dnf":
		return &dnfBackend{runner: r}, nil
	case "pacman":
		return &pacmanBackend{name: "pacman", runner: r}, nil
	case "paru":
		return &pacmanBackend{name: "paru", runner: r}, nil
	case "yay":
		return &pacmanBackend{name: "yay", runner: r}, nil
	case "zypper":
		return &zypperBackend{runner: r}, nil
	case "apk":
		return &apkBackend{runner: r}, nil
	case "flatpak":
		return &flatpakBackend{runner: r}, nil
	case "snap":
		return &snapBackend{runner: r}, nil
	case "brew":
		return &brewBackend{runner: r, goos: goos}, nil
	case "winget":
		return &wingetBackend{runner: r}, nil
	case "choco":
		return &chocoBackend{runner: r}, nil
	case "scoop":
		return &scoopBackend{runner: r}, nil
	default:
		return nil, fmt.Errorf("unsupported package manager: %s (supported: %s)", name, strings.Join(AllSupported, ", "))
	}
}

// DetectAll returns all supported backends currently installed on PATH,
// ordered by platform preference.
func DetectAll(r Runner, goos string) []Backend {
	if goos == "" {
		goos = runtime.GOOS
	}
	var found []Backend
	for _, name := range CandidatesForOS(goos) {
		if _, err := r.LookPath(name); err == nil {
			if b, err := NewByName(name, r, goos); err == nil {
				found = append(found, b)
			}
		}
	}
	return found
}

// Resolve selects either the explicitly requested PM (from --pm / PMGET_PM)
// or the highest-priority detected PM on the machine.
func Resolve(requested string, r Runner, goos string) (Backend, []Backend, error) {
	if goos == "" {
		goos = runtime.GOOS
	}
	all := DetectAll(r, goos)
	if requested != "" {
		b, err := NewByName(requested, r, goos)
		if err != nil {
			return nil, all, err
		}
		if _, err := r.LookPath(b.Name()); err != nil {
			return nil, all, fmt.Errorf("package manager %q not found in PATH", b.Name())
		}
		return b, all, nil
	}
	if len(all) == 0 {
		return nil, nil, fmt.Errorf("no supported package manager found in PATH (%s)", strings.Join(AllSupported, ", "))
	}
	return all[0], all, nil
}
