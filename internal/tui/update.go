package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gabrielmsilva00/pmget/internal/cache"
	"github.com/gabrielmsilva00/pmget/internal/pm"
	"github.com/gabrielmsilva00/pmget/internal/search"
)

// Update handles all Bubble Tea messages: keys, mouse, async loads, previews, and jobs.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = maxInt(20, msg.Width)
		m.height = maxInt(6, msg.Height)
		m.scrollJobs(0)
		m.clampCursor()
		m.rebuildChrome()
		return m, nil

	case clearToastMsg:
		if msg.id == m.toastID {
			m.toastText = ""
			m.toastIsErr = false
		}
		return m, nil

	case remoteVersionMsg:
		m.remoteVersion = msg.version
		m.rebuildChrome()
		return m, nil

	case dataLoadedMsg:
		if msg.gen != m.loadGen || msg.pmName != m.backend.Name() {
			return m, nil
		}
		m.loading = false
		loadErr := msg.catalogErr
		if loadErr == nil {
			loadErr = msg.err
		}
		if loadErr != nil && len(msg.catalog) == 0 {
			m.loadErr = loadErr.Error()
			m.items = nil
			m.filtered = nil
			m.rebuildChrome()
			return m, m.showToast(m.loadErr, true)
		}
		m.loadErr = ""
		if msg.catalogErr != nil {
			m.loadErr = "Catalog unavailable (r to retry): " + msg.catalogErr.Error()
		}
		m.installedMap = msg.installed
		m.upgradeMap = msg.upgradeable
		m.items = search.BuildIndex(msg.catalog, msg.installed, msg.upgradeable)
		// Drop any stale staged actions that no longer make sense (e.g., already installed/removed).
		m.reconcileStates()
		cmd := m.rebuildFilterPreserveCursor()
		if msg.catalogErr == nil && msg.err != nil {
			return m, tea.Batch(cmd, m.showToast("Partial load: "+msg.err.Error(), true))
		}
		return m, cmd

	case remoteSearchDoneMsg:
		if msg.gen != m.remoteGen || msg.pmName != m.backend.Name() {
			return m, nil
		}
		m.remoteSearching = false
		if msg.err != nil {
			return m, m.showToast("Remote search failed: "+msg.err.Error(), true)
		}
		if len(msg.pkgs) == 0 {
			return m, m.showToast("No remote matches for "+msg.query, false)
		}
		// Merge remote results into current catalog index without duplicating existing IDs.
		existing := make(map[string]struct{}, len(m.items))
		catalog := make([]pm.Package, 0, len(m.items)+len(msg.pkgs))
		for _, it := range m.items {
			existing[it.Pkg.ID] = struct{}{}
			catalog = append(catalog, it.Pkg)
		}
		added := 0
		for _, p := range msg.pkgs {
			if _, ok := existing[p.ID]; !ok {
				existing[p.ID] = struct{}{}
				catalog = append(catalog, p)
				added++
			}
		}
		m.items = search.BuildIndex(catalog, m.installedMap, m.upgradeMap)
		cmd := m.rebuildFilterPreserveCursor()
		return m, tea.Batch(cmd, m.showToast(fmt.Sprintf("Remote search: +%d packages", added), false))

	case previewDebounceMsg:
		if msg.gen != m.previewGen || !m.previewOpen || msg.pkgID != m.previewPkg {
			return m, nil
		}
		b := m.backend
		gen := msg.gen
		pkgID := msg.pkgID
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			info, err := b.FetchInfo(ctx, pkgID)
			return previewLoadedMsg{gen: gen, pmName: b.Name(), pkgID: pkgID, text: info, err: err}
		}

	case previewLoadedMsg:
		if msg.pmName == m.backend.Name() && msg.err == nil && msg.text != "" {
			m.previewCache[msg.pmName+":"+msg.pkgID] = msg.text
		}
		if msg.gen != m.previewGen || msg.pkgID != m.previewPkg {
			return m, nil
		}
		m.previewLoading = false
		if msg.err != nil {
			m.previewText = "Failed to load package info:\n" + msg.err.Error()
		} else if strings.TrimSpace(msg.text) == "" {
			m.previewText = "(no package metadata returned)"
		} else {
			m.previewText = msg.text
		}
		m.previewLines = strings.Split(m.previewText, "\n")
		m.previewScroll = 0
		return m, nil

	case jobTickMsg:
		return m, m.handleJobTick()

	case jobDoneMsg:
		return m, m.handleJobDone(msg)

	case sudoAuthDoneMsg:
		var cmds []tea.Cmd
		if msg.fromTTY {
			cmds = append(cmds, tea.EnableMouseAllMotion)
		}
		if msg.err != nil {
			cmds = append(cmds, m.showToast("Authentication failed or cancelled", true))
			return m, tea.Sequence(cmds...)
		}
		cmds = append(cmds, m.startJobNow(msg.label, msg.pmName, pm.WithNonInteractiveSudo(msg.specs), msg.mutatesInventory, msg.invalidatesAll))
		return m, tea.Sequence(cmds...)

	case foregroundExecDoneMsg:
		var cmds []tea.Cmd
		cmds = append(cmds, tea.EnableMouseAllMotion)
		if msg.err != nil {
			cmds = append(cmds, m.showToast("Failed: "+msg.label+" ("+msg.err.Error()+")", true))
		} else {
			cmds = append(cmds, m.showToast("Completed: "+msg.label, false))
		}
		if msg.invalidatesAll && m.store != nil {
			m.store.Invalidate(msg.pmName)
		} else if msg.mutatesInventory && m.store != nil {
			m.store.InvalidateUpgrades(msg.pmName)
		}
		if msg.mutatesInventory && msg.pmName == m.backend.Name() {
			cmds = append(cmds, m.triggerLoad(msg.invalidatesAll))
		}
		return m, tea.Batch(cmds...)

	case tea.MouseMsg:
		return m, m.handleMouse(msg)

	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}

	return m, nil
}

