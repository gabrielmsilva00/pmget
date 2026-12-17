package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gabrielmsilva00/pmget/internal/cache"
	"github.com/gabrielmsilva00/pmget/internal/clipboard"
	"github.com/gabrielmsilva00/pmget/internal/config"
	"github.com/gabrielmsilva00/pmget/internal/pm"
	"github.com/gabrielmsilva00/pmget/internal/search"
	"github.com/gabrielmsilva00/pmget/internal/upgrade"
)

const (
	doubleClickWindow = 400 * time.Millisecond
	previewDebounce   = 120 * time.Millisecond
	wheelScrollLines  = 3
	toastDuration     = 3 * time.Second
	sideSplitMinWidth = 112
)

// Options configures initial TUI startup behavior.
type Options struct {
	Version       string
	OSLabel       string
	Backend       pm.Backend
	AllBackends   []pm.Backend
	Store         *cache.Store
	Runner        pm.Runner
	InitialFilter search.FilterMode
	InitialSudo   bool
	InitialAuth   pm.AuthPreference
	SearchFirst   *bool  // default true: type anywhere to filter live
	PreviewClosed bool   // start with the info pane hidden
	SavedPM       string // persisted default PM (preserved across one-off --pm overrides)
	ForceRefresh  bool
	// SavePrefs persists user preferences after each change; nil disables persistence.
	SavePrefs func(config.Prefs) error
}

type modalKind int

const (
	modalNone modalKind = iota
	modalConfirm
	modalQuit
	modalPMSwitch
	modalLog
	modalHelp
	modalSettings
)

type hitKind int

const (
	hitPM hitKind = iota
	hitSudo
	hitUpdate
	hitInfo
	hitHelp
	hitApply
	hitFilterAll
	hitFilterInstalled
	hitFilterUpgradeable
	hitFilterPending
	hitUpgradeAll
	hitSearchBox
	hitClearSearch
	hitRemoteSearch
	hitSettings
	hitQuit
	hitPreviewClose
	hitPreviewUp
	hitPreviewDown
	hitFooterStage
	hitFooterCopy
	hitFooterRefresh
	hitFooterClear
)

type dragRegion int

const (
	dragNone dragRegion = iota
	dragList
	dragPreview
	dragModal
)

type uiHit struct {
	Kind   hitKind
	StartX int
	EndX   int
}

type uiPiece struct {
	text   string
	hitIdx int // -1 if non-interactive
	kind   hitKind
	active bool
	warn   bool
}

type dataLoadedMsg struct {
	gen         int
	pmName      string
	catalog     []pm.Package
	installed   map[string]string
	upgradeable map[string]string
	catalogErr  error
	err         error
}

type remoteSearchDoneMsg struct {
	gen    int
	pmName string
	query  string
	pkgs   []pm.Package
	err    error
}

type previewDebounceMsg struct {
	gen   int
	pkgID string
}

type previewLoadedMsg struct {
	gen    int
	pmName string
	pkgID  string
	text   string
	err    error
}

type remoteVersionMsg struct {
	version string
}

type clearToastMsg struct {
	id int
}

// Model implements the interactive Bubble Tea package manager TUI.
type Model struct {
	version       string
	remoteVersion string
	osLabel       string

	backend     pm.Backend
	allBackends []pm.Backend
	store       *cache.Store
	runner      pm.Runner

	items        []search.Item
	installedMap map[string]string
	upgradeMap   map[string]string
	filtered     []int

	// Pending selections preserved per package manager name.
	pendingByPM map[string]map[string]search.State

	filterMode    search.FilterMode
	query         string
	searchFirst   bool
	searchFocused bool
	sudoOn        bool
	forceRefresh  bool

	loading         bool
	loadErr         string
	loadGen         int
	remoteSearching bool
	remoteGen       int
	spinnerIdx      int

	cursor      int
	offset      int
	hoverRow    int
	hoverHit    int // index into headerHits (row 0)
	hoverSearch int // index into searchHits (row 1)
	hoverSub    int // index into subHits (row 2)
	hoverFooter int // index into footer action hits (last row)
	hoverPrev   int // index into preview header hits

	dragKind   dragRegion
	dragStartX int
	dragStartY int
	dragLastY  int
	dragMoved  bool

	width  int
	height int

	headerParts []uiPiece
	headerHits  []uiHit
	searchParts []uiPiece
	searchHits  []uiHit
	subParts    []uiPiece
	subHits     []uiHit

	previewOpen    bool
	previewPkg     string
	previewText    string
	previewLines   []string
	previewScroll  int
	previewLoading bool
	previewGen     int
	previewCache   map[string]string // key: pmName + ":" + pkgID

	lastClickTime time.Time
	lastClickID   string

	modal         modalKind
	modalScroll   int
	settingsIdx   int
	hoverModalRow int
	hoverModalBtn int
	pmSwitchIdx   int
	logJobID      int
	logLines      []string
	logScroll     int
	confirmSpecs  []pm.CmdSpec
	confirmInst   []string
	confirmRem    []string
	confirmUpgr   []string

	authPref  pm.AuthPreference
	sudoPref  bool   // user's sudo choice; sudoOn is this gated by backend support
	pmPref    string // persisted default PM; only updated when switching PM in the TUI
	savePrefs func(config.Prefs) error

	jobs         []*job
	jobSeq       int
	jobOffset    int
	jobTicking   bool
	hoverJobLine int

	toastText  string
	toastIsErr bool
	toastID    int

	copyFn        func(string) error
	nowFn         func() time.Time
	privEnvFn     func() pm.PrivEnv
	sudoAskpassFn func(context.Context) error
}

