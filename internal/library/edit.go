package library

import (
	"fmt"
	"strconv"
	"strings"
)

// Edit: in der Weboberfläche von Hand geänderte Angaben. Leere Felder gelten
// als „automatisch“ (Metadaten, Mediathek, Dateiname). Die Angaben liegen
// neben den Metadaten und überstehen daher jedes Neuladen und jeden Abgleich
// der Mediathek; Info() liefert die Metadaten mit ihnen.
type Edit struct {
	Year      int      `json:"year,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Actors    []string `json:"actors,omitempty"`
	Directors []string `json:"directors,omitempty"` // Regie
	Writers   []string `json:"writers,omitempty"`   // Drehbuch
}

func (e *Edit) empty() bool {
	return e == nil || e.Year == 0 && e.Summary == "" && len(e.Actors) == 0 && len(e.Directors) == 0 && len(e.Writers) == 0
}

// apply: Metadaten mit den Angaben von Hand (Kopie; m bleibt unverändert).
func (e *Edit) apply(m *Meta) *Meta {
	if e.empty() {
		return m
	}
	var c Meta
	if m != nil && !m.NotFound {
		c = *m
	} else {
		c = Meta{Source: "edit"}
	}
	if e.Summary != "" {
		c.Summary = e.Summary
	}
	if e.Year > 0 && (len(c.Released) < 4 || c.Released[:4] != strconv.Itoa(e.Year)) {
		c.Released = fmt.Sprintf("%04d-01-01", e.Year)
	}
	if len(e.Actors) > 0 {
		c.Actors = append([]string(nil), e.Actors...)
	}
	if len(e.Directors) > 0 {
		c.Directors = append([]string(nil), e.Directors...)
	}
	if len(e.Writers) > 0 {
		c.Writers = append([]string(nil), e.Writers...)
	}
	return &c
}

// Info: Metadaten eines Titels mit den Angaben von Hand – für die Anzeige
// (Weboberfläche, DS-video- und Jellyfin-Apps). Meta bleibt das Ergebnis der
// Suche bzw. der Mediathek.
func (it Item) Info() *Meta { return it.Edit.apply(it.Meta) }

// Info einer Serie (siehe Item.Info).
func (s Show) Info() *Meta { return s.Edit.apply(s.Meta) }

// Auto: automatische Angaben (ohne die von Hand), zum Vergleich in der
// Weboberfläche.
type Auto struct {
	Title     string   `json:"title"`
	Year      int      `json:"year,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Actors    []string `json:"actors,omitempty"`
	Directors []string `json:"directors,omitempty"`
	Writers   []string `json:"writers,omitempty"`
}

func autoOf(m *Meta, title string, year int) Auto {
	a := Auto{Title: title, Year: year}
	if m != nil && !m.NotFound {
		a.Summary, a.Actors, a.Directors, a.Writers = m.Summary, m.Actors, m.Directors, m.Writers
		if y := metaYearOf(m); y > 0 {
			a.Year = y
		}
	}
	return a
}

func metaYearOf(m *Meta) int {
	if m != nil && len(m.Released) >= 4 {
		if y, err := strconv.Atoi(m.Released[:4]); err == nil {
			return y
		}
	}
	return 0
}

// AutoInfo: automatische Angaben eines Titels.
func (it Item) AutoInfo() Auto {
	t := it.Title
	if it.Meta != nil && it.Meta.Title != "" { // wie DisplayTitle bzw. EpisodeTitle
		t = it.Meta.Title
	}
	year := it.Year
	if it.Kind == "episode" {
		year = 0 // Folgen: nur aus den Metadaten (Ausstrahlung)
	}
	return autoOf(it.Meta, t, year)
}

// AutoInfo einer Serie.
func (s Show) AutoInfo() Auto {
	t := s.Title
	if s.Meta != nil && !s.Meta.NotFound && s.Meta.Title != "" {
		t = s.Meta.Title
	}
	return autoOf(s.Meta, t, 0)
}

// EditInput: Angaben aus der Weboberfläche (leer = automatisch).
type EditInput struct {
	Title     string
	Year      int
	Summary   string
	Actors    []string
	Directors []string
	Writers   []string
}

// cleanNames: Namen getrimmt, ohne leere und doppelte.
func cleanNames(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range in {
		n = strings.Join(strings.Fields(n), " ")
		if n != "" && !seen[strings.ToLower(n)] {
			seen[strings.ToLower(n)] = true
			out = append(out, n)
		}
	}
	return out
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

// SetEdit setzt die Angaben von Hand eines Titels (kind "tvshow" oder Art des
// Objekts). Werte gleich den automatischen gelten als automatisch – so
// bleibt ein unverändert gespeichertes Feld mit den Metadaten aktuell.
func (ix *Index) SetEdit(kind string, id int, in EditInput) bool {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	var auto Auto
	var title *string
	var edit **Edit
	var resort func()
	if kind == "tvshow" {
		sh := ix.data.Shows[id]
		if sh == nil {
			return false
		}
		auto, title, edit = sh.AutoInfo(), &sh.CustomTitle, &sh.Edit
		resort = func() { sh.SortTitle = SortTitle(sh.DisplayTitle()) }
	} else {
		it := ix.data.Items[id]
		if it == nil || it.Kind != kind {
			return false
		}
		auto, title, edit = it.AutoInfo(), &it.CustomTitle, &it.Edit
		resort = func() {
			if it.Kind != "episode" {
				it.SortTitle = SortTitle(it.DisplayTitle())
			}
		}
	}
	t := strings.Join(strings.Fields(in.Title), " ")
	if t == auto.Title {
		t = ""
	}
	e := &Edit{Year: in.Year, Summary: strings.TrimSpace(strings.ReplaceAll(in.Summary, "\r\n", "\n")), Actors: cleanNames(in.Actors),
		Directors: cleanNames(in.Directors), Writers: cleanNames(in.Writers)}
	if e.Year == auto.Year {
		e.Year = 0
	}
	if e.Summary == strings.TrimSpace(auto.Summary) {
		e.Summary = ""
	}
	if sameNames(e.Actors, auto.Actors) {
		e.Actors = nil
	}
	if sameNames(e.Directors, auto.Directors) {
		e.Directors = nil
	}
	if sameNames(e.Writers, auto.Writers) {
		e.Writers = nil
	}
	if e.empty() {
		e = nil
	}
	*title, *edit = t, e
	resort()
	_ = ix.saveLocked()
	return true
}