func (m *Model) reconcileStates() {
	st := m.states()
	byID := make(map[string]*search.Item, len(m.items))
	for i := range m.items {
		byID[m.items[i].Pkg.ID] = &m.items[i]
	}
	for id, s := range st {
		it, ok := byID[id]
		if !ok {
			delete(st, id)
			continue
		}
		switch s {
		case search.StateInstall:
			if it.IsInst {
				delete(st, id)
			}
		case search.StateRemove:
			if !it.IsInst {
				delete(st, id)
			}
		case search.StateUpgrade:
			if !it.IsUpgr {
				delete(st, id)
			}
		}
	}
}

func (m *Model) toggleSearchFirst() tea.Cmd {
	m.searchFirst = !m.searchFirst
	if !m.searchFirst {
		m.searchFocused = false
	}
	m.persistPrefs()
	m.rebuildChrome()
	mode := "Shortcut / Nav"
	if m.searchFirst {
		mode = "Search-First"
	}
	return m.showToast("Input mode: "+mode, false)
}

func (m *Model) cycleFilterMode(delta int) tea.Cmd {
	modes := []search.FilterMode{search.FilterAll, search.FilterInstalled, search.FilterUpgradeable, search.FilterPending}
	cur := 0
	for i, fm := range modes {
		if fm == m.filterMode {
			cur = i
			break
		}
	}
	next := (cur + delta + len(modes)) % len(modes)
	return m.setFilterMode(modes[next])
}

func (m *Model) handleCommonModifierKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "f1", "alt+?":
		m.modalScroll = 0
		m.modal = modalHelp
		return nil, true
	case "ctrl+,", "alt+,", "f10":
		m.modalScroll = 0
		m.modal = modalSettings
		return nil, true
	case "alt+/":
		return m.toggleSearchFirst(), true
	case "ctrl+q", "alt+q":
		return m.requestQuit(), true
	case "alt+1":
		return m.setFilterMode(search.FilterAll), true
	case "alt+2":
		return m.setFilterMode(search.FilterInstalled), true
	case "alt+3":
		return m.setFilterMode(search.FilterUpgradeable), true
	case "alt+4":
		return m.setFilterMode(search.FilterPending), true
	case "ctrl+v", "alt+v":
		return m.togglePreview(), true
	case "ctrl+u", "alt+u":
		return m.selectAllUpgrades(), true
	case "alt+m":
		return m.runMetadataUpdate(), true
	case "ctrl+r", "alt+r":
		return m.triggerLoad(true), true
	case "ctrl+p", "alt+p":
		return m.openPMSwitchModal(), true
	case "alt+a":
		return m.runAutoremove(), true
	case "ctrl+x", "alt+x":
		return m.clearPending(), true
	case "ctrl+y":
		return m.copySelectedName(), true
	case "alt+y":
		return m.copySelectedCommand(), true
	case "ctrl+e":
		return m.exportInstalledToClipboard(), true
	case "ctrl+l":
		if len(m.jobs) > 0 {
			m.openLogModal(m.jobs[0])
		}
		return nil, true
	case "ctrl+s":
		if m.backend.SupportsRemoteSearch() && strings.TrimSpace(m.query) != "" {
			return m.triggerRemoteSearch(), true
		}
		return nil, true
	case "alt+[":
		m.scrollPreview(-3)
		return nil, true
	case "alt+]":
		m.scrollPreview(3)
		return nil, true
	}
	return nil, false
}