// NewModel creates a ready-to-run Bubble Tea model for pmget.
func NewModel(opts Options) Model {
	r := opts.Runner
	if r == nil {
		r = pm.ExecRunner{}
	}
	osLabel := opts.OSLabel
	if osLabel == "" {
		osLabel = pm.OSLabel()
	}
	sudoOn := false
	if opts.Backend.SupportsSudo() && (opts.InitialSudo || r.IsRoot()) {
		sudoOn = true
	}

	sf := true
	if opts.SearchFirst != nil {
		sf = *opts.SearchFirst
	}

	m := Model{
		version:       opts.Version,
		osLabel:       osLabel,
		backend:       opts.Backend,
		allBackends:   opts.AllBackends,
		store:         opts.Store,
		runner:        r,
		installedMap:  make(map[string]string),
		upgradeMap:    make(map[string]string),
		pendingByPM:   make(map[string]map[string]search.State),
		filterMode:    opts.InitialFilter,
		searchFirst:   sf,
		sudoOn:        sudoOn,
		sudoPref:      opts.InitialSudo,
		pmPref:        opts.SavedPM,
		authPref:      opts.InitialAuth,
		savePrefs:     opts.SavePrefs,
		forceRefresh:  opts.ForceRefresh,
		loading:       true,
		hoverRow:      -1,
		hoverHit:      -1,
		hoverSearch:   -1,
		hoverSub:      -1,
		hoverFooter:   -1,
		hoverPrev:     -1,
		hoverJobLine:  -1,
		hoverModalRow: -1,
		hoverModalBtn: -1,
		width:         100,
		height:        30,
		previewOpen:   !opts.PreviewClosed,
		previewCache:  make(map[string]string),
		copyFn:        clipboard.Copy,
		nowFn:         time.Now,
		privEnvFn: func() pm.PrivEnv {
			return pm.DetectPrivEnv(r)
		},
		sudoAskpassFn: pm.RunSudoAskpassValidate,
	}
	m.rebuildChrome()
	return m
}

// persistPrefs saves user preferences. Persistence is best-effort: a read-only
// config dir must never interrupt package management, so errors are dropped.
func (m *Model) persistPrefs() {
	if m.savePrefs == nil {
		return
	}
	filter := m.filterMode
	if filter == search.FilterPending {
		filter = search.FilterAll // staged selections are session-only
	}
	_ = m.savePrefs(config.Prefs{
		PM:          m.pmPref,
		Sudo:        m.sudoPref,
		Info:        m.previewOpen,
		Filter:      strings.ToLower(filter.Label()),
		Auth:        m.authPref.Label(),
		SearchFirst: m.searchFirst,
	})
}

func (m *Model) states() map[string]search.State {
	name := m.backend.Name()
	st, ok := m.pendingByPM[name]
	if !ok {
		st = make(map[string]search.State)
		m.pendingByPM[name] = st
	}
	return st
}

func (m Model) pendingCounts() (inst, rem, upgr int) {
	for _, s := range m.pendingByPM[m.backend.Name()] {
		switch s {
		case search.StateInstall:
			inst++
		case search.StateRemove:
			rem++
		case search.StateUpgrade:
			upgr++
		}
	}
	return inst, rem, upgr
}

func (m Model) pendingLists() (inst, rem, upgr []string) {
	for id, s := range m.pendingByPM[m.backend.Name()] {
		switch s {
		case search.StateInstall:
			inst = append(inst, id)
		case search.StateRemove:
			rem = append(rem, id)
		case search.StateUpgrade:
			upgr = append(upgr, id)
		}
	}
	sort.Strings(inst)
	sort.Strings(rem)
	sort.Strings(upgr)
	return inst, rem, upgr
}

