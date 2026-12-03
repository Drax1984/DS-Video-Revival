package mediathek

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// fakeMVW: nachgebautes MediathekViewWeb (POST /api/query, JSON als text/plain).
type fakeMVW struct {
	mu      sync.Mutex
	entries []map[string]any
	reqs    []request
	fail    bool
}

func (f *fakeMVW) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method != http.MethodPost || r.URL.Path != "/api/query" || r.Header.Get("Content-Type") != "text/plain" {
		http.Error(w, "falsche Anfrage", 400)
		return
	}
	if f.fail {
		http.Error(w, "kaputt", 502)
		return
	}
	b, _ := io.ReadAll(r.Body)
	var q request
	if err := json.Unmarshal(b, &q); err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"result": nil, "err": []string{"JSON"}})
		return
	}
	f.reqs = append(f.reqs, q)
	var hits []map[string]any
	for _, e := range f.entries {
		ok := true
		for _, qq := range q.Queries {
			found := false
			for _, fld := range qq.Fields {
				if strings.Contains(strings.ToLower(e[fld].(string)), strings.ToLower(qq.Query)) {
					found = true
				}
			}
			ok = ok && found
		}
		if q.DurationMin > 0 && e["duration"].(int) < q.DurationMin {
			ok = false
		}
		if ok {
			hits = append(hits, e)
		}
	}
	total := len(hits)
	if q.Offset < len(hits) {
		hits = hits[q.Offset:]
	} else {
		hits = nil
	}
	if len(hits) > q.Size {
		hits = hits[:q.Size]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"results": hits,
		"queryInfo": map[string]any{"totalResults": total, "resultCount": len(hits)}}, "err": nil})
}

func entry(ch, topic, title string, ts int64, dur int, hd bool) map[string]any {
	e := map[string]any{"id": ch + title + time.Unix(ts, 0).Format("0102"), "channel": ch, "topic": topic, "title": title,
		"description": "Beschreibung " + title, "timestamp": ts, "duration": dur, "size": 900,
		"url_website": "https://example.org/" + title, "url_subtitle": "",
		"url_video": "https://cdn.example.org/" + strings.ReplaceAll(title, " ", "_") + ".mp4", "url_video_low": "", "url_video_hd": ""}
	if hd { // Format der Filmliste: Länge|Rest
		e["url_video_hd"] = strconv.Itoa(len(e["url_video"].(string))-4) + "|_hd.mp4"
	}
	return e
}

