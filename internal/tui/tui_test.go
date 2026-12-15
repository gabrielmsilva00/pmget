package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gabrielmsilva00/pmget/internal/config"
	"github.com/gabrielmsilva00/pmget/internal/pm"
	"github.com/gabrielmsilva00/pmget/internal/search"
)

type fakeBackend struct {
	name      string
	sudo      bool
	remote    bool
	catalog   []pm.Package
	installed map[string]string
	upgr      map[string]string
	infoCalls int
}

func (f *fakeBackend) Name() string               { return f.name }
func (f *fakeBackend) SupportsSudo() bool         { return f.sudo }
func (f *fakeBackend) SudoHint() string           { return "managed" }
func (f *fakeBackend) SupportsAutoremove() bool   { return true }
func (f *fakeBackend) SupportsRemoteSearch() bool { return f.remote }
func (f *fakeBackend) FetchCatalog(context.Context) ([]pm.Package, error) {
	return f.catalog, nil
}
func (f *fakeBackend) FetchInstalled(context.Context) (map[string]string, error) {
	return f.installed, nil
}
func (f *fakeBackend) FetchUpgradeable(context.Context) (map[string]string, error) {
	return f.upgr, nil
}
func (f *fakeBackend) FetchInfo(_ context.Context, pkgID string) (string, error) {
	f.infoCalls++
	return "Package: " + pkgID + "\nDescription: detailed info for " + pkgID, nil
}
func (f *fakeBackend) SearchRemote(_ context.Context, query string) ([]pm.Package, error) {
	return []pm.Package{{ID: "remote-" + query, Version: "1.0", Description: "from remote"}}, nil
}
func (f *fakeBackend) BuildAction(action pm.Action, pkgs []string, useSudo bool) ([]pm.CmdSpec, error) {
	prog := f.name
	args := append([]string{string(action)}, pkgs...)
	if useSudo && f.sudo {
		args = append([]string{prog}, args...)
		prog = "sudo"
	}
	return []pm.CmdSpec{{Program: prog, Args: args}}, nil
}

func makeTestModel() (Model, *fakeBackend, *fakeBackend, *string) {
	b1 := &fakeBackend{
		name: "apt",
		sudo: true,
		catalog: []pm.Package{
			{ID: "curl", Version: "8.5", Description: "URL transfer tool"},
			{ID: "ripgrep", Version: "14.1", Description: "fast recursive search"},
			{ID: "vim", Version: "9.1", Description: "text editor"},
		},
		installed: map[string]string{"curl": "8.4", "vim": "9.1"},
		upgr:      map[string]string{"curl": "8.5"},
	}
	b2 := &fakeBackend{
		name:   "flatpak",
		sudo:   false,
		remote: true,
		catalog: []pm.Package{
			{ID: "com.spotify.Client", Version: "1.2", Description: "Spotify"},
		},
		installed: map[string]string{"com.spotify.Client": "1.2"},
		upgr:      map[string]string{},
	}
	m := NewModel(Options{
		Version:     "2.0.0",
		OSLabel:     "Linux",
		Backend:     b1,
		AllBackends: []pm.Backend{b1, b2},
	})
	copied := ""
	m.copyFn = func(s string) error { copied = s; return nil }
	m.nowFn = func() time.Time { return time.Unix(1_700_000_000, 0) }
	m.privEnvFn = func() pm.PrivEnv { return pm.PrivEnv{HasSudo: true, SudoCached: true} }

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = updated.(Model)
	updated, _ = m.Update(dataLoadedMsg{
		gen:         m.loadGen,
		pmName:      "apt",
		catalog:     b1.catalog,
		installed:   b1.installed,
		upgradeable: b1.upgr,
	})
	return updated.(Model), b1, b2, &copied
}

