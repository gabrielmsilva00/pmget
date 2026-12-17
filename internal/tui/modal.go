package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/gabrielmsilva00/pmget/internal/pm"
	"github.com/gabrielmsilva00/pmget/internal/search"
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
	modalActScrollUp
	modalActScrollDown
	modalActResetDefaults
)

const pmgetSettingsCount = 5

func boolPill(on bool) string {
	if on {
		return styleToastSuccess.Render("● ON ")
	}
	return styleFooterMeta.Render("○ OFF")
}

type modalButton struct {
	label      string
	shortLabel string
	action     modalAction
	primary    bool
	danger     bool
	row        int // 0-based button row inside modal footer
	startX     int // screen X (inclusive)
	endX       int // screen X (exclusive)
}

type modalSpec struct {
	title      string
	lines      []string
	buttons    []modalButton
	buttonRows int

	// Interactive selectable list rows inside lines (used by modalPMSwitch).
	selectableStart int // index in full unclipped lines, -1 if none
	selectableCount int
	selectedIdx     int

	// Vertical scroll window for overflowing modal content.
	totalLines   int
	scrollOffset int

	// Title-bar touch controls ([▲] [▼] when scrollable, [×] close).
	titleY    int
	titleHits []modalButton

	// Computed screen geometry (exact match with renderModalOverlay).
	padH          int
	compactChrome bool
	boxX          int
	boxY          int
	boxW          int
	boxH          int
	innerW        int
	contentY      int // screen Y of visible lines[0]
	buttonsY      int // screen Y of button row 0
}

var (
	styleModalBorder    = lipgloss.NewStyle().Foreground(lipgloss.Color("#BD93F9"))
	styleModalBtn       = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2")).Background(lipgloss.Color("#44475A"))
	styleModalBtnHover  = lipgloss.NewStyle().Foreground(lipgloss.Color("#282A36")).Background(lipgloss.Color("#8BE9FD")).Bold(true)
	styleModalBtnPrim   = lipgloss.NewStyle().Foreground(lipgloss.Color("#282A36")).Background(lipgloss.Color("#50FA7B")).Bold(true)
	styleModalBtnDanger = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2")).Background(lipgloss.Color("#FF5555")).Bold(true)
)

