package search

import (
	"sort"
	"strings"

	"github.com/gabrielmsilva00/pmget/internal/pm"
)

// FilterMode selects which package subset is displayed.
type FilterMode int

const (
	FilterAll FilterMode = iota
	FilterInstalled
	FilterUpgradeable
	FilterPending
)

func (f FilterMode) Label() string {
	switch f {
	case FilterInstalled:
		return "Installed"
	case FilterUpgradeable:
		return "Upgradeable"
	case FilterPending:
		return "Pending"
	default:
		return "All"
	}
}

// ParseFilterMode maps a persisted/CLI key (all, installed, upgradeable) to a mode.
func ParseFilterMode(s string) (FilterMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "a", "all":
		return FilterAll, true
	case "i", "installed":
		return FilterInstalled, true
	case "u", "upgradeable":
		return FilterUpgradeable, true
	}
	return FilterAll, false
}

// State represents the user's staged action for a package.
type State int

const (
	StateNone State = iota
	StateInstall
	StateRemove
	StateUpgrade
)

// Item is an indexed package with pre-lowercased search fields for fast filtering.
type Item struct {
	Pkg       pm.Package
	IDLower   string
	DescLower string
	Installed string
	UpgradeTo string
	IsInst    bool
	IsUpgr    bool
}

// BuildIndex prepares search-optimized Items from merged catalog + status maps.
func BuildIndex(catalog []pm.Package, installed, upgradeable map[string]string) []Item {
	items := make([]Item, len(catalog))
	for i, p := range catalog {
		iv, isInst := installed[p.ID]
		uv, isUpgr := upgradeable[p.ID]
		items[i] = Item{
			Pkg:       p,
			IDLower:   strings.ToLower(p.ID),
			DescLower: strings.ToLower(p.Description),
			Installed: iv,
			UpgradeTo: uv,
			IsInst:    isInst,
			IsUpgr:    isUpgr,
		}
	}
	return items
}

type scoredIdx struct {
	idx   int
	score int
}

// Filter returns indices into items matching mode, pending states, and query,
// ranked by relevance when query is non-empty.
func Filter(items []Item, mode FilterMode, states map[string]State, query string) []int {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(query)))

	if len(tokens) == 0 {
		out := make([]int, 0, len(items))
		for i := range items {
			if !matchesMode(&items[i], mode, states) {
				continue
			}
			out = append(out, i)
		}
		return out
	}

	var scored []scoredIdx
	for i := range items {
		it := &items[i]
		if !matchesMode(it, mode, states) {
			continue
		}
		score, ok := matchTokens(it.IDLower, it.DescLower, tokens)
		if !ok {
			continue
		}
		if it.IsUpgr {
			score += 15
		} else if it.IsInst {
			score += 5
		}
		scored = append(scored, scoredIdx{idx: i, score: score})
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return len(items[scored[i].idx].Pkg.ID) < len(items[scored[j].idx].Pkg.ID)
	})

	out := make([]int, len(scored))
	for i, s := range scored {
		out[i] = s.idx
	}
	return out
}

func matchesMode(it *Item, mode FilterMode, states map[string]State) bool {
	switch mode {
	case FilterInstalled:
		return it.IsInst
	case FilterUpgradeable:
		return it.IsUpgr
	case FilterPending:
		return states[it.Pkg.ID] != StateNone
	default:
		return true
	}
}

func matchTokens(idLower, descLower string, tokens []string) (int, bool) {
	total := 0
	for _, tok := range tokens {
		s := scoreToken(idLower, descLower, tok)
		if s == 0 {
			return 0, false
		}
		total += s
	}
	return total, true
}

func scoreToken(id, desc, tok string) int {
	if id == tok {
		return 1000
	}
	if strings.HasPrefix(id, tok) {
		return 800
	}
	if idx := strings.Index(id, tok); idx >= 0 {
		return 600 - min(idx, 100)
	}
	if strings.Contains(desc, tok) {
		return 300
	}
	if fuzzyMatch(id, tok) {
		return 180
	}
	return 0
}

// fuzzyMatch reports whether every byte of needle appears in order inside haystack.
func fuzzyMatch(haystack, needle string) bool {
	if len(needle) > len(haystack) {
		return false
	}
	j := 0
	for i := 0; i < len(haystack) && j < len(needle); i++ {
		if haystack[i] == needle[j] {
			j++
		}
	}
	return j == len(needle)
}