func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	if msg.Type == tea.KeyCtrlC {
		return tea.Quit
	}

	// Modal keyboard handling takes precedence.
	if m.modal != modalNone {
		return m.handleModalKey(msg)
	}

	// Modifier shortcuts work consistently in both Search-First and Shortcut/Nav modes.
	if cmd, handled := m.handleCommonModifierKey(msg); handled {
		return cmd
	}

	// Shortcut / Nav mode (when Search-First is turned OFF and search bar is not focused).
	if !m.searchFirst && !m.searchFocused {
		return m.handleNavModeKey(msg)
	}

	// Search-first mode (or active search focus in Nav mode): printable characters
	// always filter live without triggering destructive shortcuts.
	switch msg.String() {
	case "esc":
		if !m.searchFirst && m.searchFocused {
			m.searchFocused = false
			if m.query != "" {
				m.query = ""
				return m.rebuildFilterPreserveCursor()
			}
			m.rebuildChrome()
			return nil
		}
		if m.query != "" {
			m.query = ""
			return m.rebuildFilterPreserveCursor()
		}
		return m.requestQuit()
	case "enter":
		if !m.searchFirst && m.searchFocused {
			m.searchFocused = false
			m.rebuildChrome()
			return nil
		}
		return m.openApplyModal()
	case "tab":
		return m.toggleSudo()

	case "up":
		m.moveCursor(-1)
		return m.schedulePreview()
	case "down":
		m.moveCursor(1)
		return m.schedulePreview()
	case "pgup":
		m.moveCursor(-m.listHeight())
		return m.schedulePreview()
	case "pgdown", "ctrl+d":
		m.moveCursor(m.listHeight())
		return m.schedulePreview()
	case "home", "ctrl+t", "alt+t":
		m.cursor = 0
		m.clampCursor()
		return m.schedulePreview()
	case "end", "ctrl+b", "alt+b":
		m.cursor = maxInt(0, len(m.filtered)-1)
		m.clampCursor()
		return m.schedulePreview()

	case " ", "right":
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, 1)
			if m.filterMode == search.FilterPending {
				return m.rebuildFilterPreserveCursor()
			}
		}
		return nil
	case "left":
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, -1)
			if m.filterMode == search.FilterPending {
				return m.rebuildFilterPreserveCursor()
			}
		}
		return nil
	case "ctrl+k":
		if m.query != "" {
			m.query = ""
			return m.rebuildFilterPreserveCursor()
		}
		return nil
	case "ctrl+w":
		if m.query != "" {
			r := []rune(strings.TrimRight(m.query, " "))
			for len(r) > 0 && r[len(r)-1] != ' ' {
				r = r[:len(r)-1]
			}
			m.query = string(r)
			return m.rebuildFilterPreserveCursor()
		}
		return nil
	}

	switch msg.Type {
	case tea.KeyBackspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			return m.rebuildFilterPreserveCursor()
		}
	case tea.KeyRunes:
		if !msg.Alt {
			s := string(msg.Runes)
			if isTerminalColorReport(s) {
				return nil
			}
			m.query += s
			return m.rebuildFilterPreserveCursor()
		}
	}
	return nil
}

func (m *Model) handleNavModeKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "/":
		m.searchFocused = true
		m.rebuildChrome()
	case "q":
		return m.requestQuit()
	case "esc":
		if m.query != "" {
			m.query = ""
			return m.rebuildFilterPreserveCursor()
		}
		return m.requestQuit()
	case "enter":
		return m.openApplyModal()
	case "up", "k":
		m.moveCursor(-1)
		return m.schedulePreview()
	case "down", "j":
		m.moveCursor(1)
		return m.schedulePreview()
	case "pgup":
		m.moveCursor(-m.listHeight())
		return m.schedulePreview()
	case "pgdown", "ctrl+d":
		m.moveCursor(m.listHeight())
		return m.schedulePreview()
	case "home", "g":
		m.cursor = 0
		m.clampCursor()
		return m.schedulePreview()
	case "end", "G":
		m.cursor = maxInt(0, len(m.filtered)-1)
		m.clampCursor()
		return m.schedulePreview()
	case " ", "right", "l":
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, 1)
			if m.filterMode == search.FilterPending {
				return m.rebuildFilterPreserveCursor()
			}
		}
	case "left", "h":
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, -1)
			if m.filterMode == search.FilterPending {
				return m.rebuildFilterPreserveCursor()
			}
		}
	case "1":
		return m.setFilterMode(search.FilterAll)
	case "2":
		return m.setFilterMode(search.FilterInstalled)
	case "3":
		return m.setFilterMode(search.FilterUpgradeable)
	case "4":
		return m.setFilterMode(search.FilterPending)
	case "u":
		return m.selectAllUpgrades()
	case "i", "v":
		return m.togglePreview()
	case "m", "p":
		return m.openPMSwitchModal()
	case "s", "tab":
		return m.toggleSudo()
	case "r":
		return m.triggerLoad(true)
	case "M":
		return m.runMetadataUpdate()
	case "x":
		return m.clearPending()
	case "y":
		return m.copySelectedName()
	case "Y":
		return m.copySelectedCommand()
	case "L":
		if len(m.jobs) > 0 {
			m.openLogModal(m.jobs[0])
		}
	case ",":
		m.modalScroll = 0
		m.modal = modalSettings
	case "?":
		m.modalScroll = 0
		m.modal = modalHelp
	}
	return nil
}

