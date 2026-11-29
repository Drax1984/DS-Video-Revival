package mediathek

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// Echte Kopfzeilen der Senderseiten (ARD- und ZDF-Mediathek, November 2026).
func TestOgImage(t *testing.T) {
	ard := `<meta property="og:image" content="https://www.ardmediathek.de/img?imwidth=1280&url=https%3A%2F%2Fapi.ardmediathek.de%2Fimage-service%2Fimages%2Furn%3Aard%3Aimage%3Adea77fd3c96329e9%3Fw%3D%7Bwidth%7D%26ch%3D108a2143cddd0ba8" />`
	if got := ogImage([]byte("<head>"+ard+"</head>"), "https://www.ardmediathek.de/video/x"); got != "https://www.ardmediathek.de/img?imwidth=1280&url=https%3A%2F%2Fapi.ardmediathek.de%2Fimage-service%2Fimages%2Furn%3Aard%3Aimage%3Adea77fd3c96329e9%3Fw%3D%7Bwidth%7D%26ch%3D108a2143cddd0ba8" {
		t.Fatalf("ARD: %s", got)
	}
	zdf := `<meta name="twitter:image" content="https://www.zdf.de/assets/b~1920x1080?cb=2"/><meta property="og:image:width" content="1920"/>` +
		`<meta property="og:image" content="https://www.zdf.de/assets/die-anstalt-vom-6-oktober-2026-102~1920x1080?cb=1791376423308"/>`
	if got := ogImage([]byte(zdf), "https://www.zdf.de/video/shows/x"); got != "https://www.zdf.de/assets/die-anstalt-vom-6-oktober-2026-102~1920x1080?cb=1791376423308" {
		t.Fatalf("ZDF: %s", got)
	}
	if got := ogImage([]byte(`<META content='/bild.jpg?a=1&amp;b=2' NAME='twitter:image'>`), "https://example.org/sendung/1"); got != "https://example.org/bild.jpg?a=1&b=2" {
		t.Fatalf("relativ: %s", got)
	}
	if ogImage([]byte(`<meta property="og:image" content="javascript:x">`), "https://example.org/") != "" {
		t.Fatal("javascript: angenommen")
	}
}

// Brotkrumen einer echten ZDF-Sendungsseite (November 2026): die Serienseite
// liegt eine Ebene über der Folge, der Rechnername ist der interne.
func TestSeriesPage(t *testing.T) {
	zdf := `<script type="application/ld+json">{"@context":"https://schema.org","@type":"BreadcrumbList","itemListElement":[` +
		`{"@type":"ListItem","@id":"https://www-origin.prod.zdf.dev/","position":1,"name":"Startseite","item":"https://www-origin.prod.zdf.dev/"},` +
		`{"@type":"ListItem","@id":"https://www-origin.prod.zdf.dev/dokus","position":2,"name":"dokus","item":"https://www-origin.prod.zdf.dev/dokus"},` +
		`{"@type":"ListItem","@id":"https://www-origin.prod.zdf.dev/dokus/planet-e-kampf-um-rohstoffe-100","position":3,"name":"Kampf um Rohstoffe","item":"https://www-origin.prod.zdf.dev/dokus/planet-e-kampf-um-rohstoffe-100"},` +
		`{"@type":"ListItem","@id":"https://www-origin.prod.zdf.dev/dokus/planet-e-kampf-um-rohstoffe-100/kampf-um-rohstoffe-kupfer-seltene-erden-und-der-hunger-der-ki-100","position":4,"name":"Kupfer, Seltene Erden und der Hunger der KI "}]}</script>`
	ep := "https://www.zdf.de/video/dokus/planet-e-kampf-um-rohstoffe-100/kampf-um-rohstoffe-kupfer-seltene-erden-und-der-hunger-der-ki-100"
	if got := seriesPage([]byte(zdf), ep); got != "https://www.zdf.de/dokus/planet-e-kampf-um-rohstoffe-100" {
		t.Fatalf("ZDF: %q", got)
	}
	// Folge ohne Serie (nur Rubrik darüber) und Seite ohne Brotkrumen: keine Serienseite
	single := `<script type="application/ld+json">{"@type":"BreadcrumbList","itemListElement":[{"position":1,"item":"https://x.example/"},` +
		`{"position":2,"item":"https://x.example/dokus"},{"position":3,"item":"https://x.example/dokus/einzelstueck-100"}]}</script>`
	if got := seriesPage([]byte(single), "https://x.example/video/dokus/einzelstueck-100"); got != "" {
		t.Fatalf("Rubrik statt Serie: %q", got)
	}
	if seriesPage([]byte(`<html></html>`), ep) != "" {
		t.Fatal("ohne Brotkrumen")
	}
}

