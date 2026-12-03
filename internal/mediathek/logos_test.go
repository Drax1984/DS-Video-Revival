package mediathek

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// Ausschnitt im Format der iptv-org-API (channels.json, logos.json).
const testChannels = `[
 {"id":"ProSieben.de","name":"ProSieben","alt_names":["Pro7"],"country":"DE","closed":null},
 {"id":"kabeleins.de","name":"kabel eins","alt_names":[],"country":"DE","closed":null},
 {"id":"WDRFernsehen.de","name":"WDR Fernsehen","alt_names":[],"country":"DE","closed":null},
 {"id":"SWRFernsehenBadenWurttemberg.de","name":"SWR Fernsehen Baden-Wurttemberg","alt_names":["SWR Fernsehen BW"],"country":"DE","closed":null},
 {"id":"SkySport1.de","name":"Sky Sport 1","alt_names":[],"country":"DE","closed":null},
 {"id":"RTL.lu","name":"RTL","alt_names":[],"country":"LU","closed":null},
 {"id":"RTL.de","name":"RTL","alt_names":["RTL Television"],"country":"DE","closed":null},
 {"id":"ntv.de","name":"n-tv","alt_names":[],"country":"DE","closed":null},
 {"id":"Alt.de","name":"Alter Sender","alt_names":[],"country":"DE","closed":"2019-01-01"},
 {"id":"OhneLogo.de","name":"Ohne Logo","alt_names":[],"country":"DE","closed":null}
]`

const testLogos = `[
 {"channel":"ProSieben.de","feed":null,"in_use":true,"tags":[],"width":100,"height":100,"format":"SVG","url":"https://logos.example/p7.svg"},
 {"channel":"ProSieben.de","feed":null,"in_use":true,"tags":[],"width":500,"height":500,"format":"PNG","url":"https://logos.example/p7.png"},
 {"channel":"ProSieben.de","feed":"SD","in_use":true,"tags":[],"width":900,"height":900,"format":"PNG","url":"https://logos.example/p7-feed.png"},
 {"channel":"kabeleins.de","feed":null,"in_use":true,"tags":[],"width":400,"height":300,"format":"PNG","url":"https://logos.example/k1.png"},
 {"channel":"WDRFernsehen.de","feed":null,"in_use":true,"tags":[],"width":400,"height":300,"format":"PNG","url":"https://logos.example/wdr.png"},
 {"channel":"SWRFernsehenBadenWurttemberg.de","feed":null,"in_use":true,"tags":[],"width":400,"height":300,"format":"JPEG","url":"https://logos.example/swr.jpg"},
 {"channel":"SkySport1.de","feed":null,"in_use":true,"tags":[],"width":400,"height":300,"format":"PNG","url":"https://logos.example/sky1.png"},
 {"channel":"RTL.lu","feed":null,"in_use":true,"tags":[],"width":900,"height":900,"format":"PNG","url":"https://logos.example/rtl-lu.png"},
 {"channel":"RTL.de","feed":null,"in_use":true,"tags":[],"width":400,"height":100,"format":"PNG","url":"https://logos.example/rtl.png"},
 {"channel":"ntv.de","feed":null,"in_use":true,"tags":[],"width":400,"height":300,"format":"WebP","url":"https://logos.example/ntv.webp"},
 {"channel":"Alt.de","feed":null,"in_use":false,"tags":[],"width":400,"height":300,"format":"PNG","url":"https://logos.example/alt.png"}
]`

// Ausschnitt aus tv-logo/tv-logos, countries/germany/0_all_logos_mosaic.md.
const testMosaic = `# Germany

| ![pro-sieben] | ![pro-sieben-hd] |
|:---:|:---:|

[pro-sieben]:pro-sieben-de.png
[pro-sieben-hd]:hd/pro-sieben-hd-de.png
[rtl-zwei-hd]:hd/rtl-zwei-hd-de.png
[servus-tv]:servus-tv-de.png
[national-geographic-hd]:hd/national-geographic-hd-de.png
[orf2]:../austria/orf2-at.png
`

