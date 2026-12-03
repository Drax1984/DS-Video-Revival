package library

import (
	"sort"
	"strings"
	"time"
)

// numberMediathekLocked: Staffel und Folge der Mediathek-Sendungen je Serie,
// einheitlich und in Sendefolge:
//   - Tragen alle Sendungen Staffel/Folge im Titel („(S15/E03)“, keine
//     doppelt), gilt das.
//   - Sonst Staffel = Jahr der Ausstrahlung und Folgen ab 1 in Sendefolge –
//     nicht gemischt (Feldtest 0.7.0-0016: „Staffel 18“ neben „Staffel 2025“).
//     Mehrteiler („Aus Angst (1)“, „(2)“) stehen direkt hintereinander, in der
//     Staffel des ersten Teils.
//   - Livestreams: Staffel 0 (die Apps zeigen dafür keine Nummer), nach Titel.
//
// Senderlisten behalten ihre Nummern (Platz in der Liste); Serien mit einem
// Abo, das diesmal nicht geladen werden konnte, bleiben unverändert.
func (ix *Index) numberMediathekLocked(lib int, loaded map[string]bool) bool {
	shows := map[int][]numEntry{}
	skip := map[int]bool{}
	seen := map[int]bool{}
	for _, f := range ix.data.Files {
		it := ix.data.Items[f.ItemID]
		if f.Remote == nil || it == nil || it.LibraryID != lib || it.Kind != "episode" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		if f.Remote.List || !loaded[f.Remote.Abo] {
			skip[it.ShowID] = true
			continue
		}
		shows[it.ShowID] = append(shows[it.ShowID], numEntry{it: it, f: f})
	}
	changed := false
	for sid, es := range shows {
		if skip[sid] {
			continue
		}
		want := mediathekNumbers(es)
		need := false
		for _, e := range es {
			if w := want[e.it.ID]; e.it.Season != w[0] || e.it.Episode != w[1] {
				need = true
				break
			}
		}
		if !need {
			continue
		}
		for _, e := range es {
			if ix.byKey[itemKey(e.it)] == e.it.ID {
				delete(ix.byKey, itemKey(e.it))
			}
		}
		for _, e := range es {
			w := want[e.it.ID]
			e.it.Season, e.it.Episode = w[0], w[1]
			ix.byKey[itemKey(e.it)] = e.it.ID
		}
		changed = true
	}
	return changed
}

type numEntry struct {
	it *Item
	f  *File
}

// mediathekNumbers: Staffel/Folge je Folge einer Serie (Item-ID → {Staffel,
// Folge}), siehe numberMediathekLocked.
func mediathekNumbers(es []numEntry) map[int][2]int {
	out := map[int][2]int{}
	var vod, live []numEntry
	for _, e := range es {
		if e.f.IsLive() {
			live = append(live, e)
		} else {
			vod = append(vod, e)
		}
	}
	// alle mit Staffel/Folge aus dem Titel, keine doppelt?
	tagged := len(vod) > 0
	used := map[[2]int]bool{}
	for _, e := range vod {
		k := [2]int{e.f.Remote.TagSeason, e.f.Remote.TagEpisode}
		if k[0] <= 0 || k[1] <= 0 || used[k] {
			tagged = false
			break
		}
		used[k] = true
	}
	if tagged {
		for _, e := range vod {
			out[e.it.ID] = [2]int{e.f.Remote.TagSeason, e.f.Remote.TagEpisode}
		}
	} else {
		// Jahre: Mehrteiler als Gruppe (Beginn = erster Teil)
		type group struct {
			start   int64
			members []numEntry
		}
		byTitle := map[string]*group{}
		var groups []*group
		for _, e := range vod {
			var g *group
			if e.f.Remote.Part > 0 {
				k := strings.ToLower(strings.TrimSpace(e.it.Title))
				if g = byTitle[k]; g == nil {
					g = &group{start: e.it.AddedAt}
					byTitle[k] = g
					groups = append(groups, g)
				}
			} else {
				g = &group{start: e.it.AddedAt}
				groups = append(groups, g)
			}
			g.members = append(g.members, e)
			if e.it.AddedAt < g.start {
				g.start = e.it.AddedAt
			}
		}
		for _, g := range groups {
			sort.Slice(g.members, func(i, j int) bool {
				a, b := g.members[i], g.members[j]
				if a.f.Remote.Part != b.f.Remote.Part {
					return a.f.Remote.Part < b.f.Remote.Part
				}
				if a.it.AddedAt != b.it.AddedAt {
					return a.it.AddedAt < b.it.AddedAt
				}
				return a.it.ID < b.it.ID
			})
		}
		sort.SliceStable(groups, func(i, j int) bool {
			if groups[i].start != groups[j].start {
				return groups[i].start < groups[j].start
			}
			return groups[i].members[0].it.ID < groups[j].members[0].it.ID
		})
		count := map[int]int{}
		for _, g := range groups {
			season := time.Unix(g.start, 0).Year()
			for _, e := range g.members {
				count[season]++
				out[e.it.ID] = [2]int{season, count[season]}
			}
		}
	}
	// Livestreams: Staffel 0 hinter etwaigen Folgen 0/… aus dem Titel
	sort.Slice(live, func(i, j int) bool {
		a, b := strings.ToLower(live[i].it.Title), strings.ToLower(live[j].it.Title)
		if a != b {
			return a < b
		}
		return live[i].it.ID < live[j].it.ID
	})
	n := 0
	for _, w := range out {
		if w[0] == 0 && w[1] > n {
			n = w[1]
		}
	}
	for _, e := range live {
		n++
		out[e.it.ID] = [2]int{0, n}
	}
	return out
}
