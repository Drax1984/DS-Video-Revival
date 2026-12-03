package mediathek

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

const testList = "\xef\xbb\xbf#EXTM3U x-tvg-url=\"https://example.org/epg.xml\"\r\n" +
	"#EXTINF:-1 tvg-id=\"DasErste.de\" tvg-logo=\"https://example.org/logos/daserste.png\" group-title=\"Vollprogramm\",Das Erste HD\r\n" +
	"https://example.org/hls/daserste/master.m3u8\r\n" +
	"#EXTINF:-1 tvg-name=\"ZDF, Mainz\" group-title=\"Vollprogramm\",ZDF HD\n" +
	"#EXTVLCOPT:http-user-agent=Mozilla\n" +
	"https://example.org/hls/zdf/index.m3u8|User-Agent=Mozilla\n" +
	"#EXTINF:-1,Kabel über Router\n" +
	"rtsp://192.168.178.1:554/?avm=1&freq=330\n" +
	"#EXTINF:-1,Doppelt\n" +
	"https://example.org/hls/daserste/master.m3u8\n" +
	"#EXTINF:5400 tvg-logo=\"logo.png\",Film auf Abruf\n" +
	"https://example.org/vod/film.mp4\n" +
	"https://example.org/live/arte/master.m3u8\n"

func TestParseList(t *testing.T) {
	l, err := ParseList([]byte(testList))
	if err != nil {
		t.Fatal(err)
	}
	if l.Skipped != 2 || len(l.Entries) != 4 {
		t.Fatalf("%d Sender, %d übersprungen: %+v", len(l.Entries), l.Skipped, l.Entries)
	}
	want := []ListEntry{
		{Name: "Das Erste HD", URL: "https://example.org/hls/daserste/master.m3u8", Logo: "https://example.org/logos/daserste.png", Group: "Vollprogramm", Duration: -1},
		{Name: "ZDF HD", URL: "https://example.org/hls/zdf/index.m3u8", Group: "Vollprogramm", Duration: -1},
		{Name: "Film auf Abruf", URL: "https://example.org/vod/film.mp4", Duration: 5400}, // relatives Logo verworfen
		{Name: "arte", URL: "https://example.org/live/arte/master.m3u8", Duration: -1},
	}
	for i, w := range want {
		if l.Entries[i] != w {
			t.Errorf("Sender %d: %+v, erwartet %+v", i, l.Entries[i], w)
		}
	}
	// Latin-1
	if l, err := ParseList([]byte("#EXTM3U\n#EXTINF:-1,M\xfcnchen TV\nhttp://example.org/m.m3u8\n")); err != nil || l.Entries[0].Name != "München TV" {
		t.Fatalf("Latin-1: %+v %v", l, err)
	}
	// Fehler
	for in, want := range map[string]error{
		"":          ErrNoList,
		"<html>":    ErrEmptyList,
		"#EXTM3U\n": ErrNoList,
		"#EXTM3U\n#EXTINF:-1,Kabel\nrtsp://192.168.178.1/x\n":                        ErrEmptyList,
		"#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6.0,\nseg1.ts\n":                  ErrHLSStream,
		"#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nhttps://example.org/a/index.m3u8\n": ErrHLSStream,
	} {
		if _, err := ParseList([]byte(in)); !errors.Is(err, want) {
			t.Errorf("%q: %v, erwartet %v", in, err, want)
		}
	}
	// Grenze
	var b strings.Builder
	for i := 0; i < MaxListEntries+5; i++ {
		b.WriteString("#EXTINF:-1,S\nhttps://example.org/s/" + strconv.Itoa(i) + ".m3u8\n")
	}
	if l, err := ParseList([]byte(b.String())); err != nil || len(l.Entries) != MaxListEntries || l.Cut != 5 {
		t.Fatalf("Grenze: %d Sender, %d abgeschnitten, %v", len(l.Entries), l.Cut, err)
	}
}