// TestTVLogos: Logos von tv-logos nach dem Namen, bei „HD“ die HD-Fassung zuerst.
func TestTVLogos(t *testing.T) {
	ix := &logoIndex{TV: map[string]tvLogo{}}
	addTVLogos(ix, []byte(testMosaic), "https://x/germany/")
	for name, want := range map[string]string{
		"ProSieben HD":            "https://x/germany/hd/pro-sieben-hd-de.png https://x/germany/pro-sieben-de.png",
		"Pro 7":                   "https://x/germany/pro-sieben-de.png https://x/germany/hd/pro-sieben-hd-de.png",
		"RTLZWEI HD":              "https://x/germany/hd/rtl-zwei-hd-de.png",
		"ServusTV HD Deutschland": "https://x/germany/servus-tv-de.png",
		"NatGeo HD":               "https://x/germany/hd/national-geographic-hd-de.png",
		"ORF2W HD":                "", // „..“ im Pfad abgelehnt
		"IPcam Wohnzimmer":        "",
	} {
		if got := strings.Join(ix.candidates(name), " "); got != want {
			t.Errorf("%q: %q, erwartet %q", name, got, want)
		}
	}
}

func TestLogoIndex(t *testing.T) {
	ix, err := buildLogoIndex(strings.NewReader(testChannels), strings.NewReader(testLogos))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"ProSieben HD": "https://logos.example/p7.png", "Pro 7 HD": "https://logos.example/p7.png",
		"DE: PRO 7 HD": "https://logos.example/p7.png", "Pro7 (Backup)": "https://logos.example/p7.png",
		"Kabel 1 HD": "https://logos.example/k1.png", "kabel eins": "https://logos.example/k1.png",
		"WDR HD Köln": "https://logos.example/wdr.png", "SWR BW HD": "https://logos.example/swr.jpg",
		"RTL HD": "https://logos.example/rtl.png", "n-tv": "https://logos.example/ntv.webp",
		"Sky Sport 1 HD": "https://logos.example/sky1.png",
		"Sky Sport 2 HD": "", // Nummer zählt
		"Alter Sender":   "", // eingestellt
		"Ohne Logo":      "",
		"Unbekannt TV":   "",
	} {
		if got := ix.lookup(name); got != want {
			t.Errorf("%q: %q, erwartet %q", name, got, want)
		}
	}
}

