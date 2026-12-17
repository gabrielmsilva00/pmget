package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/gabrielmsilva00/pmget/internal/pm"
)

const (
	maxVisibleJobs   = 3
	jobRefreshPeriod = 250 * time.Millisecond
	jobTailBytes     = 4096
)

// job represents a package manager task running (or finished) in the background panel.
type job struct {
	id               int
	label            string
	pmName           string
	specs            []pm.CmdSpec
	logPath          string
	started          time.Time
	ended            time.Time
	done             bool
	exitCode         int // -1 when killed
	last             string
	mutatesInventory bool
	invalidatesAll   bool

	mu        sync.Mutex
	activeCmd *exec.Cmd
	killed    bool
}

type jobDoneMsg struct {
	id       int
	exitCode int
}

type jobTickMsg struct{}

type sudoAuthDoneMsg struct {
	err              error
	fromTTY          bool
	label            string
	pmName           string
	specs            []pm.CmdSpec
	mutatesInventory bool
	invalidatesAll   bool
}

type foregroundExecDoneMsg struct {
	label            string
	pmName           string
	err              error
	mutatesInventory bool
	invalidatesAll   bool
}

func startJob(id int, label, pmName string, specs []pm.CmdSpec, mutates, invalidatesAll bool, now time.Time) (*job, tea.Cmd, error) {
	logFile, err := os.CreateTemp("", "pmget-job-*.log")
	if err != nil {
		return nil, nil, err
	}
	logPath := logFile.Name()
	_ = logFile.Close()

	j := &job{
		id:               id,
		label:            label,
		pmName:           pmName,
		specs:            specs,
		logPath:          logPath,
		started:          now,
		mutatesInventory: mutates,
		invalidatesAll:   invalidatesAll,
	}

	cmd := func() tea.Msg {
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return jobDoneMsg{id: j.id, exitCode: 1}
		}
		defer f.Close()

		overallCode := 0
		for _, spec := range specs {
			j.mu.Lock()
			wasKilled := j.killed
			j.mu.Unlock()
			if wasKilled {
				return jobDoneMsg{id: j.id, exitCode: -1}
			}

			fmt.Fprintf(f, "$ %s\n", spec.CommandLine())
			c := exec.Command(spec.Program, spec.Args...)
			c.Stdout = f
			c.Stderr = f
			setDetachedProcessGroup(c)

			j.mu.Lock()
			j.activeCmd = c
			j.mu.Unlock()

			if err := c.Start(); err != nil {
				fmt.Fprintf(f, "error: %v\n", err)
				if overallCode == 0 {
					overallCode = 1
				}
				continue
			}

			err := c.Wait()
			j.mu.Lock()
			j.activeCmd = nil
			wasKilled = j.killed
			j.mu.Unlock()

			if wasKilled {
				return jobDoneMsg{id: j.id, exitCode: -1}
			}
			if err != nil {
				code := -1
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					code = exitErr.ExitCode()
				}
				if !pm.IsAcceptedExit(spec, code) && overallCode == 0 {
					overallCode = code
				}
			}
			fmt.Fprintln(f)
		}
		return jobDoneMsg{id: j.id, exitCode: overallCode}
	}

	return j, cmd, nil
}

func (j *job) kill() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.done {
		return
	}
	j.killed = true
	killProcessGroup(j.activeCmd)
}

