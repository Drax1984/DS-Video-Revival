package library

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// TestMediathekNumbering: Staffel/Folge je Serie einheitlich (Feldtest
// 0.7.0-0016: Bergretter mit „Staffel 18“ neben „Staffel 2025“, Teil 2 von
// „Aus Angst“ in anderer Staffel, Livestream als „Staffel 1970“).
func TestMediathekNumbering(t *testing.T) {
	ix, err := Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) int64 {
		tm, err := time.ParseInLocation("2006-01-02", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return tm.Unix()
	}
	es := []MediathekEntry{
		// gemischt: mit und ohne Staffel/Folge im Titel → Jahre
		{Abo: "b", Show: "Die Bergretter", Key: "1", Title: "Unter Verdacht", Season: 15, Episode: 1, Time: at("2025-01-09"), Duration: 5400, URL: "https://x.example/1.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "2", Title: "Filmriss", Time: at("2017-03-02"), Duration: 5400, URL: "https://x.example/2.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "3", Title: "Aus Angst", Part: 2, Time: at("2025-02-06"), Duration: 5400, URL: "https://x.example/3.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "4", Title: "Aus Angst", Part: 1, Season: 15, Episode: 3, Time: at("2024-12-12"), Duration: 5400, URL: "https://x.example/4.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "5", Title: "Späte Reue", Season: 15, Episode: 6, Time: at("2025-03-06"), Duration: 5400, URL: "https://x.example/5.mp4"},
		// alle mit Staffel/Folge aus dem Titel → so übernommen
		{Abo: "t", Show: "Terra X", Key: "13", Title: "Krank durch Krach", Season: 2026, Episode: 13, Time: at("2026-11-01"), Duration: 1800, URL: "https://x.example/13.mp4"},
		{Abo: "t", Show: "Terra X", Key: "12", Title: "Jahrhunderthitze", Season: 2026, Episode: 12, Time: at("2026-11-08"), Duration: 1800, URL: "https://x.example/12.mp4"},
		{Abo: "t", Show: "Terra X", Key: "2", Title: "Interview", Season: 2025, Episode: 2, Time: at("2026-01-03"), Duration: 1800, URL: "https://x.example/2b.mp4"},
		// Livestream ohne Sendezeit
		{Abo: "h", Show: "HR", Key: "live", Channel: "HR", Title: "HR Livestream", URL: "https://x.example/hr/master.m3u8"},
	}
	ix.SyncMediathek(9000, es, map[string]bool{"b": true, "t": true, "h": true}, map[string]bool{"b": true, "t": true, "h": true})
	list := func(show string) string {
		t.Helper()
		items, _ := ix.Items(Query{Kind: "episode", Title: show, SortBy: "season_desc"})
		out := ""
		for _, it := range items {
			if it.Show == show {
				out += fmt.Sprintf("S%dE%d %s|", it.Season, it.Episode, it.Title)
			}
		}
		return out
	}
	if got := list("Die Bergretter"); got != "S2025E1 Unter Verdacht|S2025E2 Späte Reue|S2024E1 Aus Angst|S2024E2 Aus Angst|S2017E1 Filmriss|" {
		t.Fatalf("Bergretter: %s", got)
	}
	if got := list("Terra X"); got != "S2026E12 Jahrhunderthitze|S2026E13 Krank durch Krach|S2025E2 Interview|" {
		t.Fatalf("Terra X: %s", got)
	}
	items, _ := ix.Items(Query{Kind: "episode", Title: "HR Livestream"})
	if len(items) != 1 || items[0].Season != 0 || items[0].Episode != 1 || !ix.NoNumber(items[0]) {
		t.Fatalf("Livestream: %+v", items)
	}
	// Teil 2 = zweite Folge desselben Jahres, direkt nach Teil 1
	aus, _ := ix.Items(Query{Kind: "episode", Title: "Aus Angst"})
	if len(aus) != 2 || aus[0].Season != aus[1].Season || aus[1].Episode != aus[0].Episode+1 {
		t.Fatalf("Mehrteiler: %+v", aus)
	}
	// nächster Abgleich ohne Änderung: Nummern bleiben, nichts doppelt
	ix.SyncMediathek(9000, es, map[string]bool{"b": true, "t": true, "h": true}, map[string]bool{"b": true, "t": true, "h": true})
	if got := list("Die Bergretter"); got != "S2025E1 Unter Verdacht|S2025E2 Späte Reue|S2024E1 Aus Angst|S2024E2 Aus Angst|S2017E1 Filmriss|" {
		t.Fatalf("Bergretter, zweiter Abgleich: %s", got)
	}
}

// TestEdit: Angaben von Hand gelten in Info(), überstehen neue Metadaten und
// werden automatisch, wenn sie den automatischen gleichen.
func TestEdit(t *testing.T) {
	ix, err := Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	ix.SyncMediathek(9000, []MediathekEntry{{Abo: "a", Show: "Tatort", Key: "1", Title: "Der Fall", Summary: "aus der Mediathek",
		Time: time.Date(2024, 5, 1, 20, 15, 0, 0, time.Local).Unix(), Duration: 5400, URL: "https://x.example/1.mp4"}},
		map[string]bool{"a": true}, map[string]bool{"a": true})
	items, _ := ix.Items(Query{Kind: "episode"})
	id := items[0].ID
	if !ix.SetEdit("episode", id, EditInput{Title: "Der Fall", Year: 2019, Summary: "  Eigene Beschreibung ", Actors: []string{"Anna A", " anna a", "", "Ben B"}}) {
		t.Fatal("SetEdit")
	}
	it, _ := ix.Item(id)
	m := it.Info()
	if it.CustomTitle != "" || m.Summary != "Eigene Beschreibung" || m.Released != "2019-01-01" || len(m.Actors) != 2 || it.Meta.Summary != "aus der Mediathek" {
		t.Fatalf("Info: %+v / %+v / %q", m, it.Meta, it.CustomTitle)
	}
	// neuer Abgleich ersetzt Meta, die Angaben bleiben
	ix.SyncMediathek(9000, []MediathekEntry{{Abo: "a", Show: "Tatort", Key: "1", Title: "Der Fall", Summary: "neu",
		Time: time.Date(2024, 5, 1, 20, 15, 0, 0, time.Local).Unix(), Duration: 5400, URL: "https://x.example/1.mp4"}},
		map[string]bool{"a": true}, map[string]bool{"a": true})
	it, _ = ix.Item(id)
	if it.Info().Summary != "Eigene Beschreibung" || it.Meta.Summary != "neu" {
		t.Fatalf("nach Abgleich: %+v", it.Info())
	}
	// unverändert zurückgeschickt (= automatisch) → wieder automatisch
	a := it.AutoInfo()
	ix.SetEdit("episode", id, EditInput{Title: a.Title, Year: a.Year, Summary: a.Summary, Actors: a.Actors})
	if it, _ = ix.Item(id); it.Edit != nil || it.CustomTitle != "" || it.Info().Summary != "neu" || a.Year != 2024 {
		t.Fatalf("automatisch: %+v %+v", it.Edit, a)
	}
	// Serie ohne Metadaten: Angaben von Hand ergeben Metadaten
	shows, _ := ix.Shows(nil, 0, 0)
	ix.SetEdit("tvshow", shows[0].ID, EditInput{Title: "Tatort (ARD)", Summary: "Krimireihe"})
	sh, _ := ix.Show(shows[0].ID)
	if sh.DisplayTitle() != "Tatort (ARD)" || sh.Info() == nil || sh.Info().Summary != "Krimireihe" {
		t.Fatalf("Serie: %+v %+v", sh, sh.Info())
	}
}