// TestPlaylistLogoByName: Sender bekommen der Reihe nach das Logo aus der
// Liste, das Picon des Receivers, dann Logos nach dem Namen (tv-logos vor
// iptv-org); die Senderdatenbank wird einmal geladen und zwischengespeichert.
func TestPlaylistLogoByName(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/channels.json":
			_, _ = w.Write([]byte(testChannels))
		case "/api/logos.json":
			_, _ = w.Write([]byte(testLogos))
		case "/tv/germany/0_all_logos_mosaic.md":
			_, _ = w.Write([]byte(testMosaic))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	lists := filepath.Join(dir, "playlists")
	_ = os.MkdirAll(lists, 0o750)
	_ = os.WriteFile(filepath.Join(lists, "liste-1.m3u"), []byte("#EXTM3U\n#EXTINF:-1,Pro 7 HD\nhttp://192.168.178.20:8001/1:0:19:EF10:421:1:C00000:0:0:0:\n"+
		"#EXTINF:-1 tvg-logo=\"https://eigen.example/rtl.png\",RTL HD\nhttp://192.168.178.20:8001/1:0:19:2B66:3F3:1:C00000:0:0:0:\n"+
		"#EXTINF:-1,Kanal Unbekannt\nhttp://192.168.178.20:8001/1:0:1:1:1:1:C00000:0:0:0:\n"), 0o640)
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{{ID: "a1", Topic: "receiver", Playlist: "liste-1.m3u"}}}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ListDir, m.LogoAPI, m.LogoIndexFile, m.AllowPrivate = lists, api.URL+"/api", filepath.Join(dir, "cache", "senderlogos.json"), true
	m.TVLogosBase = api.URL + "/tv/"
	m.Sync(context.Background())
	if n := calls.Load(); n != 0 {
		t.Fatalf("Abgleich lädt die Senderdatenbank (%d Abrufe)", n)
	}
	targets := map[string]library.MediathekImage{}
	for _, im := range lib.MediathekImageTargets(0, 0) {
		targets[im.Title] = im
	}
	ix := m.logos(context.Background())
	urls := func(title string) string {
		t.Helper()
		im, ok := targets[title]
		if !ok {
			t.Fatalf("%s: kein Ziel", title)
		}
		own, _ := listLogoURLs(im, "")
		return strings.Join(append(own, namedLogoURLs(ix, im.Title)...), " ")
	}
	// Receiver-Strom: zuerst die Picons des Receivers, dann nach dem Namen
	if got := urls("Pro 7 HD"); got != "http://192.168.178.20/picon/1_0_19_EF10_421_1_C00000_0_0_0.png http://192.168.178.20/picon/1_0_1_EF10_421_1_C00000_0_0_0.png "+
		"http://192.168.178.20/picon/pro7hd.png "+api.URL+"/tv/germany/hd/pro-sieben-hd-de.png "+api.URL+"/tv/germany/pro-sieben-de.png https://logos.example/p7.png" {
		t.Errorf("Pro 7 HD: %q", got)
	}
	// Logo aus der Liste zuerst, Picon und Name als Ersatz
	if got := urls("RTL HD"); !strings.HasPrefix(got, "https://eigen.example/rtl.png http://192.168.178.20/picon/1_0_19_2B66_3F3_1_C00000_0_0_0.png ") ||
		!strings.HasSuffix(got, " https://logos.example/rtl.png") {
		t.Errorf("RTL HD: %q", got)
	}
	if got := urls("Kanal Unbekannt"); got != "http://192.168.178.20/picon/1_0_1_1_1_1_C00000_0_0_0.png http://192.168.178.20/picon/kanalunbekannt.png" {
		t.Errorf("Unbekannt: %q", got)
	}
	if _, err := os.Stat(m.LogoIndexFile); err != nil {
		t.Fatal("Index nicht gespeichert")
	}
	// erneut und neuer Manager: Index aus Speicher bzw. Datei
	m.logos(context.Background())
	m2 := New(func() config.Config { return cfg }, lib, "test")
	m2.ListDir, m2.LogoAPI, m2.LogoIndexFile, m2.TVLogosBase = lists, api.URL+"/api", m.LogoIndexFile, api.URL+"/tv/"
	if m2.logos(context.Background()) == nil {
		t.Fatal("Index aus der Datei fehlt")
	}
	if n := int(calls.Load()); n != 2+len(tvLogoCountries) {
		t.Fatalf("%d Abrufe, erwartet %d", n, 2+len(tvLogoCountries))
	}
}

// TestTVLogosMirror: Logos von tv-logos auch über jsDelivr – nach den
// Adressen von raw.githubusercontent.com, vor iptv-org.
func TestTVLogosMirror(t *testing.T) {
	ix := &logoIndex{Version: logoIndexVersion, Logos: map[string]string{"prosieben": "https://logos.example/p7.png", "pro7": "https://logos.example/p7.png"}, TV: map[string]tvLogo{}}
	addTVLogos(ix, []byte(testMosaic), TVLogosBase+"germany/")
	got := namedLogoURLs(ix, "ProSieben HD")
	want := []string{
		"https://raw.githubusercontent.com/tv-logo/tv-logos/main/countries/germany/hd/pro-sieben-hd-de.png",
		"https://raw.githubusercontent.com/tv-logo/tv-logos/main/countries/germany/pro-sieben-de.png",
		"https://cdn.jsdelivr.net/gh/tv-logo/tv-logos@main/countries/germany/hd/pro-sieben-hd-de.png",
		"https://cdn.jsdelivr.net/gh/tv-logo/tv-logos@main/countries/germany/pro-sieben-de.png",
		"https://logos.example/p7.png",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("Adressen:\n%s", strings.Join(got, "\n"))
	}
	if tvLogosMirror("https://logos.example/p7.png") != "" {
		t.Fatal("fremde Adresse gespiegelt")
	}
}