// isTerminalColorReport detects leaked OSC 10/11/12 color replies (e.g. "11;rgb:2828/2a2a/3636").
func isTerminalColorReport(s string) bool {
	return strings.Contains(s, ";rgb:") || strings.Contains(s, ";rgba:")
}

func (m *Model) handleModalKey(msg tea.KeyMsg) tea.Cmd {
	switch m.modal {
	case modalConfirm:
		switch msg.String() {
		case "esc", "q", "n":
			m.closeModal()
		case "enter", "y":
			return m.executePending(false)
		case "f", "F":
			return m.executePending(true)
		case "a", "A":
			m.cycleAuthPref()
		case "up", "k":
			m.scrollModal(-1)
		case "down", "j":
			m.scrollModal(1)
		case "pgup":
			m.scrollModal(-6)
		case "pgdown":
			m.scrollModal(6)
		}
	case modalQuit:
		switch msg.String() {
		case "esc", "n", " ":
			m.closeModal()
		case "enter", "y", "q":
			return tea.Quit
		}
	case modalPMSwitch:
		switch msg.String() {
		case "esc", "q":
			m.closeModal()
		case "up", "k":
			if m.pmSwitchIdx > 0 {
				m.pmSwitchIdx--
				m.ensureModalSelectionVisible(m.pmSwitchIdx)
			}
		case "down", "j":
			if m.pmSwitchIdx < len(m.allBackends)-1 {
				m.pmSwitchIdx++
				m.ensureModalSelectionVisible(m.pmSwitchIdx)
			}
		case "enter":
			return m.commitPMSwitch()
		}
	case modalLog:
		switch msg.String() {
		case "esc", "q":
			m.closeModal()
		case "up", "k":
			m.scrollLog(-1)
		case "down", "j":
			m.scrollLog(1)
		case "pgup":
			m.scrollLog(-maxInt(3, m.logViewportHeight()-1))
		case "pgdown":
			m.scrollLog(maxInt(3, m.logViewportHeight()-1))
		case "g", "home":
			m.logScroll = 0
		case "G", "end":
			m.logScroll = maxInt(0, len(m.logLines)-m.logViewportHeight())
		case "y", "c":
			if err := m.copyFn(strings.Join(m.logLines, "\n")); err != nil {
				return m.showToast("Copy failed: "+err.Error(), true)
			}
			return m.showToast("Copied full job log", false)
		}
	case modalSettings:
		switch msg.String() {
		case "esc", "q", ",":
			m.closeModal()
		case "up", "k":
			if m.settingsIdx > 0 {
				m.settingsIdx--
				m.ensureModalSelectionVisible(m.settingsIdx)
			}
		case "down", "j":
			if m.settingsIdx < pmgetSettingsCount-1 {
				m.settingsIdx++
				m.ensureModalSelectionVisible(m.settingsIdx)
			}
		case "enter", " ", "right", "l":
			return m.toggleSetting(m.settingsIdx, 1)
		case "left", "h":
			return m.toggleSetting(m.settingsIdx, -1)
		}
	case modalHelp:
		switch msg.String() {
		case "esc", "q", "?", "enter", " ":
			m.closeModal()
		case "up", "k":
			m.scrollModal(-1)
		case "down", "j":
			m.scrollModal(1)
		case "pgup":
			m.scrollModal(-6)
		case "pgdown":
			m.scrollModal(6)
		case "g", "home":
			m.modalScroll = 0
		case "G", "end":
			m.scrollModal(1000)
		}
	}
	return nil
}

