package library

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// TestMediathekNumbering: Staffel/Folge je Serie einheitlich (Feldtest
// 0.7.0-0016: Bergretter mit „Staffel 18“ neben „Staffel 2025“, Teil 2 von
// „Aus Angst“ in anderer Staffel, Livestream als „Staffel 1970“; Feldtest
// 0.7.1: offizielle Nummern des ZDF statt Jahren).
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
		// meist ohne Staffel/Folge → Jahre
		{Abo: "b", Show: "Die Bergretter", Key: "1", Title: "Unter Verdacht", Season: 15, Episode: 1, Time: at("2025-01-09"), Duration: 5400, URL: "https://x.example/1.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "2", Title: "Filmriss", Time: at("2017-03-02"), Duration: 5400, URL: "https://x.example/2.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "3", Title: "Aus Angst", Part: 2, Time: at("2025-02-06"), Duration: 5400, URL: "https://x.example/3.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "4", Title: "Aus Angst", Part: 1, Time: at("2024-12-12"), Duration: 5400, URL: "https://x.example/4.mp4"},
		{Abo: "b", Show: "Die Bergretter", Key: "5", Title: "Späte Reue", Season: 15, Episode: 6, Time: at("2025-03-06"), Duration: 5400, URL: "https://x.example/5.mp4"},
		// alle mit Staffel/Folge aus dem Titel → so übernommen
		{Abo: "t", Show: "Terra X", Key: "13", Title: "Krank durch Krach", Season: 2026, Episode: 13, Time: at("2026-11-01"), Duration: 1800, URL: "https://x.example/13.mp4"},
		{Abo: "t", Show: "Terra X", Key: "12", Title: "Jahrhunderthitze", Season: 2026, Episode: 12, Time: at("2026-11-08"), Duration: 1800, URL: "https://x.example/12.mp4"},
		{Abo: "t", Show: "Terra X", Key: "2", Title: "Interview", Season: 2025, Episode: 2, Time: at("2026-01-03"), Duration: 1800, URL: "https://x.example/2b.mp4"},
		// offizielle Nummern (ZDF): später gesendete ältere Folge in ihrer
		// Staffel, doppelte Nummer ans Ende, Trailer ohne Nummer in Staffel 0
		{Abo: "z", Show: "Alpenwacht", Key: "1", Title: "Fehltritt", Season: 18, Episode: 2, Time: at("2026-11-08"), Duration: 5400, URL: "https://x.example/z1.mp4"},
		{Abo: "z", Show: "Alpenwacht", Key: "2", Title: "Stimmen", Season: 18, Episode: 1, Time: at("2026-11-01"), Duration: 5400, URL: "https://x.example/z2.mp4"},
		{Abo: "z", Show: "Alpenwacht", Key: "3", Title: "Freier Wille", Season: 17, Episode: 5, Time: at("2026-01-10"), Duration: 5400, URL: "https://x.example/z3.mp4"},
		{Abo: "z", Show: "Alpenwacht", Key: "4", Title: "Trailer", Time: at("2026-10-01"), Duration: 120, URL: "https://x.example/z4.mp4"},
		{Abo: "z", Show: "Alpenwacht", Key: "5", Title: "Fehltritt (neu)", Season: 18, Episode: 2, Time: at("2026-11-20"), Duration: 5400, URL: "https://x.example/z5.mp4"},
		// Livestream ohne Sendezeit
		{Abo: "h", Show: "HR", Key: "live", Channel: "HR", Title: "HR Livestream", URL: "https://x.example/hr/master.m3u8"},
	}
	ix.SyncMediathek(9000, es, map[string]bool{"b": true, "t": true, "h": true, "z": true}, map[string]bool{"b": true, "t": true, "h": true, "z": true})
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
	if got := list("Alpenwacht"); got != "S18E1 Stimmen|S18E2 Fehltritt|S18E3 Fehltritt (neu)|S17E5 Freier Wille|S0E1 Trailer|" {
		t.Fatalf("Alpenwacht: %s", got)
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
	ix.SyncMediathek(9000, es, map[string]bool{"b": true, "t": true, "h": true, "z": true}, map[string]bool{"b": true, "t": true, "h": true, "z": true})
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

// TestMediathekOrder: Reihenfolge von Hand – Platz setzen (die folgenden
// rücken weiter), nach oben/unten schieben, übersteht den Abgleich,
// zurücksetzen.
func TestMediathekOrder(t *testing.T) {
	ix, err := Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	day := func(d int) int64 { return time.Date(2026, 11, d, 20, 15, 0, 0, time.Local).Unix() }
	es := []MediathekEntry{
		{Abo: "a", Show: "Alpenwacht", Key: "1", Title: "Eins", Season: 18, Episode: 1, Time: day(1), URL: "https://x.example/1.mp4"},
		{Abo: "a", Show: "Alpenwacht", Key: "2", Title: "Zwei", Season: 18, Episode: 2, Time: day(8), URL: "https://x.example/2.mp4"},
		{Abo: "a", Show: "Alpenwacht", Key: "3", Title: "Drei", Season: 18, Episode: 3, Time: day(15), URL: "https://x.example/3.mp4"},
		{Abo: "a", Show: "Alpenwacht", Key: "4", Title: "Alt", Season: 17, Episode: 9, Time: day(20), URL: "https://x.example/4.mp4"},
		{Abo: "l", Show: "HR", Key: "live", Title: "HR Livestream", URL: "https://x.example/hr/master.m3u8"},
	}
	sync := func() {
		ix.SyncMediathek(9000, es, map[string]bool{"a": true, "l": true}, map[string]bool{"a": true, "l": true})
	}
	sync()
	list := func() string {
		t.Helper()
		items, _ := ix.Items(Query{Kind: "episode", Title: "Alpenwacht", SortBy: "season_desc"})
		out := ""
		for _, it := range items {
			if it.Show == "Alpenwacht" {
				out += fmt.Sprintf("S%dE%d %s|", it.Season, it.Episode, it.Title)
			}
		}
		return out
	}
	id := func(title string) int {
		t.Helper()
		items, _ := ix.Items(Query{Kind: "episode", Title: title})
		for _, it := range items {
			if it.Title == title {
				return it.ID
			}
		}
		t.Fatalf("%s fehlt", title)
		return 0
	}
	if got := list(); got != "S18E1 Eins|S18E2 Zwei|S18E3 Drei|S17E9 Alt|" {
		t.Fatalf("Start: %s", got)
	}
	// nach oben: tauscht mit der Nachbarfolge
	if ok, err := ix.MoveEpisode(id("Drei"), -1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := list(); got != "S18E1 Eins|S18E2 Drei|S18E3 Zwei|S17E9 Alt|" {
		t.Fatalf("hoch: %s", got)
	}
	if ok, _ := ix.MoveEpisode(id("Eins"), -1); ok {
		t.Fatal("ganz oben weiter hoch")
	}
	// Platz setzen: aus anderer Staffel an Stelle 1, die übrigen rücken weiter
	if err := ix.SetPlace(id("Alt"), 18, 1); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "S18E1 Alt|S18E2 Eins|S18E3 Drei|S18E4 Zwei|" {
		t.Fatalf("Platz: %s", got)
	}
	// nur bis zur nächsten Lücke
	if err := ix.SetPlace(id("Zwei"), 18, 9); err != nil {
		t.Fatal(err)
	}
	if err := ix.SetPlace(id("Eins"), 18, 3); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "S18E1 Alt|S18E3 Eins|S18E4 Drei|S18E9 Zwei|" {
		t.Fatalf("Lücke: %s", got)
	}
	// übersteht den Abgleich, auch mit neuer Folge auf belegtem Platz
	es = append(es, MediathekEntry{Abo: "a", Show: "Alpenwacht", Key: "5", Title: "Neu", Season: 18, Episode: 3, Time: day(22), URL: "https://x.example/5.mp4"})
	sync()
	if got := list(); got != "S18E1 Alt|S18E3 Eins|S18E4 Drei|S18E9 Zwei|S18E10 Neu|" {
		t.Fatalf("nach Abgleich: %s", got)
	}
	// Livestream und Senderliste lassen sich nicht verschieben
	if err := ix.SetPlace(id("HR Livestream"), 1, 1); err != ErrNotOrderable {
		t.Fatalf("Livestream: %v", err)
	}
	if err := ix.SetPlace(id("Neu"), 0, 0); err != ErrPlace {
		t.Fatalf("Folge 0: %v", err)
	}
	sh, _ := ix.Show(func() int { it, _ := ix.Item(id("Neu")); return it.ShowID }())
	if !ix.HasPins(sh.ID) {
		t.Fatal("HasPins")
	}
	if ok, err := ix.ResetOrder(sh.ID); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := list(); got != "S18E1 Eins|S18E2 Zwei|S18E3 Drei|S18E4 Neu|S17E9 Alt|" {
		t.Fatalf("zurückgesetzt: %s", got)
	}
}