func (j *job) refreshLast() {
	f, err := os.Open(j.logPath)
	if err != nil {
		return
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > jobTailBytes {
		_, _ = f.Seek(-jobTailBytes, io.SeekEnd)
	}
	buf, _ := io.ReadAll(f)
	lines := strings.Split(strings.ReplaceAll(string(buf), "\r", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(ansi.Strip(lines[i])); l != "" {
			j.last = l
			return
		}
	}
}

func (j *job) readFullLog() string {
	b, err := os.ReadFile(j.logPath)
	if err != nil {
		return fmt.Sprintf("(unable to read log: %v)", err)
	}
	if len(b) == 0 {
		return "(no output yet)"
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func jobTickCmd() tea.Cmd {
	return tea.Tick(jobRefreshPeriod, func(time.Time) tea.Msg { return jobTickMsg{} })
}

func specsNeedSudo(specs []pm.CmdSpec) bool {
	for _, s := range specs {
		if s.Program == "sudo" {
			return true
		}
	}
	return false
}

// launchJob starts specs in the integrated Jobs Panel using zero-password
// privilege elevation: pmget NEVER reads or holds the user's password.
//
// Resolution order:
//  1. Cached sudo ticket -> `sudo -n` directly in Jobs Panel (no prompt)
//  2. SUDO_ASKPASS set   -> `sudo -A -v` via user's askpass helper (no TUI exit)
//  3. Desktop + pkexec   -> native OS Polkit dialog (no TUI exit; batched into 1 prompt)
//  4. Fallback           -> native `sudo -v` on /dev/tty (brief TUI handoff)
func (m *Model) launchJob(label, pmName string, specs []pm.CmdSpec, mutates, invalidatesAll bool) tea.Cmd {
	if len(specs) == 0 {
		return m.showToast(label+": nothing to run", false)
	}
	if !specsNeedSudo(specs) {
		return m.startJobNow(label, pmName, specs, mutates, invalidatesAll)
	}

	env := m.privEnvFn()
	method := pm.ResolveElevation(m.authPref, env)

	switch method {
	case pm.ElevNone:
		return m.startJobNow(label, pmName, specs, mutates, invalidatesAll)
	case pm.ElevSudoCached:
		return m.startJobNow(label, pmName, pm.WithNonInteractiveSudo(specs), mutates, invalidatesAll)
	case pm.ElevPkexec:
		pkSpecs := pm.RewriteForPkexec(specs)
		return m.startJobNow(label, pmName, pkSpecs, mutates, invalidatesAll)
	case pm.ElevSudoAskpass:
		askFn := m.sudoAskpassFn
		return tea.Batch(
			m.showToast("Authenticating via SUDO_ASKPASS...", false),
			func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				return sudoAuthDoneMsg{
					err:              askFn(ctx),
					fromTTY:          false,
					label:            label,
					pmName:           pmName,
					specs:            specs,
					mutatesInventory: mutates,
					invalidatesAll:   invalidatesAll,
				}
			},
		)
	default: // ElevSudoTTY
		sudoPath, err := exec.LookPath("sudo")
		if err != nil {
			return m.showToast("sudo not found in PATH", true)
		}
		execCmd := tea.ExecProcess(exec.Command(sudoPath, "-v"), func(err error) tea.Msg {
			return sudoAuthDoneMsg{
				err:              err,
				fromTTY:          true,
				label:            label,
				pmName:           pmName,
				specs:            specs,
				mutatesInventory: mutates,
				invalidatesAll:   invalidatesAll,
			}
		})
		return tea.Sequence(tea.DisableMouse, execCmd)
	}
}

func (m *Model) startJobNow(label, pmName string, specs []pm.CmdSpec, mutates, invalidatesAll bool) tea.Cmd {
	m.jobSeq++
	j, waitCmd, err := startJob(m.jobSeq, label, pmName, specs, mutates, invalidatesAll, m.nowFn())
	if err != nil {
		return m.showToast("Failed to start job: "+err.Error(), true)
	}
	m.jobs = append([]*job{j}, m.jobs...)
	m.jobOffset = 0
	cmds := []tea.Cmd{waitCmd}
	if !m.jobTicking {
		m.jobTicking = true
		cmds = append(cmds, jobTickCmd())
	}
	return tea.Batch(cmds...)
}

// launchForeground runs specs directly in the user's terminal via tea.ExecProcess.
func (m *Model) launchForeground(label, pmName string, specs []pm.CmdSpec, mutates, invalidatesAll bool) tea.Cmd {
	if len(specs) == 0 {
		return nil
	}
	// Run specs sequentially inside a tiny wrapper shell or directly if single spec.
	var cmd *exec.Cmd
	if len(specs) == 1 {
		cmd = exec.Command(specs[0].Program, specs[0].Args...)
	} else {
		var parts []string
		for _, s := range specs {
			parts = append(parts, s.CommandLine())
		}
		cmd = exec.Command("sh", "-c", strings.Join(parts, " && "))
	}
	execCmd := tea.ExecProcess(cmd, func(err error) tea.Msg {
		return foregroundExecDoneMsg{
			label:            label,
			pmName:           pmName,
			err:              err,
			mutatesInventory: mutates,
			invalidatesAll:   invalidatesAll,
		}
	})
	return tea.Sequence(tea.DisableMouse, execCmd)
}

func (m *Model) handleJobTick() tea.Cmd {
	running := false
	for _, j := range m.jobs {
		if !j.done {
			j.refreshLast()
			running = true
		}
	}
	if m.loading || m.remoteSearching {
		running = true
	}
	m.spinnerIdx = (m.spinnerIdx + 1) % len(spinnerFrames)
	m.jobTicking = running
	if running {
		return jobTickCmd()
	}
	return nil
}

func (m *Model) handleJobDone(msg jobDoneMsg) tea.Cmd {
	for _, j := range m.jobs {
		if j.id != msg.id {
			continue
		}
		j.done = true
		j.exitCode = msg.exitCode
		j.ended = m.nowFn()
		j.refreshLast()

		if m.modal == modalLog && m.logJobID == j.id {
			m.refreshLogLines(j)
		}

		var cmds []tea.Cmd
		if msg.exitCode == 0 {
			cmds = append(cmds, m.showToast("Completed: "+j.label, false))
		} else if msg.exitCode < 0 {
			cmds = append(cmds, m.showToast("Stopped: "+j.label, true))
		} else {
			cmds = append(cmds, m.showToast(fmt.Sprintf("Failed (exit %d): %s — click job for log", msg.exitCode, j.label), true))
		}

		if j.invalidatesAll && m.store != nil {
			m.store.Invalidate(j.pmName)
		} else if j.mutatesInventory && m.store != nil {
			m.store.InvalidateUpgrades(j.pmName)
		}

		if j.mutatesInventory && j.pmName == m.backend.Name() {
			cmds = append(cmds, m.triggerLoad(j.invalidatesAll))
		}
		return tea.Batch(cmds...)
	}
	return nil
}

func (m *Model) killOrDismissJob(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.jobs) {
		return nil
	}
	j := m.jobs[idx]
	if !j.done {
		j.kill()
		return m.showToast("Stopping: "+j.label, false)
	}
	_ = os.Remove(j.logPath)
	m.jobs = append(m.jobs[:idx], m.jobs[idx+1:]...)
	m.scrollJobs(0)
	return nil
}

// StopJobs cleans up running jobs and temporary logs on exit.
func (m Model) StopJobs() {
	for _, j := range m.jobs {
		j.kill()
		_ = os.Remove(j.logPath)
	}
}

func (m Model) maxJobsVisible() int {
	avail := m.height - m.headerRows() - m.footerRows() - 1
	if avail <= 0 {
		return 0
	}
	capJobs := maxVisibleJobs
	if m.height < 16 {
		capJobs = 1
	} else if m.height < 20 {
		capJobs = 2
	}
	if capJobs > avail {
		capJobs = avail
	}
	if len(m.jobs) > capJobs && capJobs == avail && avail > 1 {
		capJobs = avail - 1
	}
	return capJobs
}

func (m *Model) scrollJobs(delta int) {
	capJobs := m.maxJobsVisible()
	if capJobs <= 0 {
		m.jobOffset = 0
		return
	}
	maxOff := maxInt(0, len(m.jobs)-capJobs)
	m.jobOffset = minInt(maxOff, maxInt(0, m.jobOffset+delta))
}

func (m Model) visibleJobCount() int {
	capJobs := m.maxJobsVisible()
	if capJobs <= 0 || len(m.jobs) == 0 {
		return 0
	}
	off := minInt(m.jobOffset, maxInt(0, len(m.jobs)-1))
	return minInt(capJobs, maxInt(0, len(m.jobs)-off))
}

func (m Model) jobPanelLines() int {
	vis := m.visibleJobCount()
	if vis == 0 {
		return 0
	}
	n := vis
	avail := m.height - m.headerRows() - m.footerRows() - 1
	if len(m.jobs) > vis && n < avail {
		n++
	}
	return n
}

func (m Model) jobActionStartX() int {
	return maxInt(0, m.width-4) // trailing " [×]" / " [■]" pill (3 cols + 1 right margin)
}

func (m Model) renderJobPanel() []string {
	var lines []string
	vis := m.visibleJobCount()
	if vis == 0 {
		return nil
	}
	off := minInt(m.jobOffset, maxInt(0, len(m.jobs)-vis))
	for i := 0; i < vis; i++ {
		line := m.renderJobLine(m.jobs[off+i])
		if m.hoverJobLine == i {
			lines = append(lines, renderHighlightedLine(line, m.width, hoverBgSeq))
		} else {
			lines = append(lines, renderHighlightedLine(line, m.width, subBarBgSeq))
		}
	}
	if m.jobPanelLines() > vis {
		more := fmt.Sprintf("··· Jobs %d–%d/%d · Tap/wheel", off+1, off+vis, len(m.jobs))
		lines = append(lines, renderHighlightedLine(styleMuted.Render(more), m.width, subBarBgSeq))
	}
	return lines
}

func (m Model) renderJobLine(j *job) string {
	var status, meta string
	actionBtn := styleFooterMeta.Render("[×]")
	switch {
	case !j.done:
		status = styleJobRunning.Render(spinnerFrames[m.spinnerIdx])
		meta = m.nowFn().Sub(j.started).Round(time.Second).String()
		actionBtn = styleToastError.Render("[■]")
	case j.exitCode == 0:
		status = styleToastSuccess.Render("✓")
		meta = j.ended.Sub(j.started).Round(time.Second).String()
	case j.exitCode < 0:
		status = styleToastError.Render("✗")
		meta = "stopped"
	default:
		status = styleToastError.Render("✗")
		meta = fmt.Sprintf("exit %d", j.exitCode)
	}
	left := " " + status + " " + styleFooterPath.Render(j.label) + styleFooterMeta.Render("  "+j.pmName+" · "+meta)
	if j.last != "" && m.width >= 50 {
		left += styleFooterMeta.Render("  │ ") + styleDesc.Render(j.last)
	}
	if m.width < 22 {
		return left
	}
	right := " " + actionBtn + " "
	rightW := ansi.StringWidth(right)
	avail := maxInt(1, m.width-rightW)
	return padLine(left, avail) + right
}