func TestSearchStagingAndConfirmModal(t *testing.T) {
	m, _, _, copied := makeTestModel()
	if len(m.filtered) != 3 {
		t.Fatalf("expected 3 items, got %d", len(m.filtered))
	}

	// Regression: typing "java" directly filters without triggering autoremove ('a') or toggling info ('v').
	for _, r := range "java" {
		u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = u.(Model)
	}
	if m.query != "java" || !m.previewOpen || len(m.jobs) != 0 {
		t.Fatalf("typing 'java' must only search: query=%q preview=%v jobs=%d", m.query, m.previewOpen, len(m.jobs))
	}
	// Esc clears non-empty query without quitting.
	u, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = u.(Model)
	if m.query != "" || m.modal != modalNone {
		t.Fatalf("Esc should clear query, got query=%q modal=%v", m.query, m.modal)
	}

	// Type "ripgrep" directly (no '/' required!) and stage with Space.
	for _, r := range "ripgrep" {
		u, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = u.(Model)
	}
	if len(m.filtered) != 1 || m.selectedItem().Pkg.ID != "ripgrep" {
		t.Fatalf("expected ripgrep match, got %d", len(m.filtered))
	}
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = u.(Model)
	inst, rem, upgr := m.pendingCounts()
	if inst != 1 || rem != 0 || upgr != 0 {
		t.Fatalf("expected +1 install, got +%d -%d ↑%d", inst, rem, upgr)
	}

	// Copy name via Ctrl+Y
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlY})
	m = u.(Model)
	if *copied != "ripgrep" {
		t.Fatalf("expected copied ripgrep, got %q", *copied)
	}

	// Select all upgrades via Ctrl+U
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	m = u.(Model)
	inst, _, upgr = m.pendingCounts()
	if inst != 1 || upgr != 1 {
		t.Fatalf("expected +1 install and ↑1 upgrade, got +%d ↑%d", inst, upgr)
	}

	// Toggle sudo via Tab
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = u.(Model)
	if !m.sudoOn {
		t.Fatal("expected sudoOn after Tab")
	}

	// Enter opens Confirm modal
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = u.(Model)
	if m.modal != modalConfirm {
		t.Fatalf("expected modalConfirm, got %v", m.modal)
	}
	if view := m.View(); !strings.Contains(view, "Confirm Pending Changes") || !strings.Contains(view, "sudo apt") {
		t.Fatalf("confirm modal missing expected text:\n%s", view)
	}

	// Esc closes confirm modal; Esc clears query; next Esc opens Quit guard modal because pending > 0
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = u.(Model)
	if m.modal != modalQuit {
		t.Fatalf("expected modalQuit guard, got %v", m.modal)
	}
}

