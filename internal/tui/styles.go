package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	// Dracula-inspired ANSI background sequences matching nv v2.
	headerBgSeq   = "\x1b[48;2;40;42;54m" // #282A36
	selectedBgSeq = "\x1b[48;2;68;71;90m" // #44475A
	hoverBgSeq    = "\x1b[48;2;49;51;66m" // #313342
	subBarBgSeq   = "\x1b[48;2;33;34;44m" // #21222C
)

func init() {
	// Dracula palette uses explicit colors; skip termenv OSC 11 background query
	// so late terminal responses can never leak into Search-First input.
	lipgloss.SetHasDarkBackground(true)
}

var (
	styleBrand          = lipgloss.NewStyle().Foreground(lipgloss.Color("#BD93F9")).Bold(true)
	styleVersionOk      = lipgloss.NewStyle().Foreground(lipgloss.Color("#50FA7B"))
	styleVersionOutdate = lipgloss.NewStyle().Foreground(lipgloss.Color("#F1FA8C")).Bold(true)
	styleOSLabel        = lipgloss.NewStyle().Foreground(lipgloss.Color("#6272A4"))

	styleHeaderText  = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2"))
	stylePill        = lipgloss.NewStyle().Foreground(lipgloss.Color("#BFBFBF"))
	stylePillActive  = lipgloss.NewStyle().Foreground(lipgloss.Color("#50FA7B")).Bold(true)
	stylePillHover   = lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD")).Underline(true)
	stylePillPM      = lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD")).Bold(true)
	stylePillSudoOn  = lipgloss.NewStyle().Foreground(lipgloss.Color("#50FA7B")).Bold(true)
	stylePillSudoOff = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5555"))
	stylePillWarn    = lipgloss.NewStyle().Foreground(lipgloss.Color("#F1FA8C")).Bold(true)
	stylePillApply   = lipgloss.NewStyle().Foreground(lipgloss.Color("#282A36")).Background(lipgloss.Color("#50FA7B")).Bold(true)
	stylePillApplyHv = lipgloss.NewStyle().Foreground(lipgloss.Color("#282A36")).Background(lipgloss.Color("#8BE9FD")).Bold(true)

	styleGutterSelected = lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD")).Bold(true)
	styleBadgeAvail     = lipgloss.NewStyle().Foreground(lipgloss.Color("#6272A4"))
	styleBadgeInst      = lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD")).Bold(true)
	styleBadgeUpgr      = lipgloss.NewStyle().Foreground(lipgloss.Color("#F1FA8C")).Bold(true)
	styleBadgeInstall   = lipgloss.NewStyle().Foreground(lipgloss.Color("#50FA7B")).Bold(true)
	styleBadgeRemove    = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5555")).Bold(true)
	styleBadgeUpgrade   = lipgloss.NewStyle().Foreground(lipgloss.Color("#BD93F9")).Bold(true)

	stylePkgName     = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2"))
	stylePkgInstName = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2")).Bold(true)
	styleVerAvail    = lipgloss.NewStyle().Foreground(lipgloss.Color("#6272A4"))
	styleVerInst     = lipgloss.NewStyle().Foreground(lipgloss.Color("#A9AEC9"))
	styleVerOld      = lipgloss.NewStyle().Foreground(lipgloss.Color("#F1FA8C"))
	styleVerNew      = lipgloss.NewStyle().Foreground(lipgloss.Color("#50FA7B")).Bold(true)
	styleDesc        = lipgloss.NewStyle().Foreground(lipgloss.Color("#A9AEC9"))
	styleMuted       = lipgloss.NewStyle().Foreground(lipgloss.Color("#6272A4")).Italic(true)
	styleDivider     = lipgloss.NewStyle().Foreground(lipgloss.Color("#44475A"))

	styleSearchActive = lipgloss.NewStyle().Foreground(lipgloss.Color("#F1FA8C")).Bold(true)
	styleSearchIdle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#A9AEC9"))

	stylePreviewTitle = lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD")).Bold(true)
	stylePreviewKey   = lipgloss.NewStyle().Foreground(lipgloss.Color("#BD93F9")).Bold(true)
	stylePreviewVal   = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2"))

	styleJobRunning   = lipgloss.NewStyle().Foreground(lipgloss.Color("#F1FA8C")).Bold(true)
	styleFooterPath   = lipgloss.NewStyle().Foreground(lipgloss.Color("#F8F8F2"))
	styleFooterMeta   = lipgloss.NewStyle().Foreground(lipgloss.Color("#6272A4"))
	styleToastSuccess = lipgloss.NewStyle().Foreground(lipgloss.Color("#50FA7B")).Bold(true)
	styleToastError   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5555")).Bold(true)
	styleHintBar      = lipgloss.NewStyle().Foreground(lipgloss.Color("#A9AEC9"))
	styleHintKey      = lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD")).Bold(true)
	styleModalTitle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#8BE9FD")).Bold(true)
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func hintItem(key, desc string) string {
	return styleHintKey.Render(key) + " " + styleHintBar.Render(desc)
}

// renderHighlightedLine applies bgSeq across the entire row width while
// preserving inline ANSI foreground sequences across resets.
func renderHighlightedLine(content string, width int, bgSeq string) string {
	if width <= 0 {
		return content
	}
	w := ansi.StringWidth(content)
	if w > width {
		content = ansi.Truncate(content, width, "…")
		w = ansi.StringWidth(content)
	}
	replaced := strings.ReplaceAll(content, "\x1b[0m", "\x1b[0m"+bgSeq)
	replaced = strings.ReplaceAll(replaced, "\x1b[m", "\x1b[m"+bgSeq)
	replaced = strings.ReplaceAll(replaced, "\x1b[39;49m", "\x1b[39;49m"+bgSeq)

	pad := ""
	if w < width {
		pad = strings.Repeat(" ", width-w)
	}
	return bgSeq + replaced + pad + "\x1b[0m"
}

func padLine(s string, width int) string {
	if width <= 0 {
		return s
	}
	if ansi.StringWidth(s) > width {
		s = ansi.Truncate(s, width, "…")
	}
	if w := ansi.StringWidth(s); w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

func truncatePlain(s string, maxCols int) string {
	if maxCols <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= maxCols {
		return s
	}
	if maxCols == 1 {
		return "…"
	}
	return ansi.Truncate(s, maxCols, "…")
}

func padPlain(s string, width int) string {
	s = truncatePlain(s, width)
	if w := ansi.StringWidth(s); w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