// TestPlaylistAbo: eine hochgeladene Senderliste erscheint als Serie mit dem
// gewählten Namen, die Sender in der Reihenfolge der Liste; nach dem Ersetzen
// der Liste gilt die neue Reihenfolge, fehlende Sender verschwinden.
// Livestreams speichern keine Position, die Serie wird nicht in den
// Metadaten gesucht.
func TestPlaylistAbo(t *testing.T) {
	dir := t.TempDir()
	lib, err := library.Open(filepath.Join(dir, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	lists := filepath.Join(dir, "playlists")
	_ = os.MkdirAll(lists, 0o750)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(lists, name), []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	write("liste-1.m3u8", testList)
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{
		{ID: "a1", Name: "Live-TV", Topic: "senderliste", Playlist: "liste-1.m3u8"},
	}}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ListDir = lists
	m.LogoAPI, m.TVLogosBase = "http://127.0.0.1:1/", "http://127.0.0.1:1/" // kein Netz im Test
	mtLib := config.MediathekLibraryID
	m.Sync(context.Background())
	if st := m.Status(); st.Abos["a1"].Count != 4 || st.Abos["a1"].Error != "" {
		t.Fatalf("Status: %+v", st)
	}
	order := func() []string {
		t.Helper()
		shows, _ := lib.Items(library.Query{Kind: "episode", LibraryID: &mtLib})
		out := make([]string, len(shows))
		for _, it := range shows {
			if it.Show != "Live-TV" || it.Season != 1 || it.Episode < 1 || it.Episode > len(shows) || out[it.Episode-1] != "" {
				t.Fatalf("Folge %+v", it)
			}
			out[it.Episode-1] = it.Title
		}
		// Weboberfläche, DS video und Jellyfin: Mediathek „neueste zuerst“
		byAdded, _ := lib.Items(library.Query{Kind: "episode", LibraryID: &mtLib, SortBy: "added", Desc: true})
		for i, it := range byAdded {
			if it.Title != out[i] {
				t.Fatalf("neueste zuerst: Platz %d ist %q statt %q", i+1, it.Title, out[i])
			}
		}
		return out
	}
	if got := strings.Join(order(), "|"); got != "Das Erste HD|ZDF HD|Film auf Abruf|arte" {
		t.Fatalf("Reihenfolge: %s", got)
	}
	eps, _ := lib.Items(library.Query{Kind: "episode", Title: "Das Erste HD"})
	f, _ := lib.File(eps[0].FileIDs[0])
	if !f.IsLive() || f.Remote.Logo != "https://example.org/logos/daserste.png" || !f.Remote.List {
		t.Fatalf("Datei: %+v", f.Remote)
	}
	vod, _ := lib.Items(library.Query{Kind: "episode", Title: "Film auf Abruf"})
	if vf, _ := lib.File(vod[0].FileIDs[0]); vf.IsLive() {
		t.Fatal("Film auf Abruf gilt als Livestream")
	}
	for _, mt := range lib.MetaTargets(0) {
		if mt.Kind == "show" && mt.Title == "Live-TV" {
			t.Fatal("Serie der Senderliste wird in den Metadaten gesucht")
		}
	}
	// Bilder: alle Sender (Logo aus der Liste, sonst nach Name/Adresse)
	imgs := lib.MediathekImageTargets(0, 0)
	if len(imgs) != 4 {
		t.Fatalf("Bilder: %+v", imgs)
	}
	for _, im := range imgs {
		if !im.List || im.Title == "" || im.URL == "" || (im.Title == "Das Erste HD") != (im.Logo == "https://example.org/logos/daserste.png") {
			t.Fatalf("Bild: %+v", im)
		}
	}

	// Liste ersetzen: neue Reihenfolge, ZDF fehlt, Filter „Titel enthält“
	write("liste-2.m3u8", "#EXTM3U\n#EXTINF:-1,arte HD\nhttps://example.org/live/arte/master.m3u8\n"+
		"#EXTINF:-1,Das Erste HD\nhttps://example.org/hls/daserste/master.m3u8\n#EXTINF:-1,KiKA\nhttps://example.org/hls/kika/master.m3u8\n")
	cfg.Mediathek.Abos[0].Playlist = "liste-2.m3u8"
	cfg.Mediathek.Abos[0].Title = "HD"
	m.Sync(context.Background())
	if got := strings.Join(order(), "|"); got != "arte HD|Das Erste HD" {
		t.Fatalf("nach dem Ersetzen: %s", got)
	}

	// Liste fehlt: Fehler, Sender bleiben
	cfg.Mediathek.Abos[0].Playlist = "liste-3.m3u8"
	m.Sync(context.Background())
	if st := m.Status(); st.Abos["a1"].Error == "" || st.Abos["a1"].Count != 2 {
		t.Fatalf("fehlende Liste: %+v", st.Abos["a1"])
	}
	// Abo entfernt: Sender weg
	cfg.Mediathek.Abos = nil
	m.Sync(context.Background())
	if eps, _ := lib.Items(library.Query{Kind: "episode", LibraryID: &mtLib}); len(eps) != 0 {
		t.Fatalf("%d Folgen nach dem Entfernen", len(eps))
	}
}

// TestPlaylistLogo: das Logo eines Senders wird mittig auf ein dunkles
// 16:9-Bild gesetzt und als Vorschaubild der Folge gezeigt.
func TestPlaylistLogo(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	logo := testPicture(t, 200, 80, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logo)
	}))
	defer srv.Close()
	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Live-TV", Key: "l1", Title: "Das Erste HD",
		Season: 1, Episode: 1, Time: 1, URL: "https://example.org/a/master.m3u8", Logo: srv.URL + "/logo.png", Live: true, List: true}},
		map[string]bool{"a1": true}, map[string]bool{"a1": true})
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ImageDir, m.AllowPrivate, m.imagePause = filepath.Join(dir, "img"), true, 0
	m.FFmpeg = func() string { return ff }
	m.Images(context.Background())
	eps, _ := lib.Items(library.Query{Kind: "episode", Title: "Das Erste HD"})
	if len(eps) != 1 || eps[0].Meta == nil || eps[0].Meta.Backdrop == "" {
		t.Fatalf("kein Vorschaubild: %+v", eps)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", eps[0].Meta.Backdrop).Output()
	if err != nil || strings.TrimSpace(string(out)) != "960,540" {
		t.Fatalf("Bild: %q %v", out, err)
	}
}
