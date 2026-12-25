package mediathek

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

func TestLiveLogoNames(t *testing.T) {
	for in, want := range map[[2]string][]string{
		{"HR Livestream", "HR"}:              {"hr"},
		{"Livestream", "ZDF"}:                {"zdf"},
		{"Das Erste Livestream", "ARD"}:      {"ard", "das erste"},
		{"ARD Livestream", "ARD"}:            {"ard"},
		{"ARD ONE Livestream", "ARD"}:        {"one", "ard one", "ard"},
		{"ARD Tagesschau Livestream", "ARD"}: {"tagesschau24", "ard tagesschau", "ard"},
		{"ARD Alpha Livestream", "ARD"}:      {"ard alpha", "ard"},
		{"ARTE.FR Livestream", "ARTE.FR"}:    {"arte fr"},
		{"phoenix Livestream", "PHOENIX"}:    {"phoenix"},
		{"ZDFneo Livestream", "ZDF"}:         {"zdfneo", "zdf"},
		{"tagesschau24 Live", "ARD"}:         {"tagesschau24", "ard"},
		{"Livestream", ""}:                   nil,
		{"MDR Sachsen Livestream", "MDR"}:    {"mdr", "mdr sachsen"},
		{"MDR Thüringen Livestream", "MDR"}:  {"mdr thuringen", "mdr thueringen", "mdr"},
		{"rbb Berlin Livestream", "RBB"}:     {"rbb berlin", "rbb"},
		{"SWR BW Livestream HD", "SWR"}:      {"swr bw", "swr"},
		{"Radio Bremen TV Livestream", ""}:   {"radio bremen", "radio bremen tv"},
	} {
		if got := liveLogoNames(in[0], in[1]); !slices.Equal(got, want) {
			t.Errorf("%q/%q: %q, erwartet %q", in[0], in[1], got, want)
		}
	}
}

func TestLiveShowName(t *testing.T) {
	for _, c := range []struct {
		title string
		names []string
		want  string
	}{
		{"ARD Live", []string{"ARD Alpha Livestream", "ARD", "ARD ONE Livestream", "ARD"}, "ard"},
		{"MDR Live", []string{"MDR Sachsen Livestream", "MDR"}, "mdr"},
		{"3Sat Live", []string{"3Sat Livestream", "3Sat"}, "3sat"},
		{"RBTV Live", []string{"Radio Bremen Livestream", "Radio Bremen TV"}, ""},
		{"Livestreams", []string{"ZDF Livestream", "ZDF"}, ""},
		{"Meine Sender", []string{"ZDF Livestream", "ZDF"}, ""},
	} {
		if got := liveShowName(c.title, c.names); got != c.want {
			t.Errorf("%q: %q, erwartet %q", c.title, got, c.want)
		}
	}
}