// Init starts initial async package loading, spinner tick, and passive remote version check.
func (m Model) Init() tea.Cmd {
	m.jobTicking = true
	cmds := []tea.Cmd{
		m.loadDataCmd(m.loadGen, m.forceRefresh),
		jobTickCmd(),
	}
	if m.store != nil {
		store := m.store
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			ver, err := store.LoadRemoteVersion(ctx, upgrade.FetchLatestVersion)
			if err != nil || ver == "" {
				return nil
			}
			return remoteVersionMsg{version: ver}
		})
	}
	return tea.Batch(cmds...)
}

func (m *Model) triggerLoad(refresh bool) tea.Cmd {
	m.loadGen++
	m.loading = true
	m.loadErr = ""
	cmds := []tea.Cmd{m.loadDataCmd(m.loadGen, refresh)}
	if !m.jobTicking {
		m.jobTicking = true
		cmds = append(cmds, jobTickCmd())
	}
	return tea.Batch(cmds...)
}

func (m Model) loadDataCmd(gen int, refresh bool) tea.Cmd {
	b := m.backend
	store := m.store
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()

		var (
			catalog     []pm.Package
			installed   map[string]string
			upgradeable map[string]string
			catErr      error
			instErr     error
			upgrErr     error
			wg          sync.WaitGroup
		)

		wg.Add(2)
		go func() {
			defer wg.Done()
			if store != nil {
				catalog, catErr = store.LoadCatalog(ctx, b, refresh)
			} else {
				catalog, catErr = b.FetchCatalog(ctx)
			}
		}()
		go func() {
			defer wg.Done()
			installed, instErr = b.FetchInstalled(ctx)
			if instErr == nil && len(installed) > 0 {
				if store != nil {
					upgradeable, upgrErr = store.LoadUpgradeable(ctx, b, installed, refresh)
				} else {
					upgradeable, upgrErr = b.FetchUpgradeable(ctx)
				}
			}
		}()
		wg.Wait()

		if installed == nil {
			installed = make(map[string]string)
		}
		if upgradeable == nil {
			upgradeable = make(map[string]string)
		}

		// Installed query is essential; catalog failure falls back to installed list with warning.
		if instErr != nil && catErr != nil {
			return dataLoadedMsg{gen: gen, pmName: b.Name(), err: fmt.Errorf("failed to query %s: %w", b.Name(), instErr)}
		}
		merged := cache.MergeInstalledIntoCatalog(catalog, installed)
		return dataLoadedMsg{
			gen:         gen,
			pmName:      b.Name(),
			catalog:     merged,
			installed:   installed,
			upgradeable: upgradeable,
			catalogErr:  catErr,
			err:         upgrErr,
		}
	}
}

func (m *Model) triggerRemoteSearch() tea.Cmd {
	q := strings.TrimSpace(m.query)
	if !m.backend.SupportsRemoteSearch() || q == "" {
		return nil
	}
	m.remoteGen++
	m.remoteSearching = true
	gen := m.remoteGen
	b := m.backend
	cmds := []tea.Cmd{
		func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			pkgs, err := b.SearchRemote(ctx, q)
			return remoteSearchDoneMsg{gen: gen, pmName: b.Name(), query: q, pkgs: pkgs, err: err}
		},
	}
	if !m.jobTicking {
		m.jobTicking = true
		cmds = append(cmds, jobTickCmd())
	}
	return tea.Batch(cmds...)
}

func (m *Model) rebuildFilterPreserveCursor() tea.Cmd {
	prevID := ""
	if it := m.selectedItem(); it != nil {
		prevID = it.Pkg.ID
	}
	m.filtered = search.Filter(m.items, m.filterMode, m.states(), m.query)
	if prevID != "" {
		found := false
		for i, idx := range m.filtered {
			if m.items[idx].Pkg.ID == prevID {
				m.cursor = i
				found = true
				break
			}
		}
		if !found {
			m.cursor = 0
		}
	} else {
		m.cursor = 0
	}
	m.clampCursor()
	m.rebuildChrome()
	return m.schedulePreview()
}

func (m *Model) selectedItem() *search.Item {
	if m.cursor < 0 || m.cursor >= len(m.filtered) {
		return nil
	}
	return &m.items[m.filtered[m.cursor]]
}

