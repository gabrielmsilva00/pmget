package pm

import (
	"context"
	"os"
	"runtime"
	"strings"
)

// Package represents a single normalized package record across any backend.
type Package struct {
	ID          string // Exact identifier passed to backend commands (e.g., "vim", "Git.Git", "formula:wget")
	Version     string // Available / catalog version (may be empty)
	Description string // Display name or summary
}

// Action represents a package mutation or maintenance operation.
type Action string

const (
	ActionInstall    Action = "install"
	ActionRemove     Action = "remove"
	ActionUpgrade    Action = "upgrade"
	ActionUpdate     Action = "update"
	ActionAutoremove Action = "autoremove"
)

// CmdSpec describes an external command invocation and accepted non-zero exit codes.
type CmdSpec struct {
	Program     string
	Args        []string
	AcceptCodes []int // Additional exit codes treated as success (e.g., Chocolatey 1641/3010)
}

// CommandLine returns a human-readable shell-like representation of the command.
func (c CmdSpec) CommandLine() string {
	parts := make([]string, 0, 1+len(c.Args))
	parts = append(parts, c.Program)
	for _, a := range c.Args {
		if a == "" || strings.ContainsAny(a, " \t\n\"'\\$") {
			parts = append(parts, `"`+strings.ReplaceAll(a, `"`, `\"`)+`"`)
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

// Backend defines the contract implemented by every supported package manager.
type Backend interface {
	Name() string
	SupportsSudo() bool
	SudoHint() string
	SupportsAutoremove() bool
	SupportsRemoteSearch() bool

	FetchCatalog(ctx context.Context) ([]Package, error)
	FetchInstalled(ctx context.Context) (map[string]string, error)
	FetchUpgradeable(ctx context.Context) (map[string]string, error)
	FetchInfo(ctx context.Context, pkgID string) (string, error)
	SearchRemote(ctx context.Context, query string) ([]Package, error)

	BuildAction(action Action, pkgs []string, useSudo bool) ([]CmdSpec, error)
}

// RunResult holds captured stdout/stderr and exit status from a Runner invocation.
type RunResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Runner abstracts command execution and PATH lookup for deterministic testing.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (RunResult, error)
	LookPath(file string) (string, error)
	IsRoot() bool
}

// IsTermux reports whether pmget is running inside Termux on Android.
func IsTermux() bool {
	return isTermuxEnv(runtime.GOOS, os.Getenv("TERMUX_VERSION"), os.Getenv("PREFIX"))
}

func isTermuxEnv(goos, termuxVersion, prefix string) bool {
	if goos == "android" || termuxVersion != "" {
		return true
	}
	return strings.Contains(prefix, "com.termux")
}

// OSLabel returns a user-facing operating system label.
func OSLabel() string {
	return osLabelFor(runtime.GOOS, os.Getenv("WSL_DISTRO_NAME"), os.Getenv("WSL_INTEROP"), readProcVersion(), IsTermux())
}

func osLabelFor(goos, wslDistro, wslInterop, procVersion string, termux bool) string {
	if termux {
		return "Android (Termux)"
	}
	switch goos {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "freebsd":
		return "FreeBSD"
	case "openbsd":
		return "OpenBSD"
	case "netbsd":
		return "NetBSD"
	case "linux":
		if wslDistro != "" || wslInterop != "" || strings.Contains(strings.ToLower(procVersion), "microsoft") {
			return "Linux (WSL)"
		}
		return "Linux"
	default:
		return goos
	}
}

func readProcVersion() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	b, err := os.ReadFile("/proc/version")
	if err != nil {
		return ""
	}
	return string(b)
}
