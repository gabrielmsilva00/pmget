package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/gabrielmsilva00/pmget/internal/pm"
)

type modalAction int

const (
	modalActNone modalAction = iota
	modalActClose
	modalActConfirmJobs
	modalActConfirmFG
	modalActQuitDiscard
	modalActToggleAuth
	modalActLogCopy
	modalActSelectPM
)

type modalButton struct {
	label   string
	action  modalAction
	primary bool
	danger  bool
	startX  int // screen X (inclusive)
	endX    int // screen X (exclusive)
}

type modalSpec struct {
	title   string
	lines   []string
	buttons []modalButton

	// Interactive selectable list rows inside lines (used by modalPMSwitch).
	selectableStart int // index in lines, -1 if none
	selectableCount int
	selectedIdx     int

	// Computed screen geometry (exact match with renderModalOverlay).
	boxX     int
	boxY     int
	boxW     int
	boxH     int
	innerW   int
	contentY int // screen Y of lines[0]
	buttonsY int // screen Y of footer buttons row
}

var (
	styleModalBorder    = lipgloss.NewStyle().Foreground(lipgloss.Color("#BD93F9"))
	styleModalBtn       = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2")).Background(lipgloss.Color("#44475A"))
	styleModalBtnHover  = lipgloss.NewStyle().Foreground(lipgloss.Color("#282A36")).Background(lipgloss.Color("#8BE9FD")).Bold(true)
	styleModalBtnPrim   = lipgloss.NewStyle().Foreground(lipgloss.Color("#282A36")).Background(lipgloss.Color("#50FA7B")).Bold(true)
	styleModalBtnDanger = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2")).Background(lipgloss.Color("#FF5555")).Bold(true)
)

