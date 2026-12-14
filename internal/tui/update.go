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
		m.width = maxInt(40, msg.Width)
		m.height = maxInt(12, msg.Height)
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

func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	if msg.Type == tea.KeyCtrlC {
		return tea.Quit
	}

	// Modal keyboard handling takes precedence.
	if m.modal != modalNone {
		return m.handleModalKey(msg)
	}

	// Shared shortcuts that work in BOTH Search Mode and Normal Mode.
	switch msg.String() {
	case "tab":
		return m.toggleSudo()
	case "ctrl+v", "alt+v":
		return m.togglePreview()
	case "ctrl+u", "alt+u":
		return m.selectAllUpgrades()
	case "ctrl+r":
		return m.triggerLoad(true)
	case "ctrl+p":
		return m.openPMSwitchModal()
	case "ctrl+t", "alt+t":
		m.cursor = 0
		m.clampCursor()
		return m.schedulePreview()
	case "ctrl+b", "alt+b":
		m.cursor = maxInt(0, len(m.filtered)-1)
		m.clampCursor()
		return m.schedulePreview()
	case "ctrl+s":
		if m.backend.SupportsRemoteSearch() && strings.TrimSpace(m.query) != "" {
			return m.triggerRemoteSearch()
		}
	}

	if m.searchActive {
		return m.handleSearchKey(msg)
	}

	// Normal mode keys (100% consistent with nv v2).
	switch msg.String() {
	case "q":
		return m.requestQuit()
	case "esc":
		if m.query != "" {
			m.query = ""
			return m.rebuildFilterPreserveCursor()
		}
		return m.requestQuit()
	case "/":
		m.searchActive = true
		m.rebuildChrome()
		return nil
	case "?":
		m.modal = modalHelp
		return nil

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

	case " ", "right":
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, 1)
			if m.filterMode == search.FilterPending {
				return m.rebuildFilterPreserveCursor()
			}
		}
	case "left":
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, -1)
			if m.filterMode == search.FilterPending {
				return m.rebuildFilterPreserveCursor()
			}
		}
	case "enter":
		return m.openApplyModal()

	case "1":
		return m.setFilterMode(search.FilterAll)
	case "2":
		return m.setFilterMode(search.FilterInstalled)
	case "3":
		return m.setFilterMode(search.FilterUpgradeable)
	case "4":
		return m.setFilterMode(search.FilterPending)

	case "v":
		return m.togglePreview()
	case "u":
		return m.selectAllUpgrades()
	case "U":
		return m.runMetadataUpdate()
	case "r":
		return m.triggerLoad(true)
	case "m":
		return m.openPMSwitchModal()
	case "a":
		return m.runAutoremove()
	case "x":
		return m.clearPending()
	case "y", "c":
		return m.copySelectedName()
	case "Y", "C":
		return m.copySelectedCommand()
	case "e":
		return m.exportInstalledToClipboard()
	case "L":
		if len(m.jobs) > 0 {
			m.openLogModal(m.jobs[0])
		}
	case "[":
		m.scrollPreview(-3)
	case "]":
		m.scrollPreview(3)
	}
	return nil
}