// TestLiveLogos: Livestreams der TV-Mediathek bekommen das Senderlogo statt
// des Bildes der Sendungsseite (auch nach einem Update, wenn schon eins da
// ist); ohne Logo gar kein Bild (das der Seite zeigt oft die laufende
// Sendung). Serien nur aus Livestreams bekommen ein Logo als Plakat und
// Banner – das zum Namen der Serie („ARD Live“ → ARD), sonst das des ersten
// Senders, kein Mosaik.
func TestLiveLogos(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	logo := testPicture(t, 200, 100, true)
	jpg := testPicture(t, 1280, 720, false)
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/api/channels.json":
			_, _ = w.Write([]byte(testChannels))
		case "/api/logos.json":
			_, _ = w.Write([]byte(testLogos))
		case "/tv/germany/0_all_logos_mosaic.md":
			_, _ = w.Write([]byte("[hr]:hr-de.png\n[zdf]:zdf-de.png\n[ard]:ard-de.png\n[one]:one-de.png\n[tagesschau24]:tagesschau24-de.png\n"))
		case "/tv/germany/hr-de.png", "/tv/germany/zdf-de.png", "/tv/germany/ard-de.png", "/tv/germany/one-de.png", "/tv/germany/tagesschau24-de.png":
			_, _ = w.Write(logo)
		case "/live/xyz":
			fmt.Fprint(w, `<head><meta property="og:image" content="/bild/xyz.jpg"></head>`)
		case "/bild/xyz.jpg":
			_, _ = w.Write(jpg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	es := []library.MediathekEntry{
		{Abo: "a1", Show: "Livestream", Key: "h1", Title: "HR Livestream", Channel: "HR", Time: 3, URL: "https://example.org/hr/master.m3u8",
			Website: srv.URL + "/live/hr", Live: true},
		{Abo: "a1", Show: "Livestream", Key: "z1", Title: "Livestream", Channel: "ZDF", Time: 2, URL: "https://example.org/zdf/master.m3u8", Live: true},
		{Abo: "a1", Show: "Livestream", Key: "x1", Title: "XYZ Livestream", Channel: "XYZ", Time: 1, URL: "https://example.org/xyz/master.m3u8",
			Website: srv.URL + "/live/xyz", Live: true},
		{Abo: "a2", Show: "ARD Live", Key: "o1", Title: "ARD ONE Livestream", Channel: "ARD", Time: 2, URL: "https://example.org/one/master.m3u8", Live: true},
		{Abo: "a2", Show: "ARD Live", Key: "t1", Title: "ARD Tagesschau Livestream", Channel: "ARD", Time: 1, URL: "https://example.org/ts/master.m3u8", Live: true},
	}
	abos := map[string]bool{"a1": true, "a2": true}
	lib.SyncMediathek(config.MediathekLibraryID, es, abos, abos)
	byTitle := func() map[string]library.Item {
		items, _ := lib.Items(library.Query{Kind: "episode"})
		out := map[string]library.Item{}
		for _, it := range items {
			out[it.Title] = it
		}
		return out
	}
	// Bild der Sendungsseite aus einer früheren Version
	old := filepath.Join(dir, "img", "a1-h1.jpg")
	m0 := New(func() config.Config { return config.Config{} }, lib, "test")
	m0.ImageDir = filepath.Join(dir, "img")
	_ = os.MkdirAll(m0.ImageDir, 0o750)
	if p, err := m0.storeImage(context.Background(), jpg, strings.TrimSuffix(old, ".jpg"), ""); err != nil || p != old {
		t.Fatalf("Bild der Seite: %q %v", p, err)
	}
	lib.SetMediathekImages(map[int]string{byTitle()["HR Livestream"].FileIDs[0]: old})

	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ImageDir, m.AllowPrivate, m.LogoAPI, m.TVLogosBase = filepath.Join(dir, "img"), true, srv.URL+"/api", srv.URL+"/tv/"
	m.FFmpeg = func() string { return ff }
	m.imagePause = 0
	m.Images(context.Background())

	items := byTitle()
	for _, title := range []string{"HR Livestream", "Livestream"} {
		it := items[title]
		if it.Meta == nil || !library.ValidImage(it.Meta.Backdrop) || !library.LiveLogo(it.Meta.Backdrop) {
			t.Fatalf("%s: kein Senderlogo: %+v", title, it.Meta)
		}
	}
	if x := items["XYZ Livestream"]; x.Meta == nil || x.Meta.Backdrop != "" {
		t.Fatalf("XYZ: kein Bild erwartet: %+v", x.Meta)
	}
	if library.ValidImage(old) {
		t.Fatal("altes Bild der Seite nicht aufgeräumt")
	}
	sh, _ := lib.Show(items["HR Livestream"].ShowID)
	if !library.ValidImage(sh.ChannelPoster) || !library.ValidImage(sh.ChannelBackdrop) || sh.ChannelLogo != "" {
		t.Fatalf("Serie ohne Plakat/Banner aus den Logos: %+v", sh)
	}
	ard, _ := lib.Show(items["ARD ONE Livestream"].ShowID)
	if !library.LiveLogo(ard.ChannelLogo) || !library.ValidImage(ard.ChannelLogo) || !library.ValidImage(ard.ChannelPoster) {
		t.Fatalf("ARD Live: Logo zum Namen fehlt: %+v", ard)
	}
	// nach dem Abgleich mit neuem Schlüssel (Livestream, neues Datum): Logo bleibt
	for i := range es {
		if es[i].Key == "h1" {
			es[i].Key = "h2"
		}
	}
	lib.SyncMediathek(config.MediathekLibraryID, es, abos, abos)
	if it := byTitle()["HR Livestream"]; it.Meta == nil || !library.LiveLogo(it.Meta.Backdrop) || !library.ValidImage(it.Meta.Backdrop) {
		t.Fatalf("HR nach neuem Schlüssel: %+v", it.Meta)
	}
	// nächste Runde: nichts mehr zu tun (XYZ erst nach einer Stunde wieder)
	if ts := lib.MediathekImageTargets(time.Hour, time.Hour); len(ts) != 0 {
		t.Fatalf("Ziele: %+v", ts)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits["/live/hr"] != 0 || hits["/live/xyz"] != 0 || hits["/bild/xyz.jpg"] != 0 || hits["/tv/germany/ard-de.png"] != 1 ||
		hits["/tv/germany/one-de.png"] != 1 || hits["/tv/germany/tagesschau24-de.png"] != 1 {
		t.Fatalf("Abrufe: %v", hits)
	}
}

// TestLiveKeyStable: Livestreams behalten ihren Schlüssel, auch wenn die
// Mediathek das Datum täglich erneuert (sonst neue Folge, Bild weg).
func TestLiveKeyStable(t *testing.T) {
	a := config.MediathekAbo{ID: "a1", Topic: "Livestream", Channel: "HR"}
	mk := func(ts int64, url string, dur int) []Entry {
		return []Entry{{Channel: "HR", Topic: "Livestream", Title: "HR Livestream", Timestamp: ts, Duration: flexInt(dur), URLVideo: url}}
	}
	day := int64(86400)
	l1 := Select(mk(10*day, "https://example.org/hr/master.m3u8", 0), config.Mediathek{}, a, 0)
	l2 := Select(mk(12*day, "https://example.org/hr/master.m3u8", 0), config.Mediathek{}, a, 0)
	v1 := Select(mk(10*day, "https://example.org/hr/film.mp4", 600), config.Mediathek{}, a, 0)
	v2 := Select(mk(12*day, "https://example.org/hr/film.mp4", 600), config.Mediathek{}, a, 0)
	if len(l1) != 1 || len(l2) != 1 || l1[0].Key != l2[0].Key || len(v1) != 1 || len(v2) != 1 || v1[0].Key == v2[0].Key {
		t.Fatalf("Schlüssel: %+v %+v / %+v %+v", l1, l2, v1, v2)
	}
}