func (m Model) computeModalSpec() modalSpec {
	s := modalSpec{selectableStart: -1}

	boxW := minInt(maxInt(44, m.width-4), 84)
	if m.modal == modalLog {
		boxW = maxInt(44, m.width-4)
	}
	// Border (2) + horizontal padding (2 left + 2 right) = 6 cols overhead.
	innerW := maxInt(30, boxW-6)
	s.boxW = boxW
	s.innerW = innerW

	switch m.modal {
	case modalConfirm:
		s.title = "Confirm Pending Changes (" + m.backend.Name() + ")"
		if len(m.confirmInst) > 0 {
			s.lines = append(s.lines, styleBadgeInstall.Render(fmt.Sprintf("[+] Install (%d): ", len(m.confirmInst)))+strings.Join(m.confirmInst, ", "))
		}
		if len(m.confirmRem) > 0 {
			s.lines = append(s.lines, styleBadgeRemove.Render(fmt.Sprintf("[-] Remove (%d):  ", len(m.confirmRem)))+strings.Join(m.confirmRem, ", "))
		}
		if len(m.confirmUpgr) > 0 {
			s.lines = append(s.lines, styleBadgeUpgrade.Render(fmt.Sprintf("[↑] Upgrade (%d): ", len(m.confirmUpgr)))+strings.Join(m.confirmUpgr, ", "))
		}
		if m.backend.SupportsSudo() {
			st := stylePillSudoOff.Render("OFF")
			if m.sudoOn {
				env := m.privEnvFn()
				method := pm.ResolveElevation(m.authPref, env)
				st = stylePillSudoOn.Render("ON") + styleFooterMeta.Render("  ("+method.Describe()+")")
			}
			s.lines = append(s.lines, "    Privilege: "+st)
		}
		s.lines = append(s.lines, "", stylePreviewKey.Render("Commands:"))
		for _, spec := range m.confirmSpecs {
			s.lines = append(s.lines, "  $ "+truncatePlain(spec.CommandLine(), maxInt(16, innerW-4)))
		}
		s.buttons = []modalButton{
			{label: " ⏎ Run in Jobs Panel ", action: modalActConfirmJobs, primary: true},
			{label: " F Foreground TTY ", action: modalActConfirmFG},
		}
		if m.backend.SupportsSudo() && m.sudoOn {
			s.buttons = append(s.buttons, modalButton{
				label:  fmt.Sprintf(" A Auth: %s ", m.authPref.Label()),
				action: modalActToggleAuth,
			})
		}
		s.buttons = append(s.buttons, modalButton{label: " Esc Back ", action: modalActClose})

	case modalQuit:
		inst, rem, upgr := m.pendingCounts()
		s.title = "Exit Without Applying Changes?"
		s.lines = []string{
			"You have staged changes:",
			fmt.Sprintf("  %s %d Install", styleBadgeInstall.Render("[+]"), inst),
			fmt.Sprintf("  %s %d Remove", styleBadgeRemove.Render("[-]"), rem),
			fmt.Sprintf("  %s %d Upgrade", styleBadgeUpgrade.Render("[↑]"), upgr),
		}
		s.buttons = []modalButton{
			{label: " ⏎ Discard & Quit ", action: modalActQuitDiscard, danger: true},
			{label: " Esc Return ", action: modalActClose, primary: true},
		}

	case modalPMSwitch:
		s.title = "Switch Package Manager"
		s.selectableStart = 0
		s.selectableCount = len(m.allBackends)
		s.selectedIdx = m.pmSwitchIdx
		for i, b := range m.allBackends {
			marker := "  "
			if i == m.pmSwitchIdx {
				marker = styleGutterSelected.Render("▸ ")
			}
			active := ""
			if b.Name() == m.backend.Name() {
				active = styleToastSuccess.Render(" (active)")
			}
			priv := "sudo"
			if !b.SupportsSudo() {
				priv = b.SudoHint()
			}
			s.lines = append(s.lines, fmt.Sprintf("%s%-10s %s%s", marker, b.Name(), styleFooterMeta.Render(priv), active))
		}
		s.buttons = []modalButton{
			{label: " ⏎ Switch ", action: modalActSelectPM, primary: true},
			{label: " Esc Cancel ", action: modalActClose},
		}

	case modalLog:
		s.title = "Job Output Log"
		for _, j := range m.jobs {
			if j.id == m.logJobID {
				s.title = fmt.Sprintf("Job Log: %s (%s)", j.label, j.pmName)
				break
			}
		}
		vh := m.logViewportHeight()
		end := minInt(len(m.logLines), m.logScroll+vh)
		for i := m.logScroll; i < end; i++ {
			s.lines = append(s.lines, truncatePlain(ansi.Strip(m.logLines[i]), innerW))
		}
		if len(s.lines) == 0 {
			s.lines = append(s.lines, styleMuted.Render("(no output)"))
		}
		s.buttons = []modalButton{
			{label: " y Copy Log ", action: modalActLogCopy},
			{label: " Esc Close ", action: modalActClose, primary: true},
		}

	case modalHelp:
		s.title = "pmget v" + m.version + " — Controls (Search-First Mode)"
		s.lines = []string{
			stylePreviewKey.Render("Search & Navigation (always ready to type):"),
			"  Type           Filter packages live · Backspace / Ctrl+W / Ctrl+K edit",
			"  ↑/↓, PgUp/Dn   Move selection · Home/End or Ctrl+T/Ctrl+B top/bottom",
			"  Alt+1/2/3/4    Filter tabs: All / Installed / Upgrades / Pending",
			"  Ctrl+S         Remote store search (snap, paru, yay)",
			"  Esc            Clear search query (press again on empty query to quit)",
			"",
			stylePreviewKey.Render("Package Actions:"),
			"  Space / ← / →  Stage / cycle package (Install / Upgrade / Remove)",
			"  Enter          Review & apply pending changes",
			"  Ctrl+U / Alt+U Select all available upgrades (or click [↑ All Upgrades])",
			"  Alt+M / [↻]    Update package manager metadata cache",
			"  Ctrl+R / Alt+R Refresh package lists (bypass cache)",
			"  Alt+A          Run autoremove / cleanup (when supported)",
			"  Ctrl+X         Clear all staged selections",
			"  Tab / [Sudo]   Toggle privilege elevation (Linux system managers)",
			"  Ctrl+P / [▾]   Switch package manager backend",
			"",
			stylePreviewKey.Render("Inspection & Mouse / Touch:"),
			"  Ctrl+V / [Info] Toggle package info preview (Alt+[/] or Wheel scroll)",
			"  Ctrl+Y / Alt+Y  Copy package name / copy CLI command · Ctrl+E export list",
			"  Click badge     Toggle package action · Double-click toggles row",
			"  Right-Click     Copy package name (or stop/dismiss job in Jobs Panel)",
			"  Click job / ^L  Open full scrollable log viewer · F1 / [?] Help",
		}
		s.buttons = []modalButton{
			{label: " Esc Close ", action: modalActClose, primary: true},
		}
	}

	// Box vertical layout:
	//   +0: top border ╭───╮
	//   +1: top padding
	//   +2: title line
	//   +3: blank spacer
	//   +4 .. +4+len(lines)-1: body lines
	//   +4+len(lines): blank spacer
	//   +5+len(lines): buttons row
	//   +6+len(lines): bottom padding
	//   +7+len(lines): bottom border ╰───╯
	s.boxH = 8 + len(s.lines)
	s.boxX = maxInt(0, (m.width-s.boxW)/2)
	s.boxY = maxInt(0, (m.height-s.boxH)/2)
	s.contentY = s.boxY + 4
	s.buttonsY = s.boxY + 5 + len(s.lines)

	// Compute screen X ranges for buttons (starting at boxX + 3: border 1 + pad 2).
	curX := s.boxX + 3
	for i := range s.buttons {
		w := ansi.StringWidth(s.buttons[i].label)
		s.buttons[i].startX = curX
		s.buttons[i].endX = curX + w
		curX += w + 2 // 2-space gap between buttons
	}

	return s
}