// TestMediathek: Suche nach Sendungen, Abo-Abgleich als Serie (Filter,
// Doppelte, Staffel/Folge), stabile Nummern, Umbenennen, Fehler, Abschalten.
func TestMediathek(t *testing.T) {
	now := time.Now().Unix()
	day := int64(86400)
	mvw := &fakeMVW{entries: []map[string]any{
		entry("ARD", "Tatort", "Tatort: Der Fall A", now-10*day, 5280, true),
		entry("ARD", "Tatort", "Tatort: Der Fall A (Audiodeskription)", now-10*day, 5280, true),
		entry("ARD", "Tatort", "Tatort: Der Fall A - Gebärdensprache", now-10*day, 5280, false),
		entry("WDR", "Tatort", "Tatort: Der Fall A", now-9*day, 5280, false), // anderer Sender
		entry("ARD", "Tatort", "Tatort: Der Fall B", now-3*day, 5300, false),
		entry("ARD", "Tatort", "Tatort: Der Fall B", now-2*day, 5300, true), // Wiederholung → eine Folge, mit HD
		entry("ARD", "Tatort", "Tatort - Vorschau", now-day, 60, false),     // zu kurz
		entry("ARD", "Tatort Kommissare", "Porträt", now-day, 1800, false),  // anderes Thema
		entry("ZDF", "Die Anstalt", "Die Anstalt vom 18. November (S12/E07)", now-8*day, 3400, true),
		entry("ZDF", "Die Anstalt", "Die Anstalt vom 25. November (S12/E08)", now-day, 3400, true),
	}}
	srv := httptest.NewServer(mvw)
	defer srv.Close()

	cfg := config.Defaults()
	cfg.Mediathek = config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{
		{ID: "a1", Topic: "Tatort", Channel: "ARD", MinMinutes: 20},
		{ID: "a2", Topic: "Die Anstalt", Channel: "ZDF", Name: "Anstalt"},
	}}
	lib, err := library.Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.Client.API = srv.URL + "/api/query"
	changes := 0
	m.OnChange = func() { changes++ }
	ctx := context.Background()

	// Suche: Sendungen je Sender
	hits, err := m.Search(ctx, "tatort")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, h := range hits {
		got[h.Channel+"|"+h.Topic] = h.Count
	}
	if got["ARD|Tatort"] != 6 || got["WDR|Tatort"] != 1 || got["ARD|Tatort Kommissare"] != 1 {
		t.Fatalf("Suche: %v", got)
	}

	m.Sync(ctx)
	st := m.Status()
	if st.Episodes != 4 || st.Abos["a1"].Count != 2 || st.Abos["a2"].Count != 2 || len(st.Errors) != 0 {
		t.Fatalf("Status: %+v", st)
	}
	if m.Sync(ctx); changes != 1 { // Plakatsuche nur bei neuen Folgen anstoßen
		t.Fatalf("OnChange: %d", changes)
	}
	// Status: Mediathek-Serien und -Folgen zählen nicht bei „Serien / Folgen“
	if stats := lib.Stats(); stats["shows"] != 0 || stats["mediathek"] != 4 || stats["items"].(map[string]int)["episode"] != 0 {
		t.Fatalf("Statistik: %v", stats)
	}
	libID := config.MediathekLibraryID
	shows, _ := lib.Shows(&libID, 0, 0)
	if len(shows) != 2 {
		t.Fatalf("Serien: %+v", shows)
	}
	eps := func(show string) []library.Item {
		for _, s := range shows {
			if s.Title == show {
				items, _ := lib.Items(library.Query{Kind: "episode", ShowID: s.ID})
				return items
			}
		}
		return nil
	}
	// ohne Nummer im Titel: Staffel = Jahr der Sendung, Folgen ab 1 in
	// Sendefolge
	tat := eps("Tatort")
	if len(tat) != 2 || tat[0].Title != "Der Fall A" || tat[1].Title != "Der Fall B" {
		t.Fatalf("Tatort-Folgen: %+v", tat)
	}
	y := time.Unix(now-2*day, 0).Year()
	sameYear := time.Unix(now-10*day, 0).Year() == y
	if tat[1].Season != y || tat[0].Episode != 1 || sameYear && tat[1].Episode != 2 {
		t.Fatalf("Nummern: S%dE%d, S%dE%d", tat[0].Season, tat[0].Episode, tat[1].Season, tat[1].Episode)
	}
	f := lib.Files(tat[1])[0]
	if !f.IsRemote() || f.Source() != "https://cdn.example.org/Tatort:_Der_Fall_B_hd.mp4" || f.Remote.Channel != "ARD" || f.Probe.Duration != 5300 {
		t.Fatalf("Datei: %+v %+v", f, f.Remote)
	}
	if tat[1].Meta == nil || tat[1].Meta.Source != "mediathek" || tat[1].Meta.Summary == "" || tat[1].Meta.Runtime != 88 {
		t.Fatalf("Meta: %+v", tat[1].Meta)
	}
	an := eps("Anstalt")
	if len(an) != 2 || an[0].Season != 12 || an[0].Episode != 7 || an[1].Episode != 8 || an[0].Title != "Die Anstalt vom 18. November" {
		t.Fatalf("Anstalt: %+v", an)
	}

	// Neue Folge: kommt hinten dran; Nummern aus dem Titel (Anstalt) bleiben
	mvw.mu.Lock()
	mvw.entries = append(mvw.entries, entry("ARD", "Tatort", "Tatort: Der Fall C", now-3600, 5400, true))
	mvw.mu.Unlock()
	m.Sync(ctx)
	tat = eps("Tatort")
	if len(tat) != 3 || tat[2].Title != "Der Fall C" || tat[0].Episode != 1 || tat[2].Season == tat[1].Season && tat[2].Episode != tat[1].Episode+1 {
		t.Fatalf("neue Folge: %+v", tat)
	}
	if an := eps("Anstalt"); an[0].Episode != 7 || an[1].Episode != 8 || lib.Files(an[0])[0].Remote.TagSeason != 12 {
		t.Fatalf("Anstalt nach Abgleich: %+v", an)
	}
	idA := tat[0].ID

	// Dienst nicht erreichbar: Folgen bleiben, Fehler im Status
	mvw.mu.Lock()
	mvw.fail = true
	mvw.mu.Unlock()
	m.Sync(ctx)
	if st := m.Status(); st.Episodes != 5 || st.Abos["a1"].Error == "" || len(st.Errors) != 2 {
		t.Fatalf("Fehler: %+v", st)
	}
	mvw.mu.Lock()
	mvw.fail = false
	// Folge A ist abgelaufen → verschwindet
	var keep []map[string]any
	for _, e := range mvw.entries {
		if !strings.HasPrefix(e["title"].(string), "Tatort: Der Fall A") {
			keep = append(keep, e)
		}
	}
	mvw.entries = keep
	mvw.mu.Unlock()
	m.Sync(ctx)
	if _, ok := lib.Item(idA); ok {
		t.Fatal("abgelaufene Folge noch da")
	}

	// Abo umbenennen: Folgen ziehen in die neue Serie um
	cfg.Mediathek.Abos[0].Name = "Tatort (ARD)"
	m.Sync(ctx)
	shows, _ = lib.Shows(&libID, 0, 0)
	names := []string{}
	for _, s := range shows {
		names = append(names, s.Title)
	}
	if len(shows) != 2 || len(eps("Tatort (ARD)")) != 2 {
		t.Fatalf("umbenannt: %v", names)
	}

	// Abo entfernt bzw. Mediathek aus: Folgen weg
	cfg.Mediathek.Abos = cfg.Mediathek.Abos[1:]
	m.Sync(ctx)
	if st := m.Status(); st.Episodes != 2 {
		t.Fatalf("nach Abo-Entfernen: %+v", st)
	}
	cfg.Mediathek.Enabled = false
	m.Sync(ctx)
	if st := m.Status(); st.Episodes != 0 {
		t.Fatalf("abgeschaltet: %+v", st)
	}
	if shows, _ := lib.Shows(&libID, 0, 0); len(shows) != 0 {
		t.Fatalf("Serien bleiben: %+v", shows)
	}
	// Anfragen: Thema und Sender, Mindestlänge in Sekunden
	if q := mvw.reqs[1]; len(q.Queries) != 2 || q.Queries[0].Query != "Tatort" || q.Queries[1].Query != "ARD" || q.DurationMin != 1200 || q.SortBy != "timestamp" {
		t.Fatalf("Anfrage: %+v", q)
	}
}