func TestLogoDark(t *testing.T) {
	enc := func(c color.Color) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
		for y := 5; y < 15; y++ {
			for x := 5; x < 35; x++ {
				img.Set(x, y, c) // Rest durchsichtig
			}
		}
		var b bytes.Buffer
		_ = png.Encode(&b, img)
		return b.Bytes()
	}
	if !logoDark(enc(color.NRGBA{10, 10, 10, 255})) || logoDark(enc(color.NRGBA{250, 250, 250, 255})) || logoDark(enc(color.NRGBA{230, 30, 40, 255})) {
		t.Fatal("Helligkeit falsch erkannt")
	}
	if !strings.Contains(logoFilter(enc(color.Black), false), "0xe9ecef") || !strings.Contains(logoFilter([]byte("kein Bild"), false), "0x1f2630") ||
		!strings.Contains(logoFilter(enc(color.Black), true), "0x1f2630") {
		t.Fatal("Hintergrund")
	}
}

// TestReceiverPicon: Picon vom Receiver (OpenWebif /picon/…); fehlt die
// Datei mit Diensttyp 19, gilt die mit Typ 1. Ohne Picon: Logo nach dem Namen.
func TestReceiverPicon(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 220, 132)))
	picon := b.Bytes()
	var asked []string
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.URL.Path == "/picon/1_0_1_EF10_421_1_C00000_0_0_0.png" || r.URL.Path == "/logo.png" {
			_, _ = w.Write(picon)
			return
		}
		http.NotFound(w, r)
	}))
	defer box.Close()
	host := strings.TrimPrefix(box.URL, "http://")
	urls := e2PiconURLs("http://"+host+"/1:0:19:EF10:421:1:C00000:0:0:0:", "ProSieben HD", "")
	if len(urls) != 3 || urls[2] != "http://127.0.0.1/picon/prosiebenhd.png" {
		t.Fatalf("Adressen: %v", urls)
	}
	// Testserver: Port behalten
	for i := range urls {
		urls[i] = strings.Replace(urls[i], "http://127.0.0.1/", box.URL+"/", 1)
	}
	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{
		{Abo: "a1", Show: "Live-TV", Key: "l1", Title: "ProSieben HD", Season: 1, Episode: 1, Time: 2, URL: "http://box:8001/x", Logo: strings.Join(urls, " "), Live: true, List: true},
		{Abo: "a1", Show: "Live-TV", Key: "l2", Title: "Ohne Picon", Season: 1, Episode: 2, Time: 1, URL: "http://box:8001/y",
			Logo: box.URL + "/picon/fehlt.png " + box.URL + "/logo.png", Live: true, List: true},
	}, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ImageDir, m.imagePause = filepath.Join(dir, "img"), 0
	m.LogoAPI, m.TVLogosBase = "http://127.0.0.1:1/", "http://127.0.0.1:1/" // kein Netz im Test
	m.FFmpeg = func() string { return ff }
	m.Images(context.Background()) // ohne AllowPrivate: Senderliste darf ins Heimnetz
	if n := lib.MediathekImageCount()["a1"]; n != 2 {
		t.Fatalf("%d von 2 Sendern mit Bild, abgefragt: %v", n, asked)
	}
}

// TestLogoDeadHost: Antwortet der Receiver nicht, kommen die Logos aus dem
// Internet trotzdem an – der Receiver wird nach dem ersten Versuch
// übersprungen (früher verbrauchten die Picon-Versuche die ganze Wartezeit je
// Sender, kein Logo kam an). Der Grund steht im Status des Abos.
func TestLogoDeadHost(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0") // nimmt an, antwortet nie
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 100, 60)))
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(b.Bytes()) }))
	defer good.Close()
	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	var es []library.MediathekEntry
	for i := 0; i < 5; i++ {
		es = append(es, library.MediathekEntry{Abo: "a1", Show: "Live-TV", Key: "l" + strconv.Itoa(i), Title: "Sender " + strconv.Itoa(i), Season: 1, Episode: i + 1,
			Time: int64(10 - i), URL: "http://box:8001/x", Logo: "http://" + ln.Addr().String() + "/picon/" + strconv.Itoa(i) + ".png " + good.URL + "/" + strconv.Itoa(i) + ".png",
			Live: true, List: true})
	}
	es = append(es, library.MediathekEntry{Abo: "a1", Show: "Live-TV", Key: "l9", Title: "IPcam", Season: 1, Episode: 9, Time: 1, URL: "http://cam/x",
		Logo: "http://" + ln.Addr().String() + "/picon/ipcam.png", Live: true, List: true})
	lib.SyncMediathek(config.MediathekLibraryID, es, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ImageDir = filepath.Join(dir, "img")
	m.LogoAPI, m.TVLogosBase = "http://127.0.0.1:1/", "http://127.0.0.1:1/" // kein Netz im Test
	m.FFmpeg = func() string { return ff }
	start := time.Now()
	m.Images(context.Background())
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("%.0f s für 6 Sender", d.Seconds())
	}
	st := m.Status().Abos["a1"]
	if st.Logos != 5 || !strings.Contains(st.LogoError, "nicht erreichbar") {
		t.Fatalf("Status: %+v", st)
	}
}