func testPicture(t *testing.T, w, h int, asPNG bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var b bytes.Buffer
	var err error
	if asPNG {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestMediathekImages: Vorschaubild von der Sendungsseite als Szenenbild der
// Folge, einmal geholt, beim Abgleich behalten, Mediathek-Angaben gegen
// Fremd-Metadaten geschützt, Aufräumen abgelaufener Bilder.
func TestMediathekImages(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	jpg, pngb := testPicture(t, 1600, 900, false), testPicture(t, 640, 360, true)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/seite/a":
			fmt.Fprint(w, `<html><head><meta property="og:image" content="/bild/a.jpg?x=1&amp;y=2" /></head></html>`)
		case "/seite/b":
			fmt.Fprintf(w, `<head><meta content="http://%s/bild/b.png" name="twitter:image"></head>`, r.Host)
		case "/seite/c":
			fmt.Fprint(w, `<html><head><title>ohne Bild</title></head></html>`)
		case "/video/dokus/rohstoffe-100/kupfer-100": // Folge mit Brotkrumen zur Serienseite (wie ZDF)
			fmt.Fprint(w, `<head><meta property="og:image" content="/bild/a.jpg?x=1&amp;y=2"><script type="application/ld+json">`+
				`{"@type":"BreadcrumbList","itemListElement":[{"position":1,"item":"https://intern.example/"},{"position":2,"item":"https://intern.example/dokus"},`+
				`{"position":3,"item":"https://intern.example/dokus/rohstoffe-100"},{"position":4,"item":"https://intern.example/dokus/rohstoffe-100/kupfer-100"}]}</script></head>`)
		case "/dokus/rohstoffe-100":
			fmt.Fprint(w, `<head><meta property="og:image" content="/bild/serie.jpg"></head>`)
		case "/bild/serie.jpg":
			_, _ = w.Write(jpg)
		case "/bild/a.jpg":
			if r.URL.RawQuery != "x=1&y=2" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(jpg)
		case "/bild/b.png":
			_, _ = w.Write(pngb)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	now := time.Now().Unix()
	day := int64(86400)
	ea := entry("ARD", "Tatort", "Tatort: Der Fall A", now-3*day, 5280, true)
	eb := entry("ARD", "Tatort", "Tatort: Der Fall B", now-2*day, 5280, true)
	ec := entry("ARD", "Tatort", "Tatort: Der Fall C", now-day, 5280, true)
	ea["url_website"], eb["url_website"], ec["url_website"] = site.URL+"/seite/a", site.URL+"/seite/b", site.URL+"/seite/c"
	ek := entry("ZDF", "Kampf um Rohstoffe", "Kupfer, Seltene Erden und der Hunger der KI - Kampf um Rohstoffe (S01/E01)", now-day, 2614, true)
	ek["url_website"] = site.URL + "/video/dokus/rohstoffe-100/kupfer-100"
	mvw := &fakeMVW{entries: []map[string]any{ea, eb, ec, ek}}
	srv := httptest.NewServer(mvw)
	defer srv.Close()

	cfg := config.Defaults()
	cfg.Mediathek = config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{{ID: "a1", Topic: "Tatort", Channel: "ARD"},
		{ID: "a2", Topic: "Kampf um Rohstoffe", Channel: "ZDF"}}}
	lib, err := library.Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.Client.API = srv.URL + "/api/query"
	m.ImageDir = filepath.Join(t.TempDir(), "bilder")
	m.imagePause = 0
	ff, _ := exec.LookPath("ffmpeg")
	m.FFmpeg = func() string { return ff }
	ctx := context.Background()

	// Heimnetz-Schutz: Seite auf 127.0.0.1 wird ohne Freigabe nicht geladen
	if _, err := m.download(ctx, site.URL+"/seite/a", "text/html", 1000, false); err == nil || !strings.Contains(err.Error(), "Heimnetz") {
		t.Fatalf("Heimnetz: %v", err)
	}
	m.AllowPrivate = true

	m.Sync(ctx)
	m.Images(ctx)
	eps := func() map[string]library.Item {
		items, _ := lib.Items(library.Query{Kind: "episode"})
		out := map[string]library.Item{}
		for _, it := range items {
			out[it.Title] = it
		}
		return out
	}
	e := eps()
	a, b, c := e["Der Fall A"], e["Der Fall B"], e["Der Fall C"]
	if a.Meta == nil || !library.ValidImage(a.Meta.Backdrop) || filepath.Dir(a.Meta.Backdrop) != m.ImageDir {
		t.Fatalf("Bild A: %+v", a.Meta)
	}
	if b.Meta == nil || !library.ValidImage(b.Meta.Backdrop) {
		t.Fatalf("Bild B: %+v", b.Meta)
	}
	if c.Meta == nil || c.Meta.Backdrop != "" || lib.Files(c)[0].Remote.ImageAt == 0 {
		t.Fatalf("C ohne Bild: %+v %+v", c.Meta, lib.Files(c)[0].Remote)
	}
	if ff != "" { // verkleinert, als JPEG
		f, _ := os.Open(a.Meta.Backdrop)
		cfgA, err := jpeg.DecodeConfig(f)
		f.Close()
		if err != nil || cfgA.Width != imageWidth || !strings.HasSuffix(b.Meta.Backdrop, ".jpg") {
			t.Fatalf("verkleinert: %v %+v %s", err, cfgA, b.Meta.Backdrop)
		}
	} else if !strings.HasSuffix(b.Meta.Backdrop, ".png") {
		t.Fatalf("PNG ohne FFmpeg: %s", b.Meta.Backdrop)
	}

	// Serienplakate: ZDF-Serie bekommt das Bild der Serienseite, die Serie
	// ohne Brotkrumen das Vorschaubild ihrer neuesten Folge mit Bild.
	shows, _ := lib.Shows(nil, 0, 0)
	posterOf := map[string]library.Show{}
	for _, sh := range shows {
		posterOf[sh.Title] = sh
	}
	kampf, tatort := posterOf["Kampf um Rohstoffe"], posterOf["Tatort"]
	if kampf.PosterPath() == "" || !strings.HasPrefix(filepath.Base(kampf.PosterPath()), "serie-") || tatort.PosterPath() == "" {
		t.Fatalf("Serienplakate: %q %q", kampf.PosterPath(), tatort.PosterPath())
	}
	if ff != "" { // Hochformat 2:3
		f, _ := os.Open(kampf.PosterPath())
		pc, err := jpeg.DecodeConfig(f)
		f.Close()
		if err != nil || pc.Width != 600 || pc.Height != 900 {
			t.Fatalf("Plakat: %v %+v", err, pc)
		}
	}
	mu.Lock()
	if hits["/dokus/rohstoffe-100"] != 1 || hits["/bild/serie.jpg"] != 1 {
		t.Fatalf("Serienseite: %v", hits)
	}
	mu.Unlock()
	// Plakat aus den Metadaten hat Vorrang
	meta := filepath.Join(t.TempDir(), "tmdb.jpg")
	_ = os.WriteFile(meta, jpg, 0o644)
	lib.SetShowMeta(kampf.ID, &library.Meta{Source: "tmdb", Title: "Kampf um Rohstoffe", Poster: meta})
	if sh, _ := lib.Show(kampf.ID); sh.PosterPath() != meta {
		t.Fatalf("Vorrang Metadaten: %s", sh.PosterPath())
	}

	// Abgleich behält die Bilder, keine neuen Abrufe
	mu.Lock()
	before := fmt.Sprint(hits)
	mu.Unlock()
	m.Sync(ctx)
	m.Images(ctx)
	if got := eps()["Der Fall A"]; got.Meta.Backdrop != a.Meta.Backdrop {
		t.Fatalf("Bild nach Abgleich: %+v", got.Meta)
	}
	mu.Lock()
	if after := fmt.Sprint(hits); after != before {
		t.Fatalf("erneute Abrufe: %s → %s", before, after)
	}
	mu.Unlock()

	// Mediathek-Angaben bleiben: kein Neuladen, keine Folgen-Suche, fremde
	// (nicht von Hand zugeordnete) Metadaten werden ersetzt.
	lib.ClearMeta(a.ID)
	if got := eps()["Der Fall A"]; got.Meta == nil || got.Meta.Source != "mediathek" {
		t.Fatalf("ClearMeta: %+v", got.Meta)
	}
	for _, mt := range lib.MetaTargets(0) {
		if mt.Kind == "episode" {
			t.Fatalf("Folgen-Suche für Mediathek: %+v", mt)
		}
	}
	lib.SetItemMeta(a.ID, &library.Meta{Source: "tmdb", Title: "Falsch", Summary: "falsch"})
	lib.SetItemMeta(b.ID, &library.Meta{Source: "tmdb", Title: "Von Hand", Locked: true})
	m.Sync(ctx)
	e = eps()
	if got := e["Der Fall A"]; got.Meta.Source != "mediathek" || got.EpisodeTitle() != "Der Fall A" || got.Meta.Backdrop != a.Meta.Backdrop {
		t.Fatalf("Fremd-Metadaten: %+v", got.Meta)
	}
	if got := e["Der Fall B"]; got.Meta.Title != "Von Hand" {
		t.Fatalf("von Hand: %+v", got.Meta)
	}

	// Sendung abgelaufen: Bild wird weggeräumt
	mvw.mu.Lock()
	mvw.entries = []map[string]any{eb, ec}
	mvw.mu.Unlock()
	m.Sync(ctx)
	m.Images(ctx)
	if _, err := os.Stat(a.Meta.Backdrop); !os.IsNotExist(err) {
		t.Fatalf("altes Bild noch da: %v", err)
	}
	if !library.ValidImage(b.Meta.Backdrop) {
		t.Fatal("Bild B weggeräumt")
	}
}