func TestExpandURL(t *testing.T) {
	if got := expandURL("https://a.example/video/x.mp4", "24|hd.mp4"); got != "https://a.example/video/hd.mp4" {
		t.Fatal(got)
	}
	if expandURL("https://a", "https://b/c.mp4") != "https://b/c.mp4" || expandURL("x", "99|y") != "" {
		t.Fatal("expandURL")
	}
}

// TestPartNumber: „Goldrausch (1)“ heißt „Goldrausch“; Teil 2 am Folgetag
// bleibt eine eigene Folge (keine Wiederholung).
func TestPartNumber(t *testing.T) {
	now := time.Now().Unix()
	mvw := &fakeMVW{entries: []map[string]any{
		entry("ZDF", "Die Bergretter", "Goldrausch (1)", now-2*86400, 2640, true),
		entry("ZDF", "Die Bergretter", "Goldrausch (2)", now-86400, 2640, true),
		entry("ZDF", "Die Bergretter", "Bergretter 2024 (S15/E03)", now-3*86400, 2640, true),
	}}
	srv := httptest.NewServer(mvw)
	defer srv.Close()
	cfg := config.Defaults()
	cfg.Mediathek = config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{{ID: "a1", Topic: "Die Bergretter"}}}
	lib, _ := library.Open(filepath.Join(t.TempDir(), "library.json"))
	m := New(func() config.Config { return cfg }, lib, "test")
	m.Client.API = srv.URL + "/api/query"
	m.Sync(context.Background())
	eps, _ := lib.Items(library.Query{Kind: "episode"})
	var titles []string
	for _, it := range eps {
		titles = append(titles, it.Title)
	}
	sort.Strings(titles)
	if got := strings.Join(titles, "|"); got != "Bergretter 2024|Goldrausch|Goldrausch" {
		t.Fatalf("Titel: %s", got)
	}
}