// TestLogoFallback: Scheitert das Logo aus der Liste (z.B. Picon-Adresse des
// Receivers mit Anmeldung), gilt das Logo nach dem Namen; eine von Hand
// zugeordnete Folge bekommt es trotzdem als Bild. Ohne Senderdatenbank steht
// der Grund im Status des Abos.
func TestLogoFallback(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 100, 60)))
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/api/channels.json":
			_, _ = w.Write([]byte(testChannels))
		case "/api/logos.json":
			_, _ = w.Write([]byte(testLogos))
		case "/tv/germany/0_all_logos_mosaic.md":
			_, _ = w.Write([]byte(testMosaic))
		case "/tv/germany/hd/pro-sieben-hd-de.png":
			_, _ = w.Write(b.Bytes())
		case "/picon/p7.png":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	es := []library.MediathekEntry{{Abo: "a1", Show: "Live-TV", Key: "l1", Title: "ProSieben HD", Season: 1, Episode: 1, Time: 2,
		URL: "http://box:8001/x", Logo: srv.URL + "/picon/p7.png", Live: true, List: true}}
	sync := func() {
		lib.SyncMediathek(config.MediathekLibraryID, es, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	}
	sync()
	eps, _ := lib.Items(library.Query{Kind: "episode", Title: "ProSieben HD"})
	lib.SetItemMeta(eps[0].ID, &library.Meta{Source: "tmdb", Locked: true, Title: "Fremd"})
	sync()
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ImageDir, m.AllowPrivate, m.LogoAPI, m.TVLogosBase = filepath.Join(dir, "img"), true, srv.URL+"/api", srv.URL+"/tv/"
	m.FFmpeg = func() string { return ff }
	m.Images(context.Background())
	eps, _ = lib.Items(library.Query{Kind: "episode", Title: "ProSieben HD"})
	if len(eps) != 1 || eps[0].Meta == nil || !library.ValidImage(eps[0].Meta.Backdrop) {
		t.Fatalf("kein Bild (abgefragt %v): %+v", asked, eps[0].Meta)
	}
	if st := m.Status().Abos["a1"]; st.Logos != 1 || st.LogoError != "" {
		t.Fatalf("Status: %+v", st)
	}

	// ohne Senderdatenbank: Grund im Status
	dir2 := t.TempDir()
	lib2, _ := library.Open(filepath.Join(dir2, "library.json"))
	lib2.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Live-TV", Key: "l1", Title: "Sender X",
		Season: 1, Episode: 1, Time: 2, URL: "https://example.org/x.m3u8", Live: true, List: true}}, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	m2 := New(func() config.Config { return cfg }, lib2, "test")
	m2.ImageDir, m2.LogoAPI, m2.TVLogosBase = filepath.Join(dir2, "img"), "http://127.0.0.1:1/", "http://127.0.0.1:1/"
	m2.FFmpeg = func() string { return ff }
	m2.Images(context.Background())
	if st := m2.Status().Abos["a1"]; st.Logos != 0 || !strings.Contains(st.LogoError, "Logo-Datenbank nicht geladen") {
		t.Fatalf("Status ohne Datenbank: %+v", st)
	}
}