func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.modal != modalNone {
		if msg.Action == tea.MouseActionRelease {
			m.dragKind = dragNone
		}
		return m.handleModalMouse(msg)
	}

	// Touch-drag vertical scrolling and horizontal swipe tab cycling.
	if msg.Action == tea.MouseActionMotion && msg.Button == tea.MouseButtonLeft && m.dragKind != dragNone {
		dy := m.dragLastY - msg.Y
		if dy != 0 {
			m.dragMoved = true
			m.dragLastY = msg.Y
			switch m.dragKind {
			case dragList:
				m.moveCursor(dy)
				return m.schedulePreview()
			case dragPreview:
				m.scrollPreview(dy)
			}
		}
		if m.dragKind == dragList {
			if dx := msg.X - m.dragStartX; dx >= 4 || dx <= -4 {
				m.dragMoved = true
			}
		}
		return nil
	}

	if msg.Action == tea.MouseActionRelease {
		if m.dragKind == dragList && m.dragMoved {
			dx := msg.X - m.dragStartX
			totalDY := msg.Y - m.dragStartY
			if totalDY < 0 {
				totalDY = -totalDY
			}
			m.dragKind = dragNone
			m.dragMoved = false
			if dx <= -4 && totalDY <= 2 {
				return m.cycleFilterMode(1)
			}
			if dx >= 4 && totalDY <= 2 {
				return m.cycleFilterMode(-1)
			}
			return nil
		}
		m.dragKind = dragNone
		m.dragMoved = false
	}

	// Track hover highlights across header, search bar, filter bar, preview, list, jobs, and footer.
	m.hoverHit = -1
	m.hoverSearch = -1
	m.hoverSub = -1
	m.hoverFooter = -1
	m.hoverPrev = -1
	m.hoverRow = -1
	m.hoverJobLine = -1

	if msg.Y == 0 {
		for i, h := range m.headerHits {
			if h.StartX >= 0 && msg.X >= h.StartX && msg.X < h.EndX {
				m.hoverHit = i
				break
			}
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.hoverHit >= 0 {
			return m.activateHit(m.headerHits[m.hoverHit].Kind)
		}
		return nil
	}

	if msg.Y == 1 {
		for i, h := range m.searchHits {
			if h.StartX >= 0 && msg.X >= h.StartX && msg.X < h.EndX {
				m.hoverSearch = i
				break
			}
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.hoverSearch >= 0 {
			return m.activateHit(m.searchHits[m.hoverSearch].Kind)
		}
		return nil
	}

	if msg.Y == 2 {
		for i, h := range m.subHits {
			if h.StartX >= 0 && msg.X >= h.StartX && msg.X < h.EndX {
				m.hoverSub = i
				break
			}
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.hoverSub >= 0 {
			return m.activateHit(m.subHits[m.hoverSub].Kind)
		}
		return nil
	}

	// Clickable footer action/hint bar (bottom row).
	if footerY := m.footerActionY(); footerY >= 0 && msg.Y == footerY {
		_, hits := m.computeFooterBar()
		for i, h := range hits {
			if msg.X >= h.StartX && msg.X < h.EndX {
				m.hoverFooter = i
				break
			}
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.hoverFooter >= 0 {
			return m.activateHit(hits[m.hoverFooter].Kind)
		}
		return nil
	}

	// Jobs panel region.
	jobTop := m.jobPanelTop()
	jobLines := m.jobPanelLines()
	if jobLines > 0 && msg.Y >= jobTop && msg.Y < jobTop+jobLines {
		line := msg.Y - jobTop
		vis := m.visibleJobCount()
		off := minInt(m.jobOffset, maxInt(0, len(m.jobs)-vis))
		if line < vis {
			m.hoverJobLine = line
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollJobs(-1)
			return nil
		case tea.MouseButtonWheelDown:
			m.scrollJobs(1)
			return nil
		}
		if msg.Action == tea.MouseActionPress {
			if line < vis {
				idx := off + line
				if msg.Button == tea.MouseButtonLeft {
					// Tapping the right-hand [■]/[×] pill stops/dismisses the job (touch equivalent of right-click).
					if m.width >= 22 && msg.X >= m.jobActionStartX() {
						return m.killOrDismissJob(idx)
					}
					m.openLogModal(m.jobs[idx])
					return nil
				}
				if msg.Button == tea.MouseButtonRight {
					return m.killOrDismissJob(idx)
				}
			} else if line == vis && len(m.jobs) > vis && msg.Button == tea.MouseButtonLeft {
				step := maxInt(1, vis)
				if m.jobOffset+step >= len(m.jobs) {
					m.jobOffset = 0
				} else {
					m.scrollJobs(step)
				}
			}
		}
		return nil
	}

	// Check if mouse is inside preview pane.
	if m.inPreviewRegion(msg.X, msg.Y) {
		_, prevY := m.previewOrigin()
		if msg.Y == prevY {
			_, prevHits := m.computePreviewHeader(m.previewWidth(), m.previewHeight())
			for i, h := range prevHits {
				if msg.X >= h.StartX && msg.X < h.EndX {
					m.hoverPrev = i
					break
				}
			}
			if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.hoverPrev >= 0 {
				return m.activateHit(prevHits[m.hoverPrev].Kind)
			}
			return nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			m.dragKind = dragPreview
			m.dragLastY = msg.Y
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollPreview(-wheelScrollLines)
		case tea.MouseButtonWheelDown:
			m.scrollPreview(wheelScrollLines)
		}
		return nil
	}

	// Package list region.
	listTop := m.headerRows()
	listEnd := listTop + m.listHeight()
	if msg.Y >= listTop && msg.Y < listEnd && msg.X < m.listWidth() {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.moveCursor(-wheelScrollLines)
			return m.schedulePreview()
		case tea.MouseButtonWheelDown:
			m.moveCursor(wheelScrollLines)
			return m.schedulePreview()
		}

		idx := m.offset + (msg.Y - listTop)
		if idx >= 0 && idx < len(m.filtered) {
			m.hoverRow = idx
			if msg.Action == tea.MouseActionPress {
				if msg.Button == tea.MouseButtonLeft {
					m.dragKind = dragList
					m.dragStartX = msg.X
					m.dragStartY = msg.Y
					m.dragLastY = msg.Y
					m.dragMoved = false
				}
				m.cursor = idx
				m.clampCursor()
				it := m.selectedItem()
				if it == nil {
					return nil
				}
				switch msg.Button {
				case tea.MouseButtonLeft:
					if msg.Alt {
						return m.copySelectedCommand()
					}
					if msg.Ctrl {
						return m.copySelectedName()
					}
					// Tapping gutter or status badge columns [0..6] toggles immediately (thumb-friendly).
					if msg.X >= 0 && msg.X <= 6 {
						m.cyclePackageState(it.Pkg.ID, 1)
						if m.filterMode == search.FilterPending {
							return m.rebuildFilterPreserveCursor()
						}
						return m.schedulePreview()
					}
					now := m.nowFn()
					if m.lastClickID == it.Pkg.ID && now.Sub(m.lastClickTime) <= doubleClickWindow {
						m.lastClickID = ""
						m.cyclePackageState(it.Pkg.ID, 1)
						if m.filterMode == search.FilterPending {
							return m.rebuildFilterPreserveCursor()
						}
						return m.schedulePreview()
					}
					m.lastClickID = it.Pkg.ID
					m.lastClickTime = now
					return m.schedulePreview()
				case tea.MouseButtonRight:
					return m.copySelectedName()
				case tea.MouseButtonMiddle:
					m.cyclePackageState(it.Pkg.ID, 1)
					if m.filterMode == search.FilterPending {
						return m.rebuildFilterPreserveCursor()
					}
					return m.schedulePreview()
				}
			}
		}
	}

	return nil
}

func (m Model) inPreviewRegion(x, y int) bool {
	if !m.previewEffectiveOpen() {
		return false
	}
	bodyTop := m.headerRows()
	bodyEnd := bodyTop + m.bodyHeight()
	if y < bodyTop || y >= bodyEnd {
		return false
	}
	if m.isSideSplit() {
		return x > m.listWidth()
	}
	return y > bodyTop+m.listHeight()
}

func (m *Model) activateHit(kind hitKind) tea.Cmd {
	switch kind {
	case hitPM:
		return m.openPMSwitchModal()
	case hitSudo:
		return m.toggleSudo()
	case hitUpdate:
		return m.runMetadataUpdate()
	case hitInfo:
		return m.togglePreview()
	case hitHelp:
		m.modalScroll = 0
		m.modal = modalHelp
	case hitSettings:
		m.modalScroll = 0
		m.modal = modalSettings
	case hitApply:
		return m.openApplyModal()
	case hitQuit:
		return m.requestQuit()
	case hitPreviewClose:
		return m.togglePreview()
	case hitPreviewUp:
		m.scrollPreview(-maxInt(1, m.previewHeight()-2))
	case hitPreviewDown:
		m.scrollPreview(maxInt(1, m.previewHeight()-2))
	case hitFooterStage:
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, 1)
			if m.filterMode == search.FilterPending {
				return m.rebuildFilterPreserveCursor()
			}
			return m.schedulePreview()
		}
	case hitFooterCopy:
		return m.copySelectedName()
	case hitFooterRefresh:
		return m.triggerLoad(true)
	case hitFooterClear:
		return m.clearPending()
	case hitFilterAll:
		return m.setFilterMode(search.FilterAll)
	case hitFilterInstalled:
		return m.setFilterMode(search.FilterInstalled)
	case hitFilterUpgradeable:
		return m.setFilterMode(search.FilterUpgradeable)
	case hitFilterPending:
		return m.setFilterMode(search.FilterPending)
	case hitUpgradeAll:
		return m.selectAllUpgrades()
	case hitSearchBox:
		if !m.searchFirst {
			m.searchFocused = !m.searchFocused
			m.rebuildChrome()
		}
	case hitClearSearch:
		m.query = ""
		return m.rebuildFilterPreserveCursor()
	case hitRemoteSearch:
		return m.triggerRemoteSearch()
	}
	return nil
}