func wrapModalPlain(prefix, text string, width int) []string {
	if width <= 4 {
		return []string{truncatePlain(prefix+text, maxInt(1, width))}
	}
	pw := ansi.StringWidth(prefix)
	if pw+ansi.StringWidth(text) <= width {
		return []string{prefix + text}
	}
	indent := strings.Repeat(" ", minInt(pw, maxInt(2, width/3)))
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{truncatePlain(prefix, width)}
	}
	var out []string
	cur := prefix
	curW := pw
	for i, w := range words {
		ww := ansi.StringWidth(w)
		sep := ""
		if i > 0 && curW > pw {
			sep = " "
		}
		if curW+len(sep)+ww > width && curW > len(indent) {
			out = append(out, cur)
			cur = indent + w
			curW = ansi.StringWidth(cur)
		} else {
			cur += sep + w
			curW += len(sep) + ww
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func layoutModalButtons(buttons []modalButton, innerW, baseX int) ([]modalButton, int) {
	if len(buttons) == 0 {
		return buttons, 1
	}
	// Try full labels on 1 row first; fall back to compact short labels when narrow.
	totalW := func(useShort bool, gap int) int {
		w := 0
		for i, b := range buttons {
			if i > 0 {
				w += gap
			}
			lbl := b.label
			if useShort && b.shortLabel != "" {
				lbl = b.shortLabel
			}
			w += ansi.StringWidth(lbl)
		}
		return w
	}

	useShort := totalW(false, 2) > innerW
	gap := 2
	if useShort && totalW(true, 2) > innerW {
		gap = 1
	}

	out := make([]modalButton, len(buttons))
	row := 0
	curX := 0
	for i, b := range buttons {
		if useShort && b.shortLabel != "" {
			b.label = b.shortLabel
		}
		bw := ansi.StringWidth(b.label)
		if curX > 0 && curX+gap+bw > innerW {
			row++
			curX = 0
		}
		if curX > 0 {
			curX += gap
		}
		b.row = row
		b.startX = baseX + curX
		b.endX = baseX + minInt(innerW, curX+bw)
		curX += bw
		out[i] = b
	}
	return out, row + 1
}

func (m Model) computeModalSpec() modalSpec {
	s := modalSpec{selectableStart: -1}

	compactW := m.width <= 48
	s.padH = 2
	if compactW {
		s.padH = 1
	}
	s.compactChrome = m.height < 16

	boxW := minInt(maxInt(18, m.width-2), 84)
	if compactW {
		boxW = maxInt(18, m.width)
	}
	if m.modal == modalLog {
		boxW = maxInt(18, m.width-2)
		if compactW {
			boxW = maxInt(18, m.width)
		}
	}
	if boxW > m.width {
		boxW = m.width
	}
	innerW := maxInt(12, boxW-2-2*s.padH)
	s.boxW = boxW
	s.innerW = innerW

	var allLines []string
	switch m.modal {
	case modalConfirm:
		s.title = "Confirm Changes (" + m.backend.Name() + ")"
		if m.width >= 56 {
			s.title = "Confirm Pending Changes (" + m.backend.Name() + ")"
		}
		if len(m.confirmInst) > 0 {
			allLines = append(allLines, wrapModalPlain(styleBadgeInstall.Render(fmt.Sprintf("[+] Install (%d): ", len(m.confirmInst))), strings.Join(m.confirmInst, ", "), innerW)...)
		}
		if len(m.confirmRem) > 0 {
			allLines = append(allLines, wrapModalPlain(styleBadgeRemove.Render(fmt.Sprintf("[-] Remove (%d): ", len(m.confirmRem))), strings.Join(m.confirmRem, ", "), innerW)...)
		}
		if len(m.confirmUpgr) > 0 {
			allLines = append(allLines, wrapModalPlain(styleBadgeUpgrade.Render(fmt.Sprintf("[↑] Upgrade (%d): ", len(m.confirmUpgr))), strings.Join(m.confirmUpgr, ", "), innerW)...)
		}
		if m.backend.SupportsSudo() {
			st := stylePillSudoOff.Render("OFF")
			if m.sudoOn {
				env := m.privEnvFn()
				method := pm.ResolveElevation(m.authPref, env)
				st = stylePillSudoOn.Render("ON") + styleFooterMeta.Render(" ("+method.Describe()+")")
			}
			allLines = append(allLines, "Privilege: "+st)
		}
		allLines = append(allLines, "", stylePreviewKey.Render("Commands:"))
		for _, spec := range m.confirmSpecs {
			allLines = append(allLines, "  $ "+truncatePlain(spec.CommandLine(), maxInt(10, innerW-4)))
		}
		s.buttons = []modalButton{
			{label: " ⏎ Run in Jobs Panel ", shortLabel: " ⏎ Jobs ", action: modalActConfirmJobs, primary: true},
			{label: " F Foreground TTY ", shortLabel: " F TTY ", action: modalActConfirmFG},
		}
		if m.backend.SupportsSudo() && m.sudoOn {
			s.buttons = append(s.buttons, modalButton{
				label:      fmt.Sprintf(" A Auth: %s ", m.authPref.Label()),
				shortLabel: fmt.Sprintf(" A:%s ", m.authPref.Label()),
				action:     modalActToggleAuth,
			})
		}
		s.buttons = append(s.buttons, modalButton{label: " Esc Back ", shortLabel: " Esc ", action: modalActClose})

	case modalQuit:
		inst, rem, upgr := m.pendingCounts()
		s.title = "Exit Without Applying?"
		if m.width >= 52 {
			s.title = "Exit Without Applying Changes?"
		}
		allLines = []string{
			"You have staged changes:",
			fmt.Sprintf("  %s %d Install", styleBadgeInstall.Render("[+]"), inst),
			fmt.Sprintf("  %s %d Remove", styleBadgeRemove.Render("[-]"), rem),
			fmt.Sprintf("  %s %d Upgrade", styleBadgeUpgrade.Render("[↑]"), upgr),
		}
		s.buttons = []modalButton{
			{label: " ⏎ Discard & Quit ", shortLabel: " ⏎ Quit ", action: modalActQuitDiscard, danger: true},
			{label: " Esc Return ", shortLabel: " Esc ", action: modalActClose, primary: true},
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
			if innerW < 34 {
				allLines = append(allLines, fmt.Sprintf("%s%s%s", marker, b.Name(), active))
			} else {
				allLines = append(allLines, fmt.Sprintf("%s%-10s %s%s", marker, b.Name(), styleFooterMeta.Render(priv), active))
			}
		}
		s.buttons = []modalButton{
			{label: " ⏎ Switch ", shortLabel: " ⏎ OK ", action: modalActSelectPM, primary: true},
			{label: " Esc Cancel ", shortLabel: " Esc ", action: modalActClose},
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
			allLines = append(allLines, truncatePlain(ansi.Strip(m.logLines[i]), innerW))
		}
		if len(allLines) == 0 {
			allLines = append(allLines, styleMuted.Render("(no output)"))
		}
		s.buttons = []modalButton{
			{label: " y Copy Log ", shortLabel: " Copy ", action: modalActLogCopy},
			{label: " Esc Close ", shortLabel: " Close ", action: modalActClose, primary: true},
		}

	case modalSettings:
		s.title = "pmget v" + m.version + " — Settings"
		if m.width >= 60 {
			s.title = "pmget v" + m.version + " — Settings (saved automatically)"
		}
		s.selectableStart = 0
		s.selectableCount = pmgetSettingsCount
		s.selectedIdx = m.settingsIdx

		filterLbl := strings.ToLower(m.filterMode.Label())
		if m.filterMode == search.FilterPending {
			filterLbl = "all"
		}
		items := [pmgetSettingsCount][4]string{
			{"Search-First Mode", "Search-First", boolPill(m.searchFirst), "Type anywhere to search live (Alt+/)"},
			{"Info Preview Pane", "Info Preview", boolPill(m.previewOpen), "Show package metadata split pane"},
			{"Privilege Elevation", "Use Sudo", boolPill(m.sudoPref), "Elevate system PM operations"},
			{"Auth Method", "Auth Mode", stylePillPM.Render(fmt.Sprintf("%-9s", m.authPref.Label())), "auto / pkexec / sudo"},
			{"Default Filter", "Def. Filter", stylePillPM.Render(fmt.Sprintf("%-9s", filterLbl)), "all / installed / upgradeable"},
		}
		for i, it := range items {
			marker := "  "
			if i == m.settingsIdx {
				marker = styleGutterSelected.Render("▸ ")
			}
			var line string
			switch {
			case innerW >= 58:
				line = fmt.Sprintf("%s%-20s %s  %s", marker, styleFooterPath.Render(it[0]), it[2], styleFooterMeta.Render(it[3]))
			case innerW >= 36:
				nameW := maxInt(14, innerW-14)
				name := truncatePlain(it[0], nameW)
				pad := strings.Repeat(" ", maxInt(1, nameW-ansi.StringWidth(name)))
				line = marker + styleFooterPath.Render(name) + pad + it[2]
			default:
				nameW := maxInt(8, innerW-10)
				name := truncatePlain(it[1], nameW)
				pad := strings.Repeat(" ", maxInt(1, nameW-ansi.StringWidth(name)))
				line = marker + styleFooterPath.Render(name) + pad + strings.TrimSpace(it[2])
			}
			allLines = append(allLines, line)
		}
		s.buttons = []modalButton{
			{label: " ↺ Reset Defaults ", shortLabel: " ↺ Reset ", action: modalActResetDefaults, danger: true},
			{label: " Esc Close ", shortLabel: " Close ", action: modalActClose, primary: true},
		}

	case modalHelp:
		s.title = "pmget v" + m.version + " — Controls"
		if m.width >= 60 && m.searchFirst {
			s.title = "pmget v" + m.version + " — Controls (Search-First Mode)"
		}
		entries := [][2]string{
			{"SECTION", "Search & Navigation:"},
			{"Type / /", "Filter live (Search-First) or / in Nav mode"},
			{"Alt+/", "Switch Search-First ↔ Shortcut/Nav mode"},
			{"↑/↓, Drag", "Scroll list by drag/wheel · PgUp/Dn · Home/End"},
			{"Swipe ←/→", "Cycle filter tabs (All / Inst / Upgr / Pend)"},
			{"Alt+1..4", "Filter tabs (or 1..4 in Nav mode)"},
			{"Ctrl+S", "Remote store search (snap, paru, yay)"},
			{"Esc / [×]", "Clear search query (or quit on empty query)"},
			{"BLANK", ""},
			{"SECTION", "Package Actions & Settings:"},
			{"Space / ←→", "Stage or cycle package (Install / Upgrade / Remove)"},
			{"Enter", "Review & apply pending changes"},
			{"^U / [↑All]", "Select all available upgrades (u in Nav mode)"},
			{"Alt+M / [↻]", "Update package manager metadata cache"},
			{"^R / Alt+R", "Refresh package lists (bypass cache)"},
			{"Alt+A / ^X", "Autoremove cleanup / Clear all staged selections"},
			{"Tab / [Sudo]", "Toggle privilege elevation (Linux system PMs)"},
			{"^P / [▾ pm]", "Switch package manager backend (m in Nav mode)"},
			{"^, / [⚙]", "Open Settings modal (, in Nav mode)"},
			{"BLANK", ""},
			{"SECTION", "Inspection & Touch / Mouse:"},
			{"^V / [Info]", "Toggle package info preview ([▲][▼] / drag scroll)"},
			{"^Y / Alt+Y", "Copy package name / CLI command · ^E export list"},
			{"Tap badge", "1-tap stage · Double-tap row toggles · Footer bar"},
			{"Tap job", "Open scrollable log (^L) · [■]/[×] stop/dismiss"},
		}
		for _, e := range entries {
			switch e[0] {
			case "BLANK":
				allLines = append(allLines, "")
			case "SECTION":
				allLines = append(allLines, stylePreviewKey.Render(truncatePlain(e[1], innerW)))
			default:
				if innerW >= 58 {
					allLines = append(allLines, fmt.Sprintf("  %-13s %s", e[0], e[1]))
				} else {
					allLines = append(allLines, wrapModalPlain(" "+styleHintKey.Render(e[0])+" ", e[1], innerW)...)
				}
			}
		}
		s.buttons = []modalButton{
			{label: " Esc Close ", shortLabel: " Close ", action: modalActClose, primary: true},
		}
	}

	s.boxX = maxInt(0, (m.width-s.boxW)/2)
	s.buttons, s.buttonRows = layoutModalButtons(s.buttons, innerW, s.boxX+1+s.padH)

	// Chrome rows:
	// Normal:  top(1)+pad(1)+title(1)+blank(1) + body + blank(1)+buttons(R)+pad(1)+bot(1) = 7 + R
	// Compact: top(1)+title(1)+blank(1) + body + blank(1)+buttons(R)+bot(1) = 5 + R
	baseChrome := 7
	if s.compactChrome {
		baseChrome = 5
	}
	chromeH := baseChrome + s.buttonRows
	maxBodyH := maxInt(1, m.height-chromeH)

	s.totalLines = len(allLines)
	if m.modal == modalLog {
		s.lines = allLines
		if len(s.lines) > maxBodyH {
			s.lines = s.lines[:maxBodyH]
		}
		s.scrollOffset = 0
	} else {
		maxOff := maxInt(0, len(allLines)-maxBodyH)
		off := minInt(maxOff, maxInt(0, m.modalScroll))
		// Keep selected row visible when modal has selectable rows (e.g. PM switcher).
		if s.selectableStart >= 0 && s.selectableCount > 0 {
			selLine := s.selectableStart + s.selectedIdx
			if selLine < off {
				off = selLine
			}
			if selLine >= off+maxBodyH {
				off = selLine - maxBodyH + 1
			}
			off = minInt(maxOff, maxInt(0, off))
		}
		s.scrollOffset = off
		end := minInt(len(allLines), off+maxBodyH)
		s.lines = allLines[off:end]
	}

	s.boxH = chromeH + len(s.lines)
	s.boxY = maxInt(0, (m.height-s.boxH)/2)
	if s.compactChrome {
		s.titleY = s.boxY + 1
		s.contentY = s.boxY + 3
		s.buttonsY = s.boxY + 4 + len(s.lines)
	} else {
		s.titleY = s.boxY + 2
		s.contentY = s.boxY + 4
		s.buttonsY = s.boxY + 5 + len(s.lines)
	}

	// Build right-aligned title-bar touch controls: [▲] [▼] (when scrollable) + [×] close.
	scrollable := (m.modal != modalLog && s.totalLines > len(s.lines)) ||
		(m.modal == modalLog && len(m.logLines) > m.logViewportHeight())
	var tBtns []modalButton
	if scrollable {
		tBtns = append(tBtns,
			modalButton{label: "[▲]", action: modalActScrollUp},
			modalButton{label: "[▼]", action: modalActScrollDown},
		)
	}
	tBtns = append(tBtns, modalButton{label: "[×]", action: modalActClose})
	ctrlW := 0
	for i, b := range tBtns {
		if i > 0 {
			ctrlW++
		}
		ctrlW += ansi.StringWidth(b.label)
	}
	startCtrlX := s.boxX + 1 + s.padH + maxInt(0, innerW-ctrlW)
	cx := startCtrlX
	for i := range tBtns {
		bw := ansi.StringWidth(tBtns[i].label)
		tBtns[i].startX = cx
		tBtns[i].endX = cx + bw
		cx += bw + 1
	}
	s.titleHits = tBtns

	return s
}

func (m Model) renderModalOverlay() string {
	s := m.computeModalSpec()
	innerBoxW := s.boxW - 2 // inside vertical borders

	borderL := styleModalBorder.Render("│")
	borderR := styleModalBorder.Render("│")
	padStr := strings.Repeat(" ", s.padH)
	padLR := headerBgSeq + padStr + "\x1b[0m"

	wrapBoxRow := func(innerContent, bgSeq string) string {
		if bgSeq == headerBgSeq {
			return borderL + renderHighlightedLine(padStr+innerContent, innerBoxW, headerBgSeq) + borderR
		}
		return borderL + padLR + renderHighlightedLine(innerContent, s.innerW, bgSeq) + padLR + borderR
	}

	// Render title line with right-aligned [▲] [▼] [×] touch buttons.
	ctrlW := 0
	var ctrlBuf strings.Builder
	for i, tb := range s.titleHits {
		if i > 0 {
			ctrlBuf.WriteByte(' ')
			ctrlW++
		}
		ctrlW += ansi.StringWidth(tb.label)
		if tb.action == modalActClose {
			ctrlBuf.WriteString(stylePill.Render(tb.label))
		} else {
			ctrlBuf.WriteString(stylePillActive.Render(tb.label))
		}
	}
	titleAvail := maxInt(4, s.innerW-ctrlW-1)
	titlePlain := truncatePlain(s.title, titleAvail)
	titleGap := maxInt(1, s.innerW-ansi.StringWidth(titlePlain)-ctrlW)
	titleRow := styleModalTitle.Render(titlePlain) + strings.Repeat(" ", titleGap) + ctrlBuf.String()

	var boxRows []string
	boxRows = append(boxRows, styleModalBorder.Render("╭"+strings.Repeat("─", innerBoxW)+"╮"))
	if !s.compactChrome {
		boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))
	}
	boxRows = append(boxRows, wrapBoxRow(titleRow, headerBgSeq))
	boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))

	for i, line := range s.lines {
		origIdx := s.scrollOffset + i
		bg := headerBgSeq
		if s.selectableStart >= 0 && origIdx >= s.selectableStart && origIdx < s.selectableStart+s.selectableCount {
			itemIdx := origIdx - s.selectableStart
			if itemIdx == s.selectedIdx {
				bg = selectedBgSeq
			} else if itemIdx == m.hoverModalRow {
				bg = hoverBgSeq
			}
		}
		boxRows = append(boxRows, wrapBoxRow(line, bg))
	}

	boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))

	// Render clickable button row(s) matching exact layoutModalButtons coordinates.
	for r := 0; r < s.buttonRows; r++ {
		var btnBuf strings.Builder
		curX := s.boxX + 1 + s.padH
		for i, btn := range s.buttons {
			if btn.row != r {
				continue
			}
			if btn.startX > curX {
				btnBuf.WriteString(strings.Repeat(" ", btn.startX-curX))
				curX = btn.startX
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
			curX += ansi.StringWidth(btn.label)
		}
		if r == s.buttonRows-1 {
			var pos string
			if m.modal == modalLog && len(m.logLines) > 0 {
				vh := m.logViewportHeight()
				end := minInt(len(m.logLines), m.logScroll+vh)
				pos = fmt.Sprintf("  L%d-%d/%d", m.logScroll+1, end, len(m.logLines))
			} else if m.modal != modalLog && s.totalLines > len(s.lines) {
				end := minInt(s.totalLines, s.scrollOffset+len(s.lines))
				pos = fmt.Sprintf("  %d-%d/%d", s.scrollOffset+1, end, s.totalLines)
			}
			if pos != "" && (curX-(s.boxX+1+s.padH))+ansi.StringWidth(pos) <= s.innerW {
				btnBuf.WriteString(styleFooterMeta.Render(pos))
			}
		}
		boxRows = append(boxRows, wrapBoxRow(btnBuf.String(), headerBgSeq))
	}

	if !s.compactChrome {
		boxRows = append(boxRows, wrapBoxRow("", headerBgSeq))
	}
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

func (m *Model) scrollModal(delta int) {
	s := m.computeModalSpec()
	maxOff := maxInt(0, s.totalLines-len(s.lines))
	m.modalScroll = minInt(maxOff, maxInt(0, m.modalScroll+delta))
}

func (m *Model) ensureModalSelectionVisible(selIdx int) {
	s := m.computeModalSpec()
	if len(s.lines) == 0 {
		return
	}
	if selIdx < m.modalScroll {
		m.modalScroll = selIdx
	}
	if selIdx >= m.modalScroll+len(s.lines) {
		m.modalScroll = selIdx - len(s.lines) + 1
	}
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
	m.modalScroll = 0
	m.dragKind = dragNone
	m.modal = modalNone
}

func (m *Model) handleModalMouse(msg tea.MouseMsg) tea.Cmd {
	s := m.computeModalSpec()
	m.hoverModalRow = -1
	m.hoverModalBtn = -1

	// Touch-drag vertical scrolling inside modal content.
	if msg.Action == tea.MouseActionMotion && msg.Button == tea.MouseButtonLeft && m.dragKind == dragModal {
		dy := m.dragLastY - msg.Y
		if dy != 0 {
			m.dragLastY = msg.Y
			if m.modal == modalLog {
				m.scrollLog(dy)
			} else {
				m.scrollModal(dy)
			}
		}
		return nil
	}

	// Mouse wheel scrolling inside modals.
	if msg.Button == tea.MouseButtonWheelUp {
		switch m.modal {
		case modalLog:
			m.scrollLog(-3)
		case modalPMSwitch:
			if m.pmSwitchIdx > 0 {
				m.pmSwitchIdx--
				m.ensureModalSelectionVisible(m.pmSwitchIdx)
			}
		case modalSettings:
			if m.settingsIdx > 0 {
				m.settingsIdx--
				m.ensureModalSelectionVisible(m.settingsIdx)
			}
		default:
			m.scrollModal(-3)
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
				m.ensureModalSelectionVisible(m.pmSwitchIdx)
			}
		case modalSettings:
			if m.settingsIdx < pmgetSettingsCount-1 {
				m.settingsIdx++
				m.ensureModalSelectionVisible(m.settingsIdx)
			}
		default:
			m.scrollModal(3)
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

	// Hit-test title-bar touch controls ([▲] [▼] [×]).
	if msg.Y == s.titleY && msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		for _, tb := range s.titleHits {
			if msg.X >= tb.startX && msg.X < tb.endX {
				return m.executeModalAction(tb.action)
			}
		}
	}

	// Hit-test selectable rows (e.g., PM switcher list).
	if s.selectableStart >= 0 && msg.X >= s.boxX+1+s.padH && msg.X < s.boxX+s.boxW-1-s.padH {
		relY := msg.Y - s.contentY
		if relY >= 0 && relY < len(s.lines) {
			origIdx := s.scrollOffset + relY
			if origIdx >= s.selectableStart && origIdx < s.selectableStart+s.selectableCount {
				itemIdx := origIdx - s.selectableStart
				m.hoverModalRow = itemIdx
				if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
					if m.modal == modalPMSwitch {
						m.pmSwitchIdx = itemIdx
						return m.commitPMSwitch()
					}
					if m.modal == modalSettings {
						m.settingsIdx = itemIdx
						return m.toggleSetting(itemIdx, 1)
					}
				}
				return nil
			}
		}
	}

	// Start touch-drag on non-selectable modal body press.
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft &&
		msg.Y >= s.contentY && msg.Y < s.contentY+len(s.lines) {
		m.dragKind = dragModal
		m.dragLastY = msg.Y
		return nil
	}

	// Hit-test footer buttons (supports wrapped multi-row buttons on narrow screens).
	if msg.Y >= s.buttonsY && msg.Y < s.buttonsY+s.buttonRows {
		btnRow := msg.Y - s.buttonsY
		for i, btn := range s.buttons {
			if btn.row == btnRow && msg.X >= btn.startX && msg.X < btn.endX {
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
	case modalActResetDefaults:
		m.searchFirst = true
		m.searchFocused = false
		m.previewOpen = true
		m.sudoPref = false
		m.sudoOn = m.backend.SupportsSudo() && m.runner.IsRoot()
		m.authPref = pm.AuthAuto
		m.filterMode = search.FilterAll
		m.persistPrefs()
		return tea.Batch(m.rebuildFilterPreserveCursor(), m.showToast("Settings reset to defaults", false))
	case modalActScrollUp:
		if m.modal == modalLog {
			m.scrollLog(-maxInt(1, m.logViewportHeight()-1))
		} else {
			m.scrollModal(-3)
		}
	case modalActScrollDown:
		if m.modal == modalLog {
			m.scrollLog(maxInt(1, m.logViewportHeight()-1))
		} else {
			m.scrollModal(3)
		}
	case modalActLogCopy:
		if err := m.copyFn(strings.Join(m.logLines, "\n")); err != nil {
			return m.showToast("Copy failed: "+err.Error(), true)
		}
		return m.showToast("Copied full job log", false)
	}
	return nil
}

func (m *Model) toggleSetting(idx, dir int) tea.Cmd {
	switch idx {
	case 0: // Search-First Mode
		return m.toggleSearchFirst()
	case 1: // Info Preview Pane
		return m.togglePreview()
	case 2: // Privilege Elevation
		return m.toggleSudo()
	case 3: // Auth Method
		modes := []pm.AuthPreference{pm.AuthAuto, pm.AuthPkexec, pm.AuthSudo}
		cur := 0
		for i, v := range modes {
			if v == m.authPref {
				cur = i
				break
			}
		}
		m.authPref = modes[(cur+dir+len(modes))%len(modes)]
		m.persistPrefs()
	case 4: // Default Filter
		modes := []search.FilterMode{search.FilterAll, search.FilterInstalled, search.FilterUpgradeable}
		cur := 0
		for i, v := range modes {
			if v == m.filterMode {
				cur = i
				break
			}
		}
		return m.setFilterMode(modes[(cur+dir+len(modes))%len(modes)])
	}
	return nil
}