func TestMouseInteractionsAndPMSwitch(t *testing.T) {
	m, _, _, copied := makeTestModel()

	// Click status badge on first row (row Y=3, X=3) to cycle curl (upgradeable -> StateUpgrade)
	u, _ := m.Update(tea.MouseMsg{X: 3, Y: 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = u.(Model)
	if m.states()["curl"] != search.StateUpgrade {
		t.Fatalf("clicking badge should stage upgrade for curl, got %v", m.states()["curl"])
	}

	// Right-click on row Y=3 copies package name
	u, _ = m.Update(tea.MouseMsg{X: 15, Y: 3, Button: tea.MouseButtonRight, Action: tea.MouseActionPress})
	m = u.(Model)
	if *copied != "curl" {
		t.Fatalf("right-click should copy curl, got %q", *copied)
	}

	// Click [Installed] tab in filter bar (row Y=2)
	var instX int
	for _, h := range m.subHits {
		if h.Kind == hitFilterInstalled {
			instX = h.StartX + 1
			break
		}
	}
	u, _ = m.Update(tea.MouseMsg{X: instX, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = u.(Model)
	if m.filterMode != search.FilterInstalled || len(m.filtered) != 2 {
		t.Fatalf("clicking Installed pill failed: mode=%v len=%d", m.filterMode, len(m.filtered))
	}

	// Switch PM via Ctrl+P -> down -> Enter
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = u.(Model)
	if m.modal != modalPMSwitch {
		t.Fatalf("expected modalPMSwitch, got %v", m.modal)
	}
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = u.(Model)
	if m.backend.Name() != "flatpak" {
		t.Fatalf("expected backend switched to flatpak, got %s", m.backend.Name())
	}
	// Pending map for apt is still preserved
	if m.pendingByPM["apt"]["curl"] != search.StateUpgrade {
		t.Fatal("apt pending state should be preserved across PM switches")
	}
}

func TestFooterDuringCatalogFailureAndRecovery(t *testing.T) {
	m, b, _, _ := makeTestModel()
	msg := dataLoadedMsg{
		gen:        m.loadGen,
		pmName:     b.Name(),
		catalog:    []pm.Package{{ID: "curl"}, {ID: "vim"}},
		installed:  b.installed,
		catalogErr: errors.New("package search failed"),
	}
	updated, _ := m.Update(msg)
	m = updated.(Model)
	footer := m.renderFooter()
	if len(m.filtered) != 2 || !strings.Contains(footer, "Catalog unavailable") || !strings.Contains(footer, "󱁐/󰍽²") {
		t.Fatalf("expected installed list, catalog warning and nerd-font stage icon, got %d items and %q", len(m.filtered), footer)
	}
	msg.catalog, msg.catalogErr = b.catalog, nil
	updated, _ = m.Update(msg)
	m = updated.(Model)
	if len(m.filtered) != 3 || strings.Contains(m.renderFooter(), "Catalog unavailable") {
		t.Fatal("reloading the full catalog should clear the warning")
	}
}

func TestResponsiveSplitAndPreviewCache(t *testing.T) {
	m, b1, _, _ := makeTestModel()
	if !m.isSideSplit() {
		t.Fatal("expected side-by-side split at width 120")
	}
	view := m.View()
	if !strings.Contains(view, "│") || !strings.Contains(view, "curl") {
		t.Fatalf("side-split view missing divider or package:\n%s", view)
	}

	// Simulate preview debounce + load
	u, cmd := m.Update(previewDebounceMsg{gen: m.previewGen, pkgID: "curl"})
	m = u.(Model)
	if cmd == nil {
		t.Fatal("expected preview fetch cmd")
	}
	msg := cmd()
	u, _ = m.Update(msg)
	m = u.(Model)
	if b1.infoCalls != 1 || !strings.Contains(m.previewText, "detailed info for curl") {
		t.Fatalf("preview load failed: calls=%d text=%q", b1.infoCalls, m.previewText)
	}

	// Narrow terminal switches to top/bottom split
	u, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = u.(Model)
	if m.isSideSplit() {
		t.Fatal("expected top/bottom split at width 80")
	}
	if !strings.Contains(m.View(), "────────") {
		t.Fatal("expected horizontal divider in narrow split")
	}
}

func TestZeroPasswordHybridElevation(t *testing.T) {
	m, _, _, _ := makeTestModel()
	m.privEnvFn = func() pm.PrivEnv {
		return pm.PrivEnv{HasSudo: true, HasPkexec: true, HasGUI: true, SudoCached: false}
	}

	// Confirm modal shows native pkexec elevation method and allows cycling Auth preference via 'a' or button.
	u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = u.(Model)
	if m.modal != modalConfirm {
		t.Fatalf("expected modalConfirm, got %v", m.modal)
	}
	if !strings.Contains(m.View(), "pkexec (native system dialog)") {
		t.Fatalf("confirm modal should show pkexec native dialog:\n%s", m.View())
	}
	// Cycle auth auto -> pkexec -> sudo.
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	m = u.(Model)
	if m.authPref != pm.AuthSudo || !strings.Contains(m.View(), "sudo (TTY prompt)") {
		t.Fatalf("expected sudo preference in confirm modal, got pref=%v", m.authPref)
	}

	// SUDO_ASKPASS path invokes sudoAskpassFn without leaving TUI.
	askpassCalled := false
	m.authPref = pm.AuthAuto
	m.privEnvFn = func() pm.PrivEnv {
		return pm.PrivEnv{HasSudo: true, HasAskpass: true, HasGUI: true}
	}
	m.sudoAskpassFn = func(context.Context) error {
		askpassCalled = true
		return nil
	}
	cmd := m.launchJob("Update apt", "apt", []pm.CmdSpec{{Program: "sudo", Args: []string{"apt", "update"}}}, true, true)
	if cmd == nil {
		t.Fatal("expected askpass batch cmd")
	}
	if b, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range b {
			if c != nil {
				if done, ok := c().(sudoAuthDoneMsg); ok {
					if done.fromTTY || done.err != nil {
						t.Fatalf("unexpected askpass result: %+v", done)
					}
				}
			}
		}
	}
	if !askpassCalled {
		t.Fatal("expected sudoAskpassFn to be called")
	}
}

func TestModalMouseSupport(t *testing.T) {
	m, _, _, _ := makeTestModel()

	// Open Switch Package Manager modal via Ctrl+P.
	u, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = u.(Model)
	if m.modal != modalPMSwitch {
		t.Fatalf("expected modalPMSwitch, got %v", m.modal)
	}

	spec := m.computeModalSpec()

	// Hover second PM row (flatpak at contentY + 1).
	u, _ = m.Update(tea.MouseMsg{X: spec.boxX + 6, Y: spec.contentY + 1, Action: tea.MouseActionMotion})
	m = u.(Model)
	if m.hoverModalRow != 1 {
		t.Fatalf("expected hoverModalRow=1, got %d", m.hoverModalRow)
	}

	// Wheel down moves selection to flatpak; wheel up returns to apt.
	u, _ = m.Update(tea.MouseMsg{X: spec.boxX + 6, Y: spec.contentY + 1, Button: tea.MouseButtonWheelDown})
	m = u.(Model)
	if m.pmSwitchIdx != 1 {
		t.Fatalf("wheel down should move pmSwitchIdx to 1, got %d", m.pmSwitchIdx)
	}
	u, _ = m.Update(tea.MouseMsg{X: spec.boxX + 6, Y: spec.contentY + 1, Button: tea.MouseButtonWheelUp})
	m = u.(Model)
	if m.pmSwitchIdx != 0 {
		t.Fatalf("wheel up should move pmSwitchIdx back to 0, got %d", m.pmSwitchIdx)
	}

	// Click directly on the second PM row (flatpak) switches backend immediately and closes modal.
	u, _ = m.Update(tea.MouseMsg{X: spec.boxX + 6, Y: spec.contentY + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = u.(Model)
	if m.modal != modalNone || m.backend.Name() != "flatpak" {
		t.Fatalf("clicking PM row should switch to flatpak and close modal, got modal=%v pm=%s", m.modal, m.backend.Name())
	}

	// Reopen modal and click outside box -> closes modal cleanly.
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = u.(Model)
	u, _ = m.Update(tea.MouseMsg{X: 0, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = u.(Model)
	if m.modal != modalNone {
		t.Fatalf("clicking outside modal should close it, got %v", m.modal)
	}

	// Reopen modal and click [Esc Cancel] footer button -> closes modal cleanly.
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = u.(Model)
	spec = m.computeModalSpec()
	cancelBtn := spec.buttons[1]
	u, _ = m.Update(tea.MouseMsg{X: cancelBtn.startX + 1, Y: spec.buttonsY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = u.(Model)
	if m.modal != modalNone {
		t.Fatalf("clicking Cancel button should close modal, got %v", m.modal)
	}
}

func TestPersistentPreferences(t *testing.T) {
	b1 := &fakeBackend{
		name:      "apt",
		sudo:      true,
		catalog:   []pm.Package{{ID: "curl", Version: "8.5"}},
		installed: map[string]string{"curl": "8.4"},
		upgr:      map[string]string{"curl": "8.5"},
	}
	b2 := &fakeBackend{
		name:      "flatpak",
		sudo:      false,
		catalog:   []pm.Package{{ID: "com.spotify.Client", Version: "1.2"}},
		installed: map[string]string{"com.spotify.Client": "1.2"},
		upgr:      map[string]string{},
	}

	var saved []config.Prefs
	m := NewModel(Options{
		Version:       "2.0.0",
		OSLabel:       "Linux",
		Backend:       b1,
		AllBackends:   []pm.Backend{b1, b2},
		InitialFilter: search.FilterInstalled,
		InitialSudo:   false,
		InitialAuth:   pm.AuthPkexec,
		PreviewClosed: true,
		SavedPM:       "apt",
		SavePrefs: func(p config.Prefs) error {
			saved = append(saved, p)
			return nil
		},
	})
	if m.previewOpen || m.filterMode != search.FilterInstalled || m.authPref != pm.AuthPkexec {
		t.Fatalf("initial prefs not restored: preview=%v filter=%v auth=%v", m.previewOpen, m.filterMode, m.authPref)
	}

	// Toggle sudo (Tab), toggle info (Ctrl+V), switch filter to upgradeable (Alt+3), switch PM to flatpak (Ctrl+P -> down -> enter).
	u, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3"), Alt: true})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = u.(Model)
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = u.(Model)

	if len(saved) < 4 {
		t.Fatalf("expected at least 4 preference saves, got %d", len(saved))
	}
	last := saved[len(saved)-1]
	want := config.Prefs{
		PM:     "flatpak",
		Sudo:   true, // sudoPref preserved even while on non-sudo flatpak
		Info:   true,
		Filter: "upgradeable",
		Auth:   "pkexec",
	}
	if last != want {
		t.Fatalf("last saved prefs = %+v, want %+v", last, want)
	}
	if m.sudoOn {
		t.Fatal("sudoOn must be false on flatpak even when sudoPref is true")
	}

	// Switching to Pending tab (Alt+4) persists "all" rather than session-only "pending".
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4"), Alt: true})
	m = u.(Model)
	if saved[len(saved)-1].Filter != "all" {
		t.Fatalf("pending filter must not be persisted, got %q", saved[len(saved)-1].Filter)
	}
}

func TestSearchFirstIgnoresLeakedTerminalColorReport(t *testing.T) {
	m, _, _, _ := makeTestModel()
	u, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("11;rgb:2828/2a2a/3636")})
	m = u.(Model)
	if m.query != "" {
		t.Fatalf("leaked OSC color report polluted search query: %q", m.query)
	}
	u, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("java")})
	m = u.(Model)
	if m.query != "java" {
		t.Fatalf("expected normal typing to populate query, got %q", m.query)
	}
}