func (m Model) renderModalOverlay() string {
	s := m.computeModalSpec()
	innerBoxW := s.boxW - 2 // inside vertical borders

	borderL := styleModalBorder.Render("│")
	borderR := styleModalBorder.Render("│")
	padLR := headerBgSeq + "  " + "\x1b[0m"

	wrapBoxRow := func(innerContent, bgSeq string) string {
		if bgSeq == headerBgSeq {
			return borderL + renderHighlightedLine("  "+innerContent, innerBoxW, headerBgSeq) + borderR
		}
		// Highlighted inner row (selected or hovered selectable row) with 2-space outer margin in headerBgSeq.
		return borderL + padLR + renderHighlightedLine(innerContent, s.innerW, bgSeq) + padLR + borderR
	}

	var boxRows []string
	boxRows = append(boxRows, styleModalBorder.Render("╭"+strings.Repeat("─", innerBoxW)+"╮"))
	boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))
	boxRows = append(boxRows, wrapBoxRow(styleModalTitle.Render(s.title), headerBgSeq))
	boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))

	for i, line := range s.lines {
		bg := headerBgSeq
		if s.selectableStart >= 0 && i >= s.selectableStart && i < s.selectableStart+s.selectableCount {
			itemIdx := i - s.selectableStart
			if itemIdx == s.selectedIdx {
				bg = selectedBgSeq
			} else if itemIdx == m.hoverModalRow {
				bg = hoverBgSeq
			}
		}
		boxRows = append(boxRows, wrapBoxRow(line, bg))
	}

	boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))

	// Render clickable button bar (with optional scroll metadata on the right for modalLog).
	var btnBuf strings.Builder
	for i, btn := range s.buttons {
		if i > 0 {
			btnBuf.WriteString("  ")
		}
		var st lipgloss.Style
		switch {
		case i == m.hoverModalBtn:
			st = styleModalBtnHover
		case btn.danger:
			st = styleModalBtnDanger
		case btn.primary:
			st = styleModalBtnPrim
		default:
			st = styleModalBtn
		}
		btnBuf.WriteString(st.Render(btn.label))
	}
	if m.modal == modalLog && len(m.logLines) > 0 {
		vh := m.logViewportHeight()
		end := minInt(len(m.logLines), m.logScroll+vh)
		pos := fmt.Sprintf("  L%d-%d/%d", m.logScroll+1, end, len(m.logLines))
		btnBuf.WriteString(styleFooterMeta.Render(pos))
	}
	boxRows = append(boxRows, wrapBoxRow(btnBuf.String(), headerBgSeq))
	boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))
	boxRows = append(boxRows, styleModalBorder.Render("╰"+strings.Repeat("─", innerBoxW)+"╯"))

	// Place the modal box at exact (boxX, boxY) over a clean full-screen canvas.
	leftMargin := strings.Repeat(" ", s.boxX)
	rightMargin := strings.Repeat(" ", maxInt(0, m.width-s.boxX-s.boxW))
	blankLine := strings.Repeat(" ", m.width)

	var out []string
	for y := 0; y < m.height; y++ {
		if y >= s.boxY && y < s.boxY+len(boxRows) {
			out = append(out, leftMargin+boxRows[y-s.boxY]+rightMargin)
		} else {
			out = append(out, blankLine)
		}
	}
	return strings.Join(out, "\n")
}

