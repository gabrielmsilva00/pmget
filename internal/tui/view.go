package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/gabrielmsilva00/pmget/internal/search"
	"github.com/gabrielmsilva00/pmget/internal/upgrade"
)

// rebuildChrome precomputes header, search bar, and filter tab bar pieces and X bounds.
func (m *Model) rebuildChrome() {
	m.buildHeaderBar()
	m.buildSearchBar()
	m.buildSubBar()
}

func formatCompactCount(n int, ultra bool) string {
	if !ultra || n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	if n >= 10000 {
		return fmt.Sprintf("%dk", n/1000)
	}
	s := fmt.Sprintf("%.1fk", float64(n)/1000.0)
	return strings.TrimSuffix(s, ".0k") + func() string {
		if strings.HasSuffix(s, ".0k") {
			return "k"
		}
		return ""
	}()
}

// tailWindow returns the rightmost runes of s fitting inside maxCols, prefixed
// with "…" when truncated, so live typing cursors always remain visible.
func tailWindow(s string, maxCols int) string {
	if maxCols <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= maxCols {
		return s
	}
	if maxCols == 1 {
		return "…"
	}
	runes := []rune(s)
	budget := maxCols - 1
	w := 0
	start := len(runes)
	for start > 0 {
		rw := ansi.StringWidth(string(runes[start-1]))
		if w+rw > budget {
			break
		}
		w += rw
		start--
	}
	return "…" + string(runes[start:])
}