func (m *Model) moveCursor(delta int) {
	if len(m.filtered) == 0 {
		m.cursor = 0
		return
	}
	m.cursor += delta
	m.clampCursor()
}

func (m *Model) setFilterMode(mode search.FilterMode) tea.Cmd {
	if m.filterMode == mode {
		return nil
	}
	m.filterMode = mode
	m.cursor = 0
	m.offset = 0
	m.persistPrefs()
	return m.rebuildFilterPreserveCursor()
}

func (m *Model) toggleSudo() tea.Cmd {
	if !m.backend.SupportsSudo() {
		return m.showToast(m.backend.Name()+": "+m.backend.SudoHint(), false)
	}
	m.sudoOn = !m.sudoOn
	m.sudoPref = m.sudoOn
	m.persistPrefs()
	m.rebuildChrome()
	if m.sudoOn {
		return m.showToast("Sudo enabled", false)
	}
	return m.showToast("Sudo disabled", false)
}

func (m *Model) togglePreview() tea.Cmd {
	m.previewOpen = !m.previewOpen
	m.persistPrefs()
	m.clampCursor()
	m.rebuildChrome()
	if m.previewOpen {
		return m.schedulePreview()
	}
	return nil
}

func (m *Model) selectAllUpgrades() tea.Cmd {
	st := m.states()
	count := 0
	for id := range m.upgradeMap {
		if st[id] != search.StateUpgrade {
			st[id] = search.StateUpgrade
			count++
		}
	}
	m.rebuildChrome()
	if count == 0 {
		if len(m.upgradeMap) == 0 {
			return m.showToast("All packages are up to date", false)
		}
		return m.showToast("All upgrades already selected", false)
	}
	return m.showToast(fmt.Sprintf("Selected %d upgrades", count), false)
}