func (m *Model) clampCursor() {
	if len(m.filtered) == 0 {
		m.cursor = 0
		m.offset = 0
		return
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(m.filtered) {
		m.cursor = len(m.filtered) - 1
	}
	lh := m.listHeight()
	if lh < 1 {
		lh = 1
	}
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+lh {
		m.offset = m.cursor - lh + 1
	}
	maxOff := maxInt(0, len(m.filtered)-lh)
	if m.offset > maxOff {
		m.offset = maxOff
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m *Model) schedulePreview() tea.Cmd {
	if !m.previewOpen {
		return nil
	}
	it := m.selectedItem()
	if it == nil {
		m.previewPkg = ""
		m.previewText = ""
		m.previewLines = nil
		m.previewLoading = false
		return nil
	}
	if it.Pkg.ID == m.previewPkg && (m.previewText != "" || m.previewLoading) {
		return nil
	}
	m.previewPkg = it.Pkg.ID
	m.previewScroll = 0

	cacheKey := m.backend.Name() + ":" + it.Pkg.ID
	if cached, ok := m.previewCache[cacheKey]; ok {
		m.previewText = cached
		m.previewLines = strings.Split(cached, "\n")
		m.previewLoading = false
		return nil
	}

	m.previewGen++
	m.previewLoading = true
	m.previewText = ""
	m.previewLines = nil
	gen := m.previewGen
	pkgID := it.Pkg.ID
	return tea.Tick(previewDebounce, func(time.Time) tea.Msg {
		return previewDebounceMsg{gen: gen, pkgID: pkgID}
	})
}

func (m *Model) cyclePackageState(pkgID string, dir int) {
	idx := -1
	for i := range m.items {
		if m.items[i].Pkg.ID == pkgID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	it := &m.items[idx]
	st := m.states()
	cur := st[pkgID]
	var next search.State

	if !it.IsInst {
		if cur == search.StateInstall {
			next = search.StateNone
		} else {
			next = search.StateInstall
		}
	} else if it.IsUpgr {
		if dir >= 0 {
			switch cur {
			case search.StateNone:
				next = search.StateUpgrade
			case search.StateUpgrade:
				next = search.StateRemove
			default:
				next = search.StateNone
			}
		} else {
			switch cur {
			case search.StateNone:
				next = search.StateRemove
			case search.StateRemove:
				next = search.StateUpgrade
			default:
				next = search.StateNone
			}
		}
	} else {
		if cur == search.StateRemove {
			next = search.StateNone
		} else {
			next = search.StateRemove
		}
	}

	if next == search.StateNone {
		delete(st, pkgID)
	} else {
		st[pkgID] = next
	}
	m.rebuildChrome()
}

func (m *Model) showToast(text string, isErr bool) tea.Cmd {
	m.toastID++
	m.toastText = text
	m.toastIsErr = isErr
	id := m.toastID
	return tea.Tick(toastDuration, func(time.Time) tea.Msg {
		return clearToastMsg{id: id}
	})
}

// Layout geometry helpers (must match View exactly).
func (m Model) headerRows() int { return 3 } // Row 0 header + Row 1 search + Row 2 filter tabs

func (m Model) footerRows() int {
	if m.height < 11 {
		return 1
	}
	return 2 // Line 1 status/toast + Line 2 clickable action/hint bar
}

func (m Model) bodyHeight() int {
	h := m.height - m.headerRows() - m.jobPanelLines() - m.footerRows()
	if h < 1 {
		return 1
	}
	return h
}

func (m Model) isSideSplit() bool {
	return m.previewOpen && m.width >= sideSplitMinWidth
}

func (m Model) previewEffectiveOpen() bool {
	if !m.previewOpen {
		return false
	}
	if m.isSideSplit() {
		return true
	}
	// Top/bottom split needs >= 2 list rows + 1 divider + 3 preview rows.
	return m.bodyHeight() >= 6
}

func (m Model) listWidth() int {
	if m.isSideSplit() {
		return maxInt(40, m.width*60/100)
	}
	return m.width
}

func (m Model) previewWidth() int {
	if m.isSideSplit() {
		return maxInt(20, m.width-m.listWidth()-1)
	}
	return m.width
}

func (m Model) listHeight() int {
	bh := m.bodyHeight()
	if !m.previewEffectiveOpen() || m.isSideSplit() {
		return bh
	}
	return maxInt(1, bh-m.previewHeight()-1)
}

func (m Model) previewHeight() int {
	if !m.previewEffectiveOpen() {
		return 0
	}
	bh := m.bodyHeight()
	if m.isSideSplit() {
		return bh
	}
	ph := bh * 36 / 100
	if ph < 3 {
		ph = 3
	}
	maxPH := bh - 3
	if ph > maxPH {
		ph = maxPH
	}
	if ph < 3 {
		return 0
	}
	return ph
}

func (m Model) jobPanelTop() int {
	return m.headerRows() + m.bodyHeight()
}

func (m Model) footerActionY() int {
	if m.footerRows() < 2 {
		return -1
	}
	return m.height - 1
}
