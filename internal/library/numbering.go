package library

import (
	"sort"
	"strings"
	"time"
)

// numberMediathekLocked: Staffel und Folge der Mediathek-Sendungen je Serie,
// einheitlich und in Sendefolge:
//   - Offizielle Nummern (aus dem Titel „(S15/E03)“ oder vom Sender, z.B.
//     ZDF „Staffel 18, Folge 1“) gelten, wenn mindestens die Hälfte der
//     Sendungen sie trägt; Sendungen ohne Nummer (Extras) kommen in Staffel 0
//     (Feldtest 0.7.1: „Die Bergretter“ stand nach Jahren statt wie beim ZDF).
//   - Sonst Staffel = Jahr der Ausstrahlung und Folgen ab 1 in Sendefolge –
//     nicht gemischt (Feldtest 0.7.0-0016: „Staffel 18“ neben „Staffel 2025“).
//     Mehrteiler („Aus Angst (1)“, „(2)“) stehen direkt hintereinander, in der
//     Staffel des ersten Teils.
//   - Livestreams: Staffel 0 (die Apps zeigen dafür keine Nummer), nach Titel.
//   - Von Hand festgelegte Plätze (Pin, Weboberfläche) haben Vorrang; eine
//     Folge auf einem solchen Platz rückt ans Ende ihrer Staffel.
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
		want := applyPins(es, mediathekNumbers(es))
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
	official := 0
	for _, e := range vod {
		if e.f.Remote.TagSeason > 0 && e.f.Remote.TagEpisode > 0 {
			official++
		}
	}
	if official > 0 && official*2 >= len(vod) {
		officialNumbers(vod, out)
	} else {
		yearNumbers(vod, out)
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

// officialNumbers: Staffel/Folge des Senders; doppelte Nummern rücken ans Ende
// ihrer Staffel, Sendungen ohne Nummer kommen in Staffel 0 (Sendefolge).
func officialNumbers(vod []numEntry, out map[int][2]int) {
	var tagged, extra []numEntry
	for _, e := range vod {
		if e.f.Remote.TagSeason > 0 && e.f.Remote.TagEpisode > 0 {
			tagged = append(tagged, e)
		} else {
			extra = append(extra, e)
		}
	}
	sort.Slice(tagged, func(i, j int) bool {
		a, b := tagged[i], tagged[j]
		if a.f.Remote.TagSeason != b.f.Remote.TagSeason {
			return a.f.Remote.TagSeason < b.f.Remote.TagSeason
		}
		if a.f.Remote.TagEpisode != b.f.Remote.TagEpisode {
			return a.f.Remote.TagEpisode < b.f.Remote.TagEpisode
		}
		return earlier(a, b)
	})
	used := map[[2]int]bool{}
	top := map[int]int{}
	var twice []numEntry
	for _, e := range tagged {
		k := [2]int{e.f.Remote.TagSeason, e.f.Remote.TagEpisode}
		if used[k] {
			twice = append(twice, e)
			continue
		}
		used[k] = true
		out[e.it.ID] = k
		if k[1] > top[k[0]] {
			top[k[0]] = k[1]
		}
	}
	for _, e := range twice {
		s := e.f.Remote.TagSeason
		top[s]++
		out[e.it.ID] = [2]int{s, top[s]}
	}
	sort.Slice(extra, func(i, j int) bool { return earlier(extra[i], extra[j]) })
	for _, e := range extra {
		top[0]++
		out[e.it.ID] = [2]int{0, top[0]}
	}
}

func earlier(a, b numEntry) bool {
	if a.it.AddedAt != b.it.AddedAt {
		return a.it.AddedAt < b.it.AddedAt
	}
	return a.it.ID < b.it.ID
}

// yearNumbers: Staffel = Jahr der Ausstrahlung, Folgen ab 1 in Sendefolge;
// Mehrteiler als Gruppe (Beginn = erster Teil).
func yearNumbers(vod []numEntry, out map[int][2]int) {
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
			return earlier(a, b)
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

// applyPins: von Hand festgelegte Plätze gelten; eine Folge, deren Platz
// dadurch belegt ist, rückt ans Ende ihrer Staffel.
func applyPins(es []numEntry, want map[int][2]int) map[int][2]int {
	taken := map[[2]int]bool{}
	for _, e := range es {
		if p := e.it.Pin; p != nil && !e.f.IsLive() {
			w := [2]int{p.Season, p.Episode}
			want[e.it.ID] = w
			taken[w] = true
		}
	}
	if len(taken) == 0 {
		return want
	}
	top := map[int]int{}
	var moved []numEntry
	for _, e := range es {
		w := want[e.it.ID]
		if (e.it.Pin == nil || e.f.IsLive()) && taken[w] {
			moved = append(moved, e)
			continue
		}
		if w[1] > top[w[0]] {
			top[w[0]] = w[1]
		}
	}
	sort.Slice(moved, func(i, j int) bool {
		a, b := want[moved[i].it.ID], want[moved[j].it.ID]
		if a != b {
			return a[0] < b[0] || a[0] == b[0] && a[1] < b[1]
		}
		return moved[i].it.ID < moved[j].it.ID
	})
	for _, e := range moved {
		s := want[e.it.ID][0]
		top[s]++
		want[e.it.ID] = [2]int{s, top[s]}
	}
	return want
}
