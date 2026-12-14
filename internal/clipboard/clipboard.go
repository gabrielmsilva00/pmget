package clipboard

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Copy writes text to the system clipboard using native backends (pbcopy, clip.exe,
// wl-copy, xclip, xsel) with a bounded timeout, falling back to OSC 52 on /dev/tty.
func Copy(text string) error {
	if text == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case "darwin":
		if pbcopy, err := exec.LookPath("pbcopy"); err == nil {
			return pipeCmd(ctx, pbcopy, nil, text)
		}
	case "windows":
		if clip, err := exec.LookPath("clip"); err == nil {
			return pipeCmd(ctx, clip, nil, text)
		}
	default:
		if termuxClip, err := exec.LookPath("termux-clipboard-set"); err == nil {
			return pipeCmd(ctx, termuxClip, nil, text)
		}
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			if wlCopy, err := exec.LookPath("wl-copy"); err == nil {
				cmd := exec.CommandContext(ctx, wlCopy, "--", text)
				if err := cmd.Run(); err != nil {
					return fmt.Errorf("wl-copy failed: %w", err)
				}
				return nil
			}
		}
		if os.Getenv("DISPLAY") != "" {
			if xclip, err := exec.LookPath("xclip"); err == nil {
				return pipeCmd(ctx, xclip, []string{"-selection", "clipboard", "-in"}, text)
			}
			if xsel, err := exec.LookPath("xsel"); err == nil {
				return pipeCmd(ctx, xsel, []string{"--clipboard", "--input"}, text)
			}
		}
	}

	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("no clipboard backend available: %w", err)
	}
	defer tty.Close()
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	if _, err := fmt.Fprintf(tty, "\x1b]52;c;%s\x07", encoded); err != nil {
		return fmt.Errorf("OSC 52 clipboard write failed: %w", err)
	}
	return nil
}

func pipeCmd(ctx context.Context, prog string, args []string, text string) error {
	cmd := exec.CommandContext(ctx, prog, args...)
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w", prog, err)
	}
	return nil
}