func (m *Model) cycleAuthPref() {
	switch m.authPref {
	case pm.AuthAuto:
		m.authPref = pm.AuthPkexec
	case pm.AuthPkexec:
		m.authPref = pm.AuthSudo
	default:
		m.authPref = pm.AuthAuto
	}
	m.persistPrefs()
}

func (m *Model) closeModal() {
	m.hoverModalRow = -1
	m.hoverModalBtn = -1
	m.modal = modalNone
}

func (m *Model) handleModalMouse(msg tea.MouseMsg) tea.Cmd {
	s := m.computeModalSpec()
	m.hoverModalRow = -1
	m.hoverModalBtn = -1

	// Mouse wheel scrolling inside modals.
	if msg.Button == tea.MouseButtonWheelUp {
		switch m.modal {
		case modalLog:
			m.scrollLog(-3)
		case modalPMSwitch:
			if m.pmSwitchIdx > 0 {
				m.pmSwitchIdx--
			}
		}
		return nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		switch m.modal {
		case modalLog:
			m.scrollLog(3)
		case modalPMSwitch:
			if m.pmSwitchIdx < len(m.allBackends)-1 {
				m.pmSwitchIdx++
			}
		}
		return nil
	}

	insideBox := msg.X >= s.boxX && msg.X < s.boxX+s.boxW && msg.Y >= s.boxY && msg.Y < s.boxY+s.boxH

	// Clicking outside the modal or right-clicking closes it.
	if msg.Action == tea.MouseActionPress && (msg.Button == tea.MouseButtonRight || (msg.Button == tea.MouseButtonLeft && !insideBox)) {
		m.closeModal()
		return nil
	}

	if !insideBox {
		return nil
	}

	// Hit-test selectable rows (e.g., PM switcher list).
	if s.selectableStart >= 0 && msg.X >= s.boxX+2 && msg.X < s.boxX+s.boxW-2 {
		relY := msg.Y - s.contentY
		if relY >= s.selectableStart && relY < s.selectableStart+s.selectableCount {
			itemIdx := relY - s.selectableStart
			m.hoverModalRow = itemIdx
			if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
				if m.modal == modalPMSwitch {
					m.pmSwitchIdx = itemIdx
					return m.commitPMSwitch()
				}
			}
			return nil
		}
	}

	// Hit-test footer buttons.
	if msg.Y == s.buttonsY {
		for i, btn := range s.buttons {
			if msg.X >= btn.startX && msg.X < btn.endX {
				m.hoverModalBtn = i
				if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
					return m.executeModalAction(btn.action)
				}
				break
			}
		}
	}

	return nil
}

func (m *Model) executeModalAction(act modalAction) tea.Cmd {
	switch act {
	case modalActClose:
		m.closeModal()
	case modalActConfirmJobs:
		return m.executePending(false)
	case modalActConfirmFG:
		return m.executePending(true)
	case modalActQuitDiscard:
		return tea.Quit
	case modalActSelectPM:
		return m.commitPMSwitch()
	case modalActToggleAuth:
		m.cycleAuthPref()
	case modalActLogCopy:
		if err := m.copyFn(strings.Join(m.logLines, "\n")); err != nil {
			return m.showToast("Copy failed: "+err.Error(), true)
		}
		return m.showToast("Copied full job log", false)
	}
	return nil
}