func (m *Model) clearPending() tea.Cmd {
	st := m.states()
	if len(st) == 0 {
		return nil
	}
	clear(st)
	cmd := m.rebuildFilterPreserveCursor()
	return tea.Batch(cmd, m.showToast("Cleared all pending selections", false))
}

func (m *Model) openPMSwitchModal() tea.Cmd {
	if len(m.allBackends) <= 1 {
		return m.showToast("Only "+m.backend.Name()+" is detected on this system", false)
	}
	m.pmSwitchIdx = 0
	for i, b := range m.allBackends {
		if b.Name() == m.backend.Name() {
			m.pmSwitchIdx = i
			break
		}
	}
	m.modalScroll = 0
	m.modal = modalPMSwitch
	return nil
}

func (m *Model) commitPMSwitch() tea.Cmd {
	m.modal = modalNone
	if m.pmSwitchIdx < 0 || m.pmSwitchIdx >= len(m.allBackends) {
		return nil
	}
	chosen := m.allBackends[m.pmSwitchIdx]
	if chosen.Name() == m.backend.Name() {
		return nil
	}
	m.backend = chosen
	m.pmPref = chosen.Name()
	// sudoPref is the user's choice; it only applies to backends that support sudo.
	m.sudoOn = chosen.SupportsSudo() && (m.sudoPref || m.runner.IsRoot())
	m.items = nil
	m.filtered = nil
	m.installedMap = make(map[string]string)
	m.upgradeMap = make(map[string]string)
	m.cursor = 0
	m.offset = 0
	m.previewPkg = ""
	m.previewText = ""
	m.previewLines = nil
	m.rebuildChrome()
	m.persistPrefs()
	return tea.Batch(m.triggerLoad(false), m.showToast("Switched backend to "+chosen.Name(), false))
}

func (m *Model) openApplyModal() tea.Cmd {
	inst, rem, upgr := m.pendingLists()
	if len(inst)+len(rem)+len(upgr) == 0 {
		return m.showToast("No packages selected — press Space or click [ ] to stage", false)
	}
	var specs []pm.CmdSpec
	if len(rem) > 0 {
		if s, err := m.backend.BuildAction(pm.ActionRemove, rem, m.sudoOn); err == nil {
			specs = append(specs, s...)
		}
	}
	if len(inst) > 0 {
		if s, err := m.backend.BuildAction(pm.ActionInstall, inst, m.sudoOn); err == nil {
			specs = append(specs, s...)
		}
	}
	if len(upgr) > 0 {
		if s, err := m.backend.BuildAction(pm.ActionUpgrade, upgr, m.sudoOn); err == nil {
			specs = append(specs, s...)
		}
	}
	m.confirmInst = inst
	m.confirmRem = rem
	m.confirmUpgr = upgr
	m.confirmSpecs = specs
	m.modalScroll = 0
	m.modal = modalConfirm
	return nil
}