func (m *Model) handleSearchKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.searchActive = false
		m.rebuildChrome()
		return nil
	case tea.KeyEnter:
		if inst, rem, upgr := m.pendingCounts(); inst+rem+upgr > 0 {
			m.searchActive = false
			m.rebuildChrome()
			return m.openApplyModal()
		}
		m.searchActive = false
		m.rebuildChrome()
		return nil
	case tea.KeyUp:
		m.moveCursor(-1)
		return m.schedulePreview()
	case tea.KeyDown:
		m.moveCursor(1)
		return m.schedulePreview()
	case tea.KeyPgUp:
		m.moveCursor(-m.listHeight())
		return m.schedulePreview()
	case tea.KeyPgDown:
		m.moveCursor(m.listHeight())
		return m.schedulePreview()
	case tea.KeyRight:
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, 1)
		}
		return nil
	case tea.KeyLeft:
		if it := m.selectedItem(); it != nil {
			m.cyclePackageState(it.Pkg.ID, -1)
		}
		return nil
	case tea.KeyBackspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
			return m.rebuildFilterPreserveCursor()
		}
		return nil
	case tea.KeyCtrlU:
		m.query = ""
		return m.rebuildFilterPreserveCursor()
	case tea.KeySpace:
		m.query += " "
		return m.rebuildFilterPreserveCursor()
	case tea.KeyRunes:
		m.query += string(msg.Runes)
		return m.rebuildFilterPreserveCursor()
	}
	return nil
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
		}
	case modalQuit:
		switch msg.String() {
		case "esc", "n", " ":
			m.modal = modalNone
		case "enter", "y", "q":
			return tea.Quit
		}
	case modalPMSwitch:
		switch msg.String() {
		case "esc", "q":
			m.modal = modalNone
		case "up", "k":
			if m.pmSwitchIdx > 0 {
				m.pmSwitchIdx--
			}
		case "down", "j":
			if m.pmSwitchIdx < len(m.allBackends)-1 {
				m.pmSwitchIdx++
			}
		case "enter":
			return m.commitPMSwitch()
		}
	case modalLog:
		switch msg.String() {
		case "esc", "q":
			m.modal = modalNone
		case "up", "k":
			m.scrollLog(-1)
		case "down", "j":
			m.scrollLog(1)
		case "pgup":
			m.scrollLog(-12)
		case "pgdown":
			m.scrollLog(12)
		case "g", "home":
			m.logScroll = 0
		case "G", "end":
			m.logScroll = maxInt(0, len(m.logLines)-1)
		case "y", "c":
			if err := m.copyFn(strings.Join(m.logLines, "\n")); err != nil {
				return m.showToast("Copy failed: "+err.Error(), true)
			}
			return m.showToast("Copied full job log", false)
		}
	case modalHelp:
		switch msg.String() {
		case "esc", "q", "?", "enter", " ":
			m.closeModal()
		}
	}
	return nil
}

func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.modal != modalNone {
		return m.handleModalMouse(msg)
	}

	// Track hover highlights across header, subbar, list, and jobs panel.
	m.hoverHit = -1
	m.hoverSub = -1
	m.hoverRow = -1
	m.hoverJobLine = -1

	if msg.Y == 0 {
		for i, h := range m.headerHits {
			if msg.X >= h.StartX && msg.X < h.EndX {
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
		for i, h := range m.subHits {
			if msg.X >= h.StartX && msg.X < h.EndX {
				m.hoverSub = i
				break
			}
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.hoverSub >= 0 {
			return m.activateHit(m.subHits[m.hoverSub].Kind)
		}
		return nil
	}

	// Jobs panel region.
	jobTop := m.jobPanelTop()
	jobLines := m.jobPanelLines()
	if jobLines > 0 && msg.Y >= jobTop && msg.Y < jobTop+jobLines {
		line := msg.Y - jobTop
		if line < m.visibleJobCount() {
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
			vis := m.visibleJobCount()
			if line < vis {
				idx := m.jobOffset + line
				if msg.Button == tea.MouseButtonLeft {
					m.openLogModal(m.jobs[idx])
					return nil
				}
				if msg.Button == tea.MouseButtonRight {
					return m.killOrDismissJob(idx)
				}
			} else if line == vis && len(m.jobs) > maxVisibleJobs && msg.Button == tea.MouseButtonLeft {
				if m.jobOffset+maxVisibleJobs >= len(m.jobs) {
					m.jobOffset = 0
				} else {
					m.scrollJobs(maxVisibleJobs)
				}
			}
		}
		return nil
	}

	// Check if mouse is inside preview pane.
	if m.inPreviewRegion(msg.X, msg.Y) {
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
					// Clicking directly on status badge columns [2..6] toggles immediately.
					if msg.X >= 2 && msg.X <= 6 {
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
	if !m.previewOpen {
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
	case hitApply:
		return m.openApplyModal()
	case hitFilterAll:
		return m.setFilterMode(search.FilterAll)
	case hitFilterInstalled:
		return m.setFilterMode(search.FilterInstalled)
	case hitFilterUpgradeable:
		return m.setFilterMode(search.FilterUpgradeable)
	case hitFilterPending:
		return m.setFilterMode(search.FilterPending)
	case hitSearchBox:
		m.searchActive = true
		m.rebuildChrome()
	case hitClearSearch:
		m.query = ""
		m.searchActive = false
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
	return maxInt(6, m.height-10)
}

func (m *Model) scrollLog(delta int) {
	maxOff := maxInt(0, len(m.logLines)-m.logViewportHeight())
	m.logScroll = minInt(maxOff, maxInt(0, m.logScroll+delta))
}

func (m *Model) scrollPreview(delta int) {
	if !m.previewOpen || len(m.previewLines) == 0 {
		return
	}
	vis := maxInt(1, m.previewHeight()-2)
	maxOff := maxInt(0, len(m.previewLines)-vis)
	m.previewScroll = minInt(maxOff, maxInt(0, m.previewScroll+delta))
}
