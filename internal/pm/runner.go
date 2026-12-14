package pm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
)

// ExecRunner is the production Runner backed by os/exec.
type ExecRunner struct{}

// Run executes name with args and returns captured stdout, stderr, and exit code.
// Non-zero exits populate ExitCode and return err = *exec.ExitError (non-nil).
func (ExecRunner) Run(ctx context.Context, name string, args ...string) (RunResult, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := RunResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
	}
	return res, err
}

func (ExecRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (ExecRunner) IsRoot() bool {
	if runtime.GOOS == "windows" {
		return false
	}
	return os.Geteuid() == 0
}

// WrapSudo prepends sudo to a CmdSpec when requested and not already root.
func WrapSudo(spec CmdSpec, useSudo bool, isRoot bool) CmdSpec {
	if !useSudo || isRoot {
		return spec
	}
	args := make([]string, 0, 1+len(spec.Args))
	args = append(args, spec.Program)
	args = append(args, spec.Args...)
	return CmdSpec{
		Program:     "sudo",
		Args:        args,
		AcceptCodes: spec.AcceptCodes,
	}
}

// SudoAvailable reports whether sudo exists on PATH.
func SudoAvailable(r Runner) bool {
	_, err := r.LookPath("sudo")
	return err == nil
}

// SudoCached reports whether non-interactive sudo credentials are currently valid.
func SudoCached(ctx context.Context, r Runner) bool {
	if r.IsRoot() {
		return true
	}
	res, err := r.Run(ctx, "sudo", "-n", "true")
	return err == nil && res.ExitCode == 0
}

// IsAcceptedExit reports whether exitCode counts as success for spec.
func IsAcceptedExit(spec CmdSpec, exitCode int) bool {
	if exitCode == 0 {
		return true
	}
	return slices.Contains(spec.AcceptCodes, exitCode)
}

// ExecuteSpecs runs each CmdSpec sequentially attached to stdin/stdout/stderr,
// continuing across per-package specs and returning a non-nil error if any failed.
func ExecuteSpecs(ctx context.Context, specs []CmdSpec) error {
	var firstErr error
	for _, spec := range specs {
		cmd := exec.CommandContext(ctx, spec.Program, spec.Args...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			code := -1
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			}
			if !IsAcceptedExit(spec, code) && firstErr == nil {
				firstErr = fmt.Errorf("%s failed (exit %d)", spec.Program, code)
			}
		}
	}
	return firstErr
}