func (m *Model) buildHeaderBar() {
	m.headerHits = nil
	ultra := m.width < 52
	compact := m.width < 88

	verText := "v" + m.version
	verOutdated := m.remoteVersion != "" && upgrade.CompareVersions(m.version, m.remoteVersion) < 0
	if verOutdated {
		verText += " ↑" + m.remoteVersion
	}

	type hdrItem struct {
		text     string
		hit      bool
		kind     hitKind
		active   bool
		warn     bool
		priority int // higher = kept longer when pruning narrow viewports
		isBrand  bool
		isVer    bool
		isOS     bool
	}

	var leftItems []hdrItem
	if !ultra {
		leftItems = append(leftItems, hdrItem{text: " pmget ", priority: 3, isBrand: true})
	} else if m.width >= 44 {
		leftItems = append(leftItems, hdrItem{text: " pm ", priority: 2, isBrand: true})
	} else {
		leftItems = append(leftItems, hdrItem{text: " ", priority: 9})
	}
	if !compact {
		leftItems = append(leftItems,
			hdrItem{text: verText, active: !verOutdated, warn: verOutdated, priority: 2, isVer: true},
			hdrItem{text: "  ", priority: 2},
		)
	}

	pmLabel := "[" + m.backend.Name() + "]"
	if len(m.allBackends) > 1 {
		pmLabel = "[▾ " + m.backend.Name() + "]"
	}
	leftItems = append(leftItems, hdrItem{text: pmLabel, hit: true, kind: hitPM, active: true, priority: 10})
	if !compact && m.width >= 104 && m.osLabel != "" {
		leftItems = append(leftItems, hdrItem{text: "  " + m.osLabel, priority: 1, isOS: true})
	}

	var rightItems []hdrItem
	inst, rem, upgr := m.pendingCounts()
	pendingTotal := inst + rem + upgr
	if pendingTotal > 0 {
		label := fmt.Sprintf(" Apply (%d) ", pendingTotal)
		if m.width < 42 {
			label = fmt.Sprintf(" ✓%d ", pendingTotal)
		} else if compact {
			label = fmt.Sprintf(" Apply(%d) ", pendingTotal)
		}
		rightItems = append(rightItems, hdrItem{text: label, hit: true, kind: hitApply, active: true, priority: 10})
	}
	if m.backend.SupportsSudo() {
		sudoLabel := "[Sudo: OFF]"
		if ultra {
			sudoLabel = "[S]"
		} else if compact {
			sudoLabel = "[Sudo]"
		} else if m.sudoOn {
			sudoLabel = "[Sudo: ON]"
		}
		rightItems = append(rightItems, hdrItem{text: sudoLabel, hit: true, kind: hitSudo, active: m.sudoOn, warn: !m.sudoOn, priority: 5})
	}
	updLabel := "[↻ Update]"
	if compact {
		updLabel = "[↻]"
	}
	rightItems = append(rightItems, hdrItem{text: updLabel, hit: true, kind: hitUpdate, priority: 6})

	infoLabel := "[Info]"
	if compact {
		infoLabel = "[i]"
		if m.previewOpen {
			infoLabel = "[i●]"
		}
	} else if m.previewOpen {
		infoLabel = "[Info ●]"
	}
	rightItems = append(rightItems, hdrItem{text: infoLabel, hit: true, kind: hitInfo, active: m.previewOpen, priority: 7})
	rightItems = append(rightItems, hdrItem{text: "[⚙]", hit: true, kind: hitSettings, active: m.modal == modalSettings, priority: 5})
	rightItems = append(rightItems, hdrItem{text: "[?]", hit: true, kind: hitHelp, priority: 4})
	rightItems = append(rightItems, hdrItem{text: "[×]", hit: true, kind: hitQuit, priority: 9})

	itemSep := 1
	calcLeftW := func() int {
		w := 0
		for _, it := range leftItems {
			w += ansi.StringWidth(it.text)
		}
		return w
	}
	calcRightW := func() int {
		if len(rightItems) == 0 {
			return 0
		}
		w := 0
		for i, it := range rightItems {
			if i > 0 {
				w += itemSep
			}
			w += ansi.StringWidth(it.text)
		}
		if !ultra {
			w++ // trailing right pad on roomy screens
		}
		return w
	}

	// Prune lowest-priority optional items until everything fits inside m.width.
	for calcLeftW()+1+calcRightW() > m.width {
		bestPri := 10
		bestSide := 0 // 1=left, 2=right
		bestIdx := -1
		for i, it := range leftItems {
			if it.priority < bestPri {
				bestPri = it.priority
				bestSide = 1
				bestIdx = i
			}
		}
		for i, it := range rightItems {
			if it.priority < bestPri {
				bestPri = it.priority
				bestSide = 2
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			break
		}
		if bestSide == 1 {
			leftItems = append(leftItems[:bestIdx], leftItems[bestIdx+1:]...)
		} else {
			rightItems = append(rightItems[:bestIdx], rightItems[bestIdx+1:]...)
		}
	}

	var parts []uiPiece
	addPiece := func(text string, hit bool, kind hitKind, active, warn bool) {
		idx := -1
		if hit {
			idx = len(m.headerHits)
			m.headerHits = append(m.headerHits, uiHit{Kind: kind})
		}
		parts = append(parts, uiPiece{text: text, hitIdx: idx, kind: kind, active: active, warn: warn})
	}

	for _, it := range leftItems {
		addPiece(it.text, it.hit, it.kind, it.active, it.warn)
	}
	lw := calcLeftW()
	rw := calcRightW()
	gap := m.width - lw - rw
	if gap < 1 {
		gap = 1
	}
	addPiece(strings.Repeat(" ", gap), false, 0, false, false)
	for i, it := range rightItems {
		if i > 0 {
			addPiece(" ", false, 0, false, false)
		}
		addPiece(it.text, it.hit, it.kind, it.active, it.warn)
	}
	if !ultra {
		addPiece(" ", false, 0, false, false)
	}

	x := 0
	for i := range parts {
		w := ansi.StringWidth(parts[i].text)
		if parts[i].hitIdx >= 0 {
			startX := x
			endX := minInt(m.width, x+w)
			if startX < m.width && endX > startX {
				m.headerHits[parts[i].hitIdx].StartX = startX
				m.headerHits[parts[i].hitIdx].EndX = endX
			} else {
				m.headerHits[parts[i].hitIdx].StartX = -1
				m.headerHits[parts[i].hitIdx].EndX = -1
			}
		}
		x += w
	}
	m.headerParts = parts
}

func (m *Model) buildSearchBar() {
	m.searchHits = nil
	var parts []uiPiece
	add := func(text string, hit bool, kind hitKind, active, warn bool) {
		idx := -1
		if hit {
			idx = len(m.searchHits)
			m.searchHits = append(m.searchHits, uiHit{Kind: kind})
		}
		parts = append(parts, uiPiece{text: text, hitIdx: idx, kind: kind, active: active, warn: warn})
	}

	hasRemote := m.backend.SupportsRemoteSearch() && strings.TrimSpace(m.query) != ""
	remoteLabel := "[Remote ^S]"
	if m.width < 56 {
		remoteLabel = "[Rem]"
	}
	if m.remoteSearching {
		if m.width < 56 {
			remoteLabel = "[" + spinnerFrames[m.spinnerIdx] + "]"
		} else {
			remoteLabel = "[" + spinnerFrames[m.spinnerIdx] + " Remote]"
		}
	}

	countText := fmt.Sprintf(" %d shown ", len(m.filtered))
	if m.width < 54 {
		countText = fmt.Sprintf(" %s ", formatCompactCount(len(m.filtered), true))
	}
	cw := ansi.StringWidth(countText)

	typingActive := m.searchFirst || m.searchFocused
	cursorStr := ""
	if typingActive {
		cursorStr = "█"
	}

	add(" ", false, 0, false, false)
	if m.query != "" {
		reserved := 1 + 4 // leading space + " [×]"
		if hasRemote {
			reserved += 1 + ansi.StringWidth(remoteLabel)
		}
		availQ := maxInt(4, m.width-reserved-2-ansi.StringWidth(cursorStr))
		visQ := tailWindow(m.query, availQ)
		add("> "+visQ+cursorStr, true, hitSearchBox, true, false)
		add(" ", false, 0, false, false)
		add("[×]", true, hitClearSearch, false, true)
	} else {
		var ph string
		if !typingActive {
			if m.width < 42 {
				ph = "> / Search…"
			} else {
				ph = "> Press / or tap to search…"
			}
		} else {
			ph = "> Type to search packages...█"
			if m.width < 42 {
				ph = "> Search...█"
			} else if m.width < 58 {
				ph = "> Type to search...█"
			}
		}
		ph = truncatePlain(ph, maxInt(6, m.width-2))
		add(ph, true, hitSearchBox, false, false)
	}
	if hasRemote {
		add(" ", false, 0, false, false)
		add(remoteLabel, true, hitRemoteSearch, m.remoteSearching, false)
	}

	used := piecesWidth(parts)
	if used+cw <= m.width {
		if m.width-used-cw > 0 {
			add(strings.Repeat(" ", m.width-used-cw), false, 0, false, false)
		}
		add(countText, false, 0, false, false)
	}

	x := 0
	for i := range parts {
		w := ansi.StringWidth(parts[i].text)
		if parts[i].hitIdx >= 0 {
			startX := x
			endX := minInt(m.width, x+w)
			if startX < m.width && endX > startX {
				m.searchHits[parts[i].hitIdx].StartX = startX
				m.searchHits[parts[i].hitIdx].EndX = endX
			} else {
				m.searchHits[parts[i].hitIdx].StartX = -1
				m.searchHits[parts[i].hitIdx].EndX = -1
			}
		}
		x += w
	}
	m.searchParts = parts
}

func (m *Model) buildSubBar() {
	m.subHits = nil
	var parts []uiPiece
	add := func(text string, hit bool, kind hitKind, active, warn bool) {
		idx := -1
		if hit {
			idx = len(m.subHits)
			m.subHits = append(m.subHits, uiHit{Kind: kind})
		}
		parts = append(parts, uiPiece{text: text, hitIdx: idx, kind: kind, active: active, warn: warn})
	}

	inst, rem, upgr := m.pendingCounts()
	pendingTotal := inst + rem + upgr
	ultra := m.width < 50
	compact := m.width < 72
	tiny := m.width < 34

	if !tiny {
		add(" ", false, 0, false, false)
	}
	sep := " "
	if tiny {
		sep = ""
	}
	switch {
	case ultra:
		add(fmt.Sprintf("[A %s]", formatCompactCount(len(m.items), true)), true, hitFilterAll, m.filterMode == search.FilterAll, false)
		if sep != "" {
			add(sep, false, 0, false, false)
		}
		add(fmt.Sprintf("[I %s]", formatCompactCount(len(m.installedMap), true)), true, hitFilterInstalled, m.filterMode == search.FilterInstalled, false)
		if sep != "" {
			add(sep, false, 0, false, false)
		}
		add(fmt.Sprintf("[U %s]", formatCompactCount(len(m.upgradeMap), true)), true, hitFilterUpgradeable, m.filterMode == search.FilterUpgradeable, len(m.upgradeMap) > 0)
		if sep != "" {
			add(sep, false, 0, false, false)
		}
		add(fmt.Sprintf("[P %s]", formatCompactCount(pendingTotal, true)), true, hitFilterPending, m.filterMode == search.FilterPending, pendingTotal > 0)
	case compact:
		add(fmt.Sprintf("[All %d]", len(m.items)), true, hitFilterAll, m.filterMode == search.FilterAll, false)
		add(" ", false, 0, false, false)
		add(fmt.Sprintf("[Inst %d]", len(m.installedMap)), true, hitFilterInstalled, m.filterMode == search.FilterInstalled, false)
		add(" ", false, 0, false, false)
		add(fmt.Sprintf("[Upgr %d]", len(m.upgradeMap)), true, hitFilterUpgradeable, m.filterMode == search.FilterUpgradeable, len(m.upgradeMap) > 0)
		add(" ", false, 0, false, false)
		add(fmt.Sprintf("[Pend %d]", pendingTotal), true, hitFilterPending, m.filterMode == search.FilterPending, pendingTotal > 0)
	default:
		add(fmt.Sprintf("[All %d]", len(m.items)), true, hitFilterAll, m.filterMode == search.FilterAll, false)
		add(" ", false, 0, false, false)
		add(fmt.Sprintf("[Installed %d]", len(m.installedMap)), true, hitFilterInstalled, m.filterMode == search.FilterInstalled, false)
		add(" ", false, 0, false, false)
		add(fmt.Sprintf("[Upgrades %d]", len(m.upgradeMap)), true, hitFilterUpgradeable, m.filterMode == search.FilterUpgradeable, len(m.upgradeMap) > 0)
		add(" ", false, 0, false, false)
		add(fmt.Sprintf("[Pending %d]", pendingTotal), true, hitFilterPending, m.filterMode == search.FilterPending, pendingTotal > 0)
	}

	if len(m.upgradeMap) > 0 {
		upgrBtn := "[↑ All Upgrades]"
		if ultra {
			upgrBtn = "[↑]"
		} else if compact {
			upgrBtn = "[↑All]"
		}
		used := piecesWidth(parts)
		bw := ansi.StringWidth(upgrBtn) + 1
		if used+1+bw <= m.width {
			add(strings.Repeat(" ", m.width-used-bw), false, 0, false, false)
			add(upgrBtn, true, hitUpgradeAll, false, true)
			add(" ", false, 0, false, false)
		}
	}

	x := 0
	for i := range parts {
		w := ansi.StringWidth(parts[i].text)
		if parts[i].hitIdx >= 0 {
			startX := x
			endX := minInt(m.width, x+w)
			if startX < m.width && endX > startX {
				m.subHits[parts[i].hitIdx].StartX = startX
				m.subHits[parts[i].hitIdx].EndX = endX
			} else {
				m.subHits[parts[i].hitIdx].StartX = -1
				m.subHits[parts[i].hitIdx].EndX = -1
			}
		}
		x += w
	}
	m.subParts = parts
}

func piecesWidth(parts []uiPiece) int {
	w := 0
	for _, p := range parts {
		w += ansi.StringWidth(p.text)
	}
	return w
}

// View renders the full TUI frame.
func (m Model) View() string {
	if m.modal != modalNone {
		return m.renderModalOverlay()
	}

	var b strings.Builder

	// 1. Header bar (row 0)
	b.WriteString(m.renderHeaderBar())
	b.WriteByte('\n')

	// 2. Live search bar (row 1)
	b.WriteString(m.renderSearchBar())
	b.WriteByte('\n')

	// 3. Filter tabs bar (row 2)
	b.WriteString(m.renderSubBar())
	b.WriteByte('\n')

	// 3. Main body (list + optional split preview)
	for _, line := range m.renderBody() {
		b.WriteString(line)
		b.WriteByte('\n')
	}

	// 4. Jobs panel (0..4 rows)
	for _, line := range m.renderJobPanel() {
		b.WriteString(line)
		b.WriteByte('\n')
	}

	// 5. Footer (2 rows)
	b.WriteString(m.renderFooter())
	return b.String()
}

func (m Model) renderHeaderBar() string {
	var b strings.Builder
	for i, p := range m.headerParts {
		if p.hitIdx < 0 {
			switch {
			case i == 0 && strings.TrimSpace(p.text) != "":
				b.WriteString(styleBrand.Render(p.text))
			case i == 1 && p.warn:
				b.WriteString(styleVersionOutdate.Render(p.text))
			case i == 1 && strings.HasPrefix(p.text, "v"):
				b.WriteString(styleVersionOk.Render(p.text))
			case strings.Contains(p.text, m.osLabel) && m.osLabel != "":
				b.WriteString(styleOSLabel.Render(p.text))
			default:
				b.WriteString(styleHeaderText.Render(p.text))
			}
			continue
		}

		isHover := p.hitIdx == m.hoverHit
		switch p.kind {
		case hitPM:
			if isHover {
				b.WriteString(stylePillHover.Render(p.text))
			} else {
				b.WriteString(stylePillPM.Render(p.text))
			}
		case hitApply:
			if isHover {
				b.WriteString(stylePillApplyHv.Render(p.text))
			} else {
				b.WriteString(stylePillApply.Render(p.text))
			}
		case hitSudo:
			if isHover {
				b.WriteString(stylePillHover.Render(p.text))
			} else if p.active {
				b.WriteString(stylePillSudoOn.Render(p.text))
			} else {
				b.WriteString(stylePillSudoOff.Render(p.text))
			}
		case hitQuit:
			if isHover {
				b.WriteString(styleToastError.Render(p.text))
			} else {
				b.WriteString(stylePill.Render(p.text))
			}
		default:
			if isHover {
				b.WriteString(stylePillHover.Render(p.text))
			} else if p.active {
				b.WriteString(stylePillActive.Render(p.text))
			} else {
				b.WriteString(stylePill.Render(p.text))
			}
		}
	}
	return renderHighlightedLine(b.String(), m.width, headerBgSeq)
}

func (m Model) renderSearchBar() string {
	var b strings.Builder
	for _, p := range m.searchParts {
		if p.hitIdx < 0 {
			b.WriteString(styleFooterMeta.Render(p.text))
			continue
		}
		isHover := p.hitIdx == m.hoverSearch
		switch p.kind {
		case hitSearchBox:
			if p.active {
				b.WriteString(styleSearchActive.Render(p.text))
			} else {
				b.WriteString(styleSearchIdle.Render(p.text))
			}
		case hitClearSearch:
			if isHover {
				b.WriteString(styleToastError.Render(p.text))
			} else {
				b.WriteString(styleFooterMeta.Render(p.text))
			}
		default:
			if isHover {
				b.WriteString(stylePillHover.Render(p.text))
			} else if p.active {
				b.WriteString(stylePillActive.Render(p.text))
			} else {
				b.WriteString(stylePill.Render(p.text))
			}
		}
	}
	return renderHighlightedLine(b.String(), m.width, subBarBgSeq)
}

func (m Model) renderSubBar() string {
	var b strings.Builder
	for _, p := range m.subParts {
		if p.hitIdx < 0 {
			b.WriteString(styleFooterMeta.Render(p.text))
			continue
		}
		isHover := p.hitIdx == m.hoverSub
		switch {
		case isHover:
			b.WriteString(stylePillHover.Render(p.text))
		case p.active:
			b.WriteString(stylePillActive.Render(p.text))
		case p.warn:
			b.WriteString(stylePillWarn.Render(p.text))
		default:
			b.WriteString(stylePill.Render(p.text))
		}
	}
	return renderHighlightedLine(b.String(), m.width, headerBgSeq)
}

func (m Model) renderBody() []string {
	listLines := m.renderList(m.listWidth(), m.listHeight())
	if !m.previewEffectiveOpen() {
		return listLines
	}

	prevLines := m.renderPreview(m.previewWidth(), m.previewHeight())

	if m.isSideSplit() {
		bh := m.bodyHeight()
		out := make([]string, bh)
		div := styleDivider.Render("│")
		for i := 0; i < bh; i++ {
			l := padLine("", m.listWidth())
			if i < len(listLines) {
				l = listLines[i]
			}
			r := padLine("", m.previewWidth())
			if i < len(prevLines) {
				r = prevLines[i]
			}
			out[i] = l + div + r
		}
		return out
	}

	// Top/bottom split.
	out := make([]string, 0, m.bodyHeight())
	out = append(out, listLines...)
	out = append(out, styleDivider.Render(strings.Repeat("─", m.width)))
	out = append(out, prevLines...)
	return out
}

func (m Model) renderList(width, height int) []string {
	lines := make([]string, height)

	if m.loading && len(m.items) == 0 {
		msg := fmt.Sprintf("  %s Loading %s packages...", styleJobRunning.Render(spinnerFrames[m.spinnerIdx]), m.backend.Name())
		lines[0] = padLine("", width)
		if height > 1 {
			lines[1] = padLine(msg, width)
		}
		for i := 2; i < height; i++ {
			lines[i] = strings.Repeat(" ", width)
		}
		return lines
	}

	if m.loadErr != "" && len(m.items) == 0 {
		lines[0] = padLine("  "+styleToastError.Render("✗ "+m.loadErr), width)
		if height > 1 {
			lines[1] = padLine("  "+styleMuted.Render("Press r to retry, U to update metadata, or m to switch backend."), width)
		}
		for i := 2; i < height; i++ {
			lines[i] = strings.Repeat(" ", width)
		}
		return lines
	}

	if len(m.filtered) == 0 {
		empty := "  No matching packages."
		if m.backend.SupportsRemoteSearch() && strings.TrimSpace(m.query) != "" {
			empty = fmt.Sprintf("  No local matches for %q — press Ctrl+S for remote %s search.", m.query, m.backend.Name())
		}
		lines[0] = padLine(styleMuted.Render(empty), width)
		for i := 1; i < height; i++ {
			lines[i] = strings.Repeat(" ", width)
		}
		return lines
	}

	// Dynamic column widths based on available list width (mobile-friendly).
	// Row prefix is gutter(2) + badge(3) + space(1) = 6 cols.
	var nameW, verW int
	var showVer, showDesc bool
	switch {
	case width < 36:
		nameW = maxInt(8, width-6)
		showVer = false
		showDesc = false
	case width < 58:
		verW = minInt(12, maxInt(7, (width-8)*34/100))
		nameW = maxInt(10, width-8-verW)
		showVer = verW >= 6
		showDesc = false
	case width < 82:
		nameW = maxInt(16, width*36/100)
		verW = maxInt(14, width*26/100)
		showVer = true
		showDesc = true
	default:
		nameW = minInt(32, maxInt(16, width*30/100))
		verW = minInt(24, maxInt(14, width*22/100))
		showVer = true
		showDesc = true
	}
	descW := width - (6 + nameW + 2 + verW + 2)
	if !showVer || descW < 8 {
		showDesc = false
	}

	states := m.pendingByPM[m.backend.Name()]

	for i := 0; i < height; i++ {
		idx := m.offset + i
		if idx >= len(m.filtered) {
			lines[i] = strings.Repeat(" ", width)
			continue
		}
		it := &m.items[m.filtered[idx]]
		isSelected := idx == m.cursor
		isHover := idx == m.hoverRow && !isSelected

		gutter := "  "
		if isSelected {
			gutter = styleGutterSelected.Render("▎ ")
		}

		badge := renderBadge(it, states[it.Pkg.ID])
		nameStr := padPlain(it.Pkg.ID, nameW)
		if it.IsInst {
			nameStr = stylePkgInstName.Render(nameStr)
		} else {
			nameStr = stylePkgName.Render(nameStr)
		}

		row := gutter + badge + " " + nameStr
		if showVer {
			row += "  " + renderVersionCol(it, verW)
		}
		if showDesc {
			desc := truncatePlain(it.Pkg.Description, descW)
			row += "  " + styleDesc.Render(desc)
		}

		switch {
		case isSelected:
			lines[i] = renderHighlightedLine(row, width, selectedBgSeq)
		case isHover:
			lines[i] = renderHighlightedLine(row, width, hoverBgSeq)
		default:
			lines[i] = padLine(row, width)
		}
	}
	return lines
}

func renderBadge(it *search.Item, st search.State) string {
	switch st {
	case search.StateInstall:
		return styleBadgeInstall.Render("[+]")
	case search.StateRemove:
		return styleBadgeRemove.Render("[-]")
	case search.StateUpgrade:
		return styleBadgeUpgrade.Render("[↑]")
	}
	if it.IsUpgr {
		return styleBadgeUpgr.Render("[^]")
	}
	if it.IsInst {
		return styleBadgeInst.Render("[✓]")
	}
	return styleBadgeAvail.Render("[ ]")
}

func renderVersionCol(it *search.Item, width int) string {
	if it.IsUpgr {
		half := maxInt(4, (width-3)/2)
		oldV := truncatePlain(it.Installed, half)
		newV := truncatePlain(it.UpgradeTo, width-3-ansi.StringWidth(oldV))
		plainLen := ansi.StringWidth(oldV) + 3 + ansi.StringWidth(newV)
		pad := ""
		if plainLen < width {
			pad = strings.Repeat(" ", width-plainLen)
		}
		return styleVerOld.Render(oldV) + styleFooterMeta.Render(" → ") + styleVerNew.Render(newV) + pad
	}
	if it.IsInst {
		return styleVerInst.Render(padPlain(it.Installed, width))
	}
	return styleVerAvail.Render(padPlain(it.Pkg.Version, width))
}

func (m Model) previewOrigin() (x, y int) {
	if m.isSideSplit() {
		return m.listWidth() + 1, m.headerRows()
	}
	return 0, m.headerRows() + m.listHeight() + 1
}

// computePreviewHeader builds the preview pane title bar with clickable touch
// controls ([▲] [▼] when scrollable, and [×] close) in exact screen X coords.
func (m Model) computePreviewHeader(width, height int) (string, []uiHit) {
	originX, _ := m.previewOrigin()
	title := " Package Info"
	if m.previewPkg != "" {
		title = " " + m.previewPkg
	}
	contentH := maxInt(1, height-1)
	scrollable := len(m.previewLines) > contentH

	var rightParts []uiPiece
	var hits []uiHit
	addR := func(text string, hit bool, kind hitKind) {
		idx := -1
		if hit {
			idx = len(hits)
			hits = append(hits, uiHit{Kind: kind})
		}
		rightParts = append(rightParts, uiPiece{text: text, hitIdx: idx, kind: kind})
	}

	if scrollable {
		if width >= 44 {
			end := minInt(len(m.previewLines), m.previewScroll+contentH)
			addR(fmt.Sprintf("L%d-%d/%d ", m.previewScroll+1, end, len(m.previewLines)), false, 0)
		}
		addR("[▲]", true, hitPreviewUp)
		addR(" ", false, 0)
		addR("[▼]", true, hitPreviewDown)
		addR(" ", false, 0)
	}
	addR("[×]", true, hitPreviewClose)
	addR(" ", false, 0)

	rightW := piecesWidth(rightParts)
	titleAvail := maxInt(4, width-rightW-1)
	titlePlain := truncatePlain(title, titleAvail)
	titleW := ansi.StringWidth(titlePlain)
	gap := maxInt(1, width-titleW-rightW)

	// Assign screen X coordinates for right-side preview hits.
	x := originX + titleW + gap
	for _, p := range rightParts {
		pw := ansi.StringWidth(p.text)
		if p.hitIdx >= 0 {
			hits[p.hitIdx].StartX = x
			hits[p.hitIdx].EndX = minInt(originX+width, x+pw)
		}
		x += pw
	}

	var rb strings.Builder
	for _, p := range rightParts {
		if p.hitIdx < 0 {
			rb.WriteString(styleFooterMeta.Render(p.text))
			continue
		}
		if p.hitIdx == m.hoverPrev {
			rb.WriteString(stylePillHover.Render(p.text))
		} else if p.kind == hitPreviewClose {
			rb.WriteString(stylePill.Render(p.text))
		} else {
			rb.WriteString(stylePillActive.Render(p.text))
		}
	}
	line := renderHighlightedLine(stylePreviewTitle.Render(titlePlain)+strings.Repeat(" ", gap)+rb.String(), width, subBarBgSeq)
	return line, hits
}

func (m Model) renderPreview(width, height int) []string {
	lines := make([]string, height)
	contentH := maxInt(1, height-1)
	lines[0], _ = m.computePreviewHeader(width, height)

	if m.previewLoading {
		msg := fmt.Sprintf(" %s Fetching metadata...", styleJobRunning.Render(spinnerFrames[m.spinnerIdx]))
		if height > 1 {
			lines[1] = padLine(msg, width)
		}
		for i := 2; i < height; i++ {
			lines[i] = strings.Repeat(" ", width)
		}
		return lines
	}

	if len(m.previewLines) == 0 {
		if height > 1 {
			lines[1] = padLine(" "+styleMuted.Render("Select a package to inspect details."), width)
		}
		for i := 2; i < height; i++ {
			lines[i] = strings.Repeat(" ", width)
		}
		return lines
	}

	for i := 0; i < contentH; i++ {
		idx := m.previewScroll + i
		if idx >= len(m.previewLines) {
			lines[i+1] = strings.Repeat(" ", width)
			continue
		}
		lines[i+1] = padLine(" "+formatPreviewLine(m.previewLines[idx]), width)
	}
	return lines
}

func formatPreviewLine(line string) string {
	trimmed := strings.TrimRight(line, "\r")
	if k, v, ok := strings.Cut(trimmed, ":"); ok && len(k) > 0 && len(k) <= 28 && !strings.HasPrefix(k, " ") && !strings.Contains(k, "://") {
		return stylePreviewKey.Render(k+":") + stylePreviewVal.Render(v)
	}
	return stylePreviewVal.Render(trimmed)
}

type footerActionItem struct {
	key    string
	label  string
	pill   string
	kind   hitKind
	active bool
	warn   bool
}

// computeFooterBar builds the clickable bottom action/hint bar and its exact X hit bounds.
func (m Model) computeFooterBar() (string, []uiHit) {
	inst, rem, upgr := m.pendingCounts()
	pendingTotal := inst + rem + upgr

	items := make([]footerActionItem, 0, 10)
	if m.backend.SupportsRemoteSearch() && strings.TrimSpace(m.query) != "" {
		items = append(items, footerActionItem{key: "^S", label: "Remote", pill: "[Rem]", kind: hitRemoteSearch, active: m.remoteSearching})
	}
	if !m.searchFirst {
		items = append(items,
			footerActionItem{key: "/", label: "Search", pill: "[/]", kind: hitSearchBox, active: m.searchFocused},
			footerActionItem{key: "󱁐/󰍽²", label: "Stage", pill: "[Stage]", kind: hitFooterStage},
			footerActionItem{key: "⏎", label: "Apply", pill: "[Apply]", kind: hitApply, active: pendingTotal > 0},
			footerActionItem{key: "u", label: "UpgrAll", pill: "[↑All]", kind: hitUpgradeAll, warn: len(m.upgradeMap) > 0},
			footerActionItem{key: "i", label: "Info", pill: "[Info]", kind: hitInfo, active: m.previewOpen},
			footerActionItem{key: "m", label: "PM", pill: "[PM]", kind: hitPM},
			footerActionItem{key: ",", label: "Settings", pill: "[⚙]", kind: hitSettings},
			footerActionItem{key: "q", label: "Quit", pill: "[Quit]", kind: hitQuit},
		)
	} else {
		items = append(items,
			footerActionItem{key: "󱁐/󰍽²", label: "Stage", pill: "[Stage]", kind: hitFooterStage},
			footerActionItem{key: "⏎", label: "Apply", pill: "[Apply]", kind: hitApply, active: pendingTotal > 0},
		)
		if pendingTotal > 0 {
			items = append(items, footerActionItem{key: "^X", label: "Clear", pill: "[Clr]", kind: hitFooterClear, warn: true})
		}
		if len(m.upgradeMap) > 0 {
			items = append(items, footerActionItem{key: "^U", label: "UpgrAll", pill: "[↑All]", kind: hitUpgradeAll, warn: true})
		} else {
			items = append(items, footerActionItem{key: "^U", label: "UpgrAll", pill: "[↑All]", kind: hitUpgradeAll})
		}
		items = append(items,
			footerActionItem{key: "^V", label: "Info", pill: "[Info]", kind: hitInfo, active: m.previewOpen},
			footerActionItem{key: "^P", label: "PM", pill: "[PM]", kind: hitPM},
			footerActionItem{key: "^R", label: "Refresh", pill: "[↻Ref]", kind: hitFooterRefresh},
			footerActionItem{key: "^Y", label: "Copy", pill: "[Copy]", kind: hitFooterCopy},
			footerActionItem{key: "^,", label: "Settings", pill: "[⚙]", kind: hitSettings},
			footerActionItem{key: "Esc", label: "Clear/Quit", pill: "[Quit]", kind: hitQuit},
		)
	}

	// Narrow/mobile screens use compact tappable pills; desktop/tablet uses clickable shortcut hints.
	touchPills := m.width < 60
	sep := "  "
	if touchPills {
		sep = " "
	}

	var b strings.Builder
	var hits []uiHit
	b.WriteByte(' ')
	x := 1

	for _, it := range items {
		var plainW int
		if touchPills {
			plainW = ansi.StringWidth(it.pill)
		} else {
			plainW = ansi.StringWidth(it.key) + 1 + ansi.StringWidth(it.label)
		}
		sepW := 0
		if len(hits) > 0 {
			sepW = len(sep)
		}
		if x+sepW+plainW > m.width {
			break
		}
		if sepW > 0 {
			b.WriteString(sep)
			x += sepW
		}
		idx := len(hits)
		hits = append(hits, uiHit{Kind: it.kind, StartX: x, EndX: x + plainW})
		isHover := idx == m.hoverFooter
		if touchPills {
			switch {
			case isHover:
				b.WriteString(stylePillHover.Render(it.pill))
			case it.active:
				b.WriteString(stylePillActive.Render(it.pill))
			case it.warn:
				b.WriteString(stylePillWarn.Render(it.pill))
			default:
				b.WriteString(stylePill.Render(it.pill))
			}
		} else {
			if isHover {
				b.WriteString(stylePillHover.Render(it.key + " " + it.label))
			} else {
				b.WriteString(hintItem(it.key, it.label))
			}
		}
		x += plainW
	}
	return renderHighlightedLine(b.String(), m.width, headerBgSeq), hits
}

func (m Model) renderFooter() string {
	var line1 string
	if m.toastText != "" {
		if m.toastIsErr {
			line1 = styleToastError.Render(" ✗ " + truncatePlain(m.toastText, maxInt(1, m.width-3)))
		} else {
			line1 = styleToastSuccess.Render(" ✓ " + truncatePlain(m.toastText, maxInt(1, m.width-3)))
		}
	} else if m.loadErr != "" && len(m.items) > 0 {
		line1 = styleToastError.Render(" ✗ " + truncatePlain(m.loadErr, maxInt(1, m.width-3)))
	} else {
		inst, rem, upgr := m.pendingCounts()
		var counts string
		if m.width >= 58 {
			counts = fmt.Sprintf("  %s %d  %s %d  %s %d  %s %d",
				styleBadgeInstall.Render("[+]"), inst,
				styleBadgeRemove.Render("[-]"), rem,
				styleBadgeUpgrade.Render("[↑]"), upgr,
				styleBadgeUpgr.Render("[^]"), len(m.upgradeMap),
			)
		} else {
			counts = fmt.Sprintf(" %s%d %s%d %s%d",
				styleBadgeInstall.Render("+"), inst,
				styleBadgeRemove.Render("-"), rem,
				styleBadgeUpgrade.Render("↑"), upgr,
			)
		}
		left := " " + styleFooterMeta.Render(m.backend.Name())
		if it := m.selectedItem(); it != nil {
			status := "avail"
			if m.width >= 58 {
				status = "available"
			}
			if it.IsUpgr {
				if m.width >= 58 {
					status = fmt.Sprintf("upgrade %s → %s", it.Installed, it.UpgradeTo)
				} else {
					status = "↑" + it.UpgradeTo
				}
			} else if it.IsInst {
				if m.width >= 58 {
					status = "installed " + it.Installed
				} else {
					status = it.Installed
				}
			}
			left = " " + styleFooterPath.Render(it.Pkg.ID) + styleFooterMeta.Render(" ["+status+"]")
		}
		cw := ansi.StringWidth(counts)
		avail := m.width - cw - 1
		if avail > 10 {
			left = padLine(left, avail)
			line1 = left + counts
		} else {
			line1 = padLine(left, m.width)
		}
	}
	line1 = padLine(line1, m.width)

	if m.footerRows() < 2 {
		return line1
	}

	line2, _ := m.computeFooterBar()
	return line1 + "\n" + line2
}
