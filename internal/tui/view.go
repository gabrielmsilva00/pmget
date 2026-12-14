package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/gabrielmsilva00/pmget/internal/search"
	"github.com/gabrielmsilva00/pmget/internal/upgrade"
)

// rebuildChrome precomputes header and sub-bar pieces and their X hit-test bounds.
func (m *Model) rebuildChrome() {
	m.buildHeaderBar()
	m.buildSubBar()
}

func (m *Model) buildHeaderBar() {
	var left []uiPiece
	add := func(list *[]uiPiece, text string, hit bool, kind hitKind, active, warn bool) {
		idx := -1
		if hit {
			idx = len(m.headerHits)
			m.headerHits = append(m.headerHits, uiHit{Kind: kind})
		}
		*list = append(*list, uiPiece{text: text, hitIdx: idx, kind: kind, active: active, warn: warn})
	}

	m.headerHits = nil

	verText := "v" + m.version
	verOutdated := m.remoteVersion != "" && upgrade.CompareVersions(m.version, m.remoteVersion) < 0
	if verOutdated {
		verText += " ↑" + m.remoteVersion
	}

	add(&left, " pmget ", false, 0, false, false)
	add(&left, verText, false, 0, !verOutdated, verOutdated)
	add(&left, "  ", false, 0, false, false)

	pmLabel := "[" + m.backend.Name() + "]"
	if len(m.allBackends) > 1 {
		pmLabel = "[▾ " + m.backend.Name() + "]"
	}
	add(&left, pmLabel, true, hitPM, true, false)
	add(&left, "  "+m.osLabel, false, 0, false, false)

	var right []uiPiece
	inst, rem, upgr := m.pendingCounts()
	pendingTotal := inst + rem + upgr
	if pendingTotal > 0 {
		add(&right, fmt.Sprintf(" Apply (%d) ", pendingTotal), true, hitApply, true, false)
		add(&right, " ", false, 0, false, false)
	}
	if m.backend.SupportsSudo() {
		sudoLabel := "[Sudo: OFF]"
		if m.sudoOn {
			sudoLabel = "[Sudo: ON]"
		}
		add(&right, sudoLabel, true, hitSudo, m.sudoOn, !m.sudoOn)
		add(&right, " ", false, 0, false, false)
	}
	add(&right, "[↻ Update]", true, hitUpdate, false, false)
	add(&right, " ", false, 0, false, false)
	infoLabel := "[Info]"
	if m.previewOpen {
		infoLabel = "[Info ●]"
	}
	add(&right, infoLabel, true, hitInfo, m.previewOpen, false)
	add(&right, " ", false, 0, false, false)

	lw := piecesWidth(left)
	rw := piecesWidth(right)
	gap := m.width - lw - rw
	if gap < 1 {
		gap = 1
	}

	parts := make([]uiPiece, 0, len(left)+1+len(right))
	parts = append(parts, left...)
	parts = append(parts, uiPiece{text: strings.Repeat(" ", gap), hitIdx: -1})
	parts = append(parts, right...)

	x := 0
	for i := range parts {
		w := ansi.StringWidth(parts[i].text)
		if parts[i].hitIdx >= 0 {
			m.headerHits[parts[i].hitIdx].StartX = x
			m.headerHits[parts[i].hitIdx].EndX = x + w
		}
		x += w
	}
	m.headerParts = parts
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

	add(" ", false, 0, false, false)
	add(fmt.Sprintf("[All %d]", len(m.items)), true, hitFilterAll, m.filterMode == search.FilterAll, false)
	add(" ", false, 0, false, false)
	add(fmt.Sprintf("[Installed %d]", len(m.installedMap)), true, hitFilterInstalled, m.filterMode == search.FilterInstalled, false)
	add(" ", false, 0, false, false)
	add(fmt.Sprintf("[Upgrades %d]", len(m.upgradeMap)), true, hitFilterUpgradeable, m.filterMode == search.FilterUpgradeable, len(m.upgradeMap) > 0)
	add(" ", false, 0, false, false)
	add(fmt.Sprintf("[Pending %d]", pendingTotal), true, hitFilterPending, m.filterMode == search.FilterPending, pendingTotal > 0)
	add("   ", false, 0, false, false)

	// Search input region
	var searchText string
	if m.searchActive {
		searchText = "/ " + m.query + "█"
	} else if m.query != "" {
		searchText = "/ " + m.query
	} else {
		searchText = "/ search packages..."
	}
	add(searchText, true, hitSearchBox, m.searchActive, false)

	if m.query != "" {
		add(" ", false, 0, false, false)
		add("[×]", true, hitClearSearch, false, true)
	}
	if m.backend.SupportsRemoteSearch() && strings.TrimSpace(m.query) != "" {
		add(" ", false, 0, false, false)
		label := "[Remote ^S]"
		if m.remoteSearching {
			label = "[" + spinnerFrames[m.spinnerIdx] + " Remote]"
		}
		add(label, true, hitRemoteSearch, m.remoteSearching, false)
	}

	// Right-aligned match counter
	countText := fmt.Sprintf(" %d shown ", len(m.filtered))
	used := piecesWidth(parts)
	cw := ansi.StringWidth(countText)
	if used+cw < m.width {
		add(strings.Repeat(" ", m.width-used-cw), false, 0, false, false)
		add(countText, false, 0, false, false)
	}

	x := 0
	for i := range parts {
		w := ansi.StringWidth(parts[i].text)
		if parts[i].hitIdx >= 0 {
			m.subHits[parts[i].hitIdx].StartX = x
			m.subHits[parts[i].hitIdx].EndX = x + w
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

	// 2. Filter tabs & search bar (row 1)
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
			case i == 0:
				b.WriteString(styleBrand.Render(p.text))
			case i == 1 && p.warn:
				b.WriteString(styleVersionOutdate.Render(p.text))
			case i == 1:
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

func (m Model) renderSubBar() string {
	var b strings.Builder
	for _, p := range m.subParts {
		if p.hitIdx < 0 {
			b.WriteString(styleFooterMeta.Render(p.text))
			continue
		}
		isHover := p.hitIdx == m.hoverSub
		switch p.kind {
		case hitSearchBox:
			if p.active {
				b.WriteString(styleSearchActive.Render(p.text))
			} else if isHover {
				b.WriteString(stylePillHover.Render(p.text))
			} else if m.query != "" {
				b.WriteString(styleHeaderText.Render(p.text))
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
	}
	return renderHighlightedLine(b.String(), m.width, subBarBgSeq)
}

func (m Model) renderBody() []string {
	listLines := m.renderList(m.listWidth(), m.listHeight())
	if !m.previewOpen {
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

	// Dynamic column widths based on available list width.
	// Gutter(2) + Badge(4) + Name(nameW) + gap(2) + Version(verW) + gap(2) + Desc(rem)
	nameW := minInt(32, maxInt(16, width*30/100))
	verW := minInt(24, maxInt(12, width*22/100))
	showDesc := width >= 54
	descW := width - (2 + 4 + nameW + 2 + verW + 2)
	if descW < 8 {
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

		verStr := renderVersionCol(it, verW)

		row := gutter + badge + " " + nameStr + "  " + verStr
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

func (m Model) renderPreview(width, height int) []string {
	lines := make([]string, height)
	title := " Package Info"
	if m.previewPkg != "" {
		title = " " + m.previewPkg
	}
	scrollInfo := ""
	contentH := maxInt(1, height-1)
	if len(m.previewLines) > contentH {
		end := minInt(len(m.previewLines), m.previewScroll+contentH)
		scrollInfo = fmt.Sprintf("L%d-%d/%d ", m.previewScroll+1, end, len(m.previewLines))
	}
	titleLeft := stylePreviewTitle.Render(truncatePlain(title, maxInt(4, width-ansi.StringWidth(scrollInfo)-1)))
	gap := maxInt(1, width-ansi.StringWidth(titleLeft)-ansi.StringWidth(scrollInfo))
	lines[0] = renderHighlightedLine(titleLeft+strings.Repeat(" ", gap)+styleFooterMeta.Render(scrollInfo), width, subBarBgSeq)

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
		counts := fmt.Sprintf("  %s %d  %s %d  %s %d  %s %d",
			styleBadgeInstall.Render("[+]"), inst,
			styleBadgeRemove.Render("[-]"), rem,
			styleBadgeUpgrade.Render("[↑]"), upgr,
			styleBadgeUpgr.Render("[^]"), len(m.upgradeMap),
		)
		left := " " + styleFooterMeta.Render(m.backend.Name())
		if it := m.selectedItem(); it != nil {
			status := "available"
			if it.IsUpgr {
				status = fmt.Sprintf("upgrade %s → %s", it.Installed, it.UpgradeTo)
			} else if it.IsInst {
				status = "installed " + it.Installed
			}
			left = " " + styleFooterPath.Render(it.Pkg.ID) + styleFooterMeta.Render("  ["+status+"]")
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

	var hints []string
	if m.searchActive {
		hints = []string{
			hintItem("Type", "Filter"),
			hintItem("↑↓", "Move"),
			hintItem("←→", "Stage"),
			hintItem("Esc", "Done"),
			hintItem("⏎", "Apply"),
		}
		if m.backend.SupportsRemoteSearch() {
			hints = append(hints, hintItem("^S", "Remote"))
		}
	} else {
		hints = []string{
			hintItem("/", "Search"),
			hintItem("󱁐/󰍽²", "Stage"),
			hintItem("⏎", "Apply"),
			hintItem("u", "Upgr All"),
			hintItem("U", "Update"),
			hintItem("v", "Info"),
			hintItem("m", "PM"),
			hintItem("y", "Copy"),
			hintItem("?", "Help"),
			hintItem("q", "Quit"),
		}
	}
	line2 := renderHighlightedLine(" "+strings.Join(hints, "  "), m.width, headerBgSeq)
	return line1 + "\n" + line2
}