func (m *Model) executePending(foreground bool) tea.Cmd {
	m.modal = modalNone
	specs := m.confirmSpecs
	var parts []string
	if len(m.confirmInst) > 0 {
		parts = append(parts, fmt.Sprintf("+%d install", len(m.confirmInst)))
	}
	if len(m.confirmRem) > 0 {
		parts = append(parts, fmt.Sprintf("-%d remove", len(m.confirmRem)))
	}
	if len(m.confirmUpgr) > 0 {
		parts = append(parts, fmt.Sprintf("↑%d upgrade", len(m.confirmUpgr)))
	}
	label := strings.Join(parts, ", ")
	clear(m.states())
	m.rebuildChrome()

	if foreground {
		return m.launchForeground(label, m.backend.Name(), specs, true, false)
	}
	return m.launchJob(label, m.backend.Name(), specs, true, false)
}

func (m *Model) runMetadataUpdate() tea.Cmd {
	useSudo := m.backend.SupportsSudo()
	specs, err := m.backend.BuildAction(pm.ActionUpdate, nil, useSudo)
	if err != nil {
		return m.showToast(err.Error(), true)
	}
	if len(specs) == 0 {
		return m.triggerLoad(true)
	}
	return m.launchJob("Update "+m.backend.Name()+" metadata", m.backend.Name(), specs, true, true)
}

func (m *Model) runAutoremove() tea.Cmd {
	if !m.backend.SupportsAutoremove() {
		return m.showToast(m.backend.Name()+" does not expose autoremove", false)
	}
	specs, err := m.backend.BuildAction(pm.ActionAutoremove, nil, m.sudoOn)
	if err != nil {
		return m.showToast(err.Error(), true)
	}
	return m.launchJob("Autoremove ("+m.backend.Name()+")", m.backend.Name(), specs, true, false)
}

func (m *Model) requestQuit() tea.Cmd {
	inst, rem, upgr := m.pendingCounts()
	if inst+rem+upgr > 0 {
		m.modal = modalQuit
		return nil
	}
	return tea.Quit
}

func (m *Model) copySelectedName() tea.Cmd {
	it := m.selectedItem()
	if it == nil {
		return nil
	}
	if err := m.copyFn(it.Pkg.ID); err != nil {
		return m.showToast("Copy failed: "+err.Error(), true)
	}
	return m.showToast("Copied: "+it.Pkg.ID, false)
}

func (m *Model) copySelectedCommand() tea.Cmd {
	it := m.selectedItem()
	if it == nil {
		return nil
	}
	act := pm.ActionInstall
	if it.IsUpgr {
		act = pm.ActionUpgrade
	} else if it.IsInst {
		act = pm.ActionRemove
	}
	specs, err := m.backend.BuildAction(act, []string{it.Pkg.ID}, m.sudoOn)
	if err != nil || len(specs) == 0 {
		return m.copySelectedName()
	}
	cmdStr := specs[0].CommandLine()
	if err := m.copyFn(cmdStr); err != nil {
		return m.showToast("Copy failed: "+err.Error(), true)
	}
	return m.showToast("Copied cmd: "+cmdStr, false)
}

func (m *Model) exportInstalledToClipboard() tea.Cmd {
	if len(m.installedMap) == 0 {
		return m.showToast("No installed packages to export", false)
	}
	merged := cache.MergeInstalledIntoCatalog(nil, m.installedMap)
	var lines []string
	for _, p := range merged {
		lines = append(lines, p.ID)
	}
	if err := m.copyFn(strings.Join(lines, "\n") + "\n"); err != nil {
		return m.showToast("Export failed: "+err.Error(), true)
	}
	return m.showToast(fmt.Sprintf("Copied %d installed %s packages to clipboard", len(lines), m.backend.Name()), false)
}

func (m *Model) openLogModal(j *job) {
	m.logJobID = j.id
	m.refreshLogLines(j)
	// Start scrolled near the bottom like `less +G`.
	m.logScroll = maxInt(0, len(m.logLines)-m.logViewportHeight())
	m.modal = modalLog
}

func (m *Model) refreshLogLines(j *job) {
	m.logLines = strings.Split(j.readFullLog(), "\n")
}

func (m Model) logViewportHeight() int {
	chrome := 8
	if m.height < 16 {
		chrome = 6
	}
	return maxInt(1, m.height-chrome)
}

func (m *Model) scrollLog(delta int) {
	maxOff := maxInt(0, len(m.logLines)-m.logViewportHeight())
	m.logScroll = minInt(maxOff, maxInt(0, m.logScroll+delta))
}

func (m *Model) scrollPreview(delta int) {
	if !m.previewEffectiveOpen() || len(m.previewLines) == 0 {
		return
	}
	vis := maxInt(1, m.previewHeight()-1)
	maxOff := maxInt(0, len(m.previewLines)-vis)
	m.previewScroll = minInt(maxOff, maxInt(0, m.previewScroll+delta))
}
