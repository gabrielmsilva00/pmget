package pm

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// AuthPreference controls how pmget elevates privileged commands when sudo is enabled.
type AuthPreference int

const (
	AuthAuto   AuthPreference = iota // Cached sudo -> SUDO_ASKPASS -> pkexec (GUI) -> sudo TTY
	AuthPkexec                       // Prefer native Polkit pkexec dialog when available
	AuthSudo                         // Prefer sudo (askpass or TTY ticket)
)

func (p AuthPreference) Label() string {
	switch p {
	case AuthPkexec:
		return "pkexec"
	case AuthSudo:
		return "sudo"
	default:
		return "auto"
	}
}

// ParseAuthPreference maps a persisted label back to an AuthPreference.
func ParseAuthPreference(s string) (AuthPreference, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto":
		return AuthAuto, true
	case "pkexec":
		return AuthPkexec, true
	case "sudo":
		return AuthSudo, true
	}
	return AuthAuto, false
}

// ElevationMethod is the concrete zero-password mechanism chosen for a job.
type ElevationMethod int

const (
	ElevNone        ElevationMethod = iota // No elevation required (or already root)
	ElevSudoCached                         // sudo -n succeeds immediately via OS ticket cache
	ElevSudoAskpass                        // SUDO_ASKPASS configured: sudo -A -v (no TUI exit)
	ElevPkexec                             // Native desktop Polkit dialog (no TUI exit)
	ElevSudoTTY                            // Native sudo -v on /dev/tty (brief TUI handoff)
)

func (e ElevationMethod) Describe() string {
	switch e {
	case ElevNone:
		return "none"
	case ElevSudoCached:
		return "sudo (cached ticket)"
	case ElevSudoAskpass:
		return "sudo -A (SUDO_ASKPASS)"
	case ElevPkexec:
		return "pkexec (native system dialog)"
	case ElevSudoTTY:
		return "sudo (TTY prompt)"
	default:
		return "unknown"
	}
}

// PrivEnv captures the host privilege environment for deterministic resolution & testing.
type PrivEnv struct {
	IsRoot     bool
	SudoCached bool
	HasSudo    bool
	HasPkexec  bool
	HasGUI     bool
	HasAskpass bool
}

// DetectPrivEnv probes the current system privilege capabilities (read-only).
func DetectPrivEnv(r Runner) PrivEnv {
	if runtime.GOOS == "windows" {
		return PrivEnv{}
	}
	if r == nil {
		r = ExecRunner{}
	}
	isRoot := r.IsRoot()
	_, sudoErr := r.LookPath("sudo")
	_, pkexecErr := r.LookPath("pkexec")
	hasGUI := os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
	hasAskpass := strings.TrimSpace(os.Getenv("SUDO_ASKPASS")) != ""

	cached := isRoot
	if !isRoot && sudoErr == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cached = SudoCached(ctx, r)
	}
	return PrivEnv{
		IsRoot:     isRoot,
		SudoCached: cached,
		HasSudo:    sudoErr == nil,
		HasPkexec:  pkexecErr == nil,
		HasGUI:     hasGUI,
		HasAskpass: hasAskpass,
	}
}

// ResolveElevation chooses the safest zero-password elevation path.
// pmget NEVER reads or holds a user's password in memory.
func ResolveElevation(pref AuthPreference, env PrivEnv) ElevationMethod {
	if env.IsRoot {
		return ElevNone
	}
	// Reuse an active OS sudo ticket whenever possible (unless pkexec is explicitly forced).
	if env.SudoCached && pref != AuthPkexec {
		return ElevSudoCached
	}
	if (pref == AuthAuto || pref == AuthSudo) && env.HasSudo && env.HasAskpass {
		return ElevSudoAskpass
	}
	if (pref == AuthAuto || pref == AuthPkexec) && env.HasGUI && env.HasPkexec {
		return ElevPkexec
	}
	if env.HasSudo {
		return ElevSudoTTY
	}
	if env.HasPkexec {
		return ElevPkexec
	}
	return ElevSudoTTY
}

// ShellQuote safely single-quotes s for POSIX sh without variable expansion.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// WithNonInteractiveSudo ensures sudo specs pass -n so background jobs never
// block trying to read a password from /dev/tty behind the TUI.
func WithNonInteractiveSudo(specs []CmdSpec) []CmdSpec {
	out := make([]CmdSpec, len(specs))
	for i, s := range specs {
		if s.Program == "sudo" && (len(s.Args) == 0 || s.Args[0] != "-n") {
			args := make([]string, 0, len(s.Args)+1)
			args = append(args, "-n")
			args = append(args, s.Args...)
			s.Args = args
		}
		out[i] = s
	}
	return out
}

// RewriteForPkexec replaces leading sudo wrappers with pkexec.
// Multiple elevated specs are batched into a single `pkexec sh -c '...'` invocation
// so the user only authenticates once in the native Polkit dialog.
func RewriteForPkexec(specs []CmdSpec) []CmdSpec {
	if len(specs) == 0 {
		return nil
	}
	stripped := make([]CmdSpec, 0, len(specs))
	for _, s := range specs {
		stripped = append(stripped, stripLeadingSudoSpec(s))
	}
	if len(stripped) == 1 {
		s := stripped[0]
		args := make([]string, 0, 1+len(s.Args))
		args = append(args, s.Program)
		args = append(args, s.Args...)
		return []CmdSpec{{Program: "pkexec", Args: args, AcceptCodes: s.AcceptCodes}}
	}
	// Combine sequential commands into one Polkit prompt using strict POSIX quoting.
	var parts []string
	for _, s := range stripped {
		tokens := make([]string, 0, 1+len(s.Args))
		tokens = append(tokens, ShellQuote(s.Program))
		for _, a := range s.Args {
			tokens = append(tokens, ShellQuote(a))
		}
		parts = append(parts, strings.Join(tokens, " "))
	}
	return []CmdSpec{{
		Program: "pkexec",
		Args:    []string{"sh", "-c", strings.Join(parts, " && ")},
	}}
}

func stripLeadingSudoSpec(s CmdSpec) CmdSpec {
	if s.Program != "sudo" || len(s.Args) == 0 {
		return s
	}
	idx := 0
	for idx < len(s.Args) && (s.Args[idx] == "-n" || s.Args[idx] == "--") {
		idx++
	}
	if idx >= len(s.Args) {
		return s
	}
	return CmdSpec{
		Program:     s.Args[idx],
		Args:        append([]string(nil), s.Args[idx+1:]...),
		AcceptCodes: s.AcceptCodes,
	}
}

// RunSudoAskpassValidate validates sudo credentials via the user's SUDO_ASKPASS
// helper (`sudo -A -v`) without ever reading a password inside pmget.
func RunSudoAskpassValidate(ctx context.Context) error {
	sudoPath, err := exec.LookPath("sudo")
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, sudoPath, "-A", "-v")
	return cmd.Run()
}
