package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/stream"
	"dsvideorevival/internal/vs"
)

// TestCustomImage: Cover und Banner hochladen, ersetzen und zurücksetzen –
// haben Vorrang vor Metadaten, alte Dateien werden entfernt.
func TestCustomImage(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "Film B (2001).mkv"), []byte("x"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, "serien", "Dark", "Season 01"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "serien", "Dark", "Season 01", "Dark - S01E01.mkv"), []byte("x"), 0o644)
	lib, _ := library.Open(filepath.Join(data, "lib.json"))
	if _, err := lib.Scan([]config.Folder{{Path: root, Type: "movie"}, {Path: filepath.Join(root, "serien"), Type: "tvshow"}}); err != nil {
		t.Fatal(err)
	}
	items, _ := lib.Items(library.Query{Kind: "movie"})
	shows, _ := lib.Shows(nil, 0, 0)
	if len(items) != 1 || len(shows) != 1 {
		t.Fatalf("Bibliothek: %d Filme, %d Serien", len(items), len(shows))
	}
	movie, show := items[0].ID, shows[0].ID
	srv := &vs.Server{Lib: lib}
	cfg := config.Defaults()
	cfg.DataDir = data
	srv.SetCfg(cfg)
	h := &Handler{S: srv}
	sess := auth.Session{Account: "admin"}

	pngImg := func(w, hgt int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, hgt))
		img.Set(1, 1, color.RGBA{255, 0, 0, 255})
		var b bytes.Buffer
		_ = png.Encode(&b, img)
		return b.Bytes()
	}
	do := func(method, kind string, id int, typ string, body []byte) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.customImage(rec, httptest.NewRequest(method, "/dsvr/api/image?kind="+kind+"&id="+strconv.Itoa(id)+"&type="+typ, bytes.NewReader(body)), sess)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	if code, m := do("POST", "movie", movie, "poster", pngImg(20, 30)); code != 200 || m["poster"] == "" {
		t.Fatalf("Cover: %d %v", code, m)
	}
	it, _ := lib.Item(movie)
	first := it.CustomPoster
	if first == "" || it.PosterPath() != first || filepath.Dir(first) != filepath.Join(data, "images", "custom") {
		t.Fatalf("Cover gespeichert: %+v", it)
	}
	if code, _ := do("POST", "movie", movie, "poster", pngImg(40, 60)); code != 200 {
		t.Fatal("Cover ersetzen")
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("altes Cover nicht entfernt")
	}
	if code, _ := do("POST", "tvshow", show, "backdrop", pngImg(64, 36)); code != 200 {
		t.Fatal("Banner der Serie")
	}
	if sh, _ := lib.Show(show); sh.BackdropPath() == "" || sh.BackdropPath() != sh.CustomBackdrop {
		t.Fatalf("Banner: %+v", sh)
	}
	if code, _ := do("POST", "movie", movie, "backdrop", []byte("kein Bild")); code != 415 {
		t.Fatalf("kein Bild: %d", code)
	}
	if code, _ := do("POST", "movie", 999, "poster", pngImg(2, 3)); code != 404 {
		t.Fatalf("unbekannter Titel: %d", code)
	}
	if code, _ := do("POST", "episode", movie, "poster", pngImg(2, 3)); code != 400 {
		t.Fatalf("Folge: %d", code)
	}
	it, _ = lib.Item(movie)
	cur := it.CustomPoster
	if code, m := do("DELETE", "movie", movie, "poster", nil); code != 200 || m["poster"] != "" {
		t.Fatalf("Zurücksetzen: %d %v", code, m)
	}
	if it, _ = lib.Item(movie); it.CustomPoster != "" || it.PosterPath() != "" {
		t.Fatalf("nach Zurücksetzen: %+v", it)
	}
	if _, err := os.Stat(cur); !os.IsNotExist(err) {
		t.Fatal("Datei nach Zurücksetzen noch da")
	}
}

// TestCustomImageFit: Mit FFmpeg kommen Cover als 1000×1500 (2:3) und Banner
// als 1920×1080 (16:9) heraus – das ganze Bild bleibt sichtbar. Frühere
// Uploads in anderem Format bringt NormalizeCustomImages nachträglich ins Format.
func TestCustomImageFit(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	root, data := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "Film B (2001).mkv"), []byte("x"), 0o644)
	lib, _ := library.Open(filepath.Join(data, "lib.json"))
	if _, err := lib.Scan([]config.Folder{{Path: root, Type: "movie"}}); err != nil {
		t.Fatal(err)
	}
	items, _ := lib.Items(library.Query{Kind: "movie"})
	movie := items[0].ID
	srv := &vs.Server{Lib: lib, HLS: &stream.HLSManager{FFmpeg: ff}}
	cfg := config.Defaults()
	cfg.DataDir = data
	srv.SetCfg(cfg)
	h := &Handler{S: srv}
	img := func(w, hgt int) []byte {
		m := image.NewRGBA(image.Rect(0, 0, w, hgt))
		for i := range m.Pix {
			m.Pix[i] = 200
		}
		var b bytes.Buffer
		_ = png.Encode(&b, m)
		return b.Bytes()
	}
	size := func(p string) (int, int) {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		c, _, err := image.DecodeConfig(f)
		if err != nil {
			t.Fatal(err)
		}
		return c.Width, c.Height
	}
	for _, c := range []struct {
		typ  string
		w, h int
	}{{"poster", 400, 400}, {"poster", 680, 1000}, {"backdrop", 800, 200}, {"backdrop", 1280, 720}} {
		rec := httptest.NewRecorder()
		h.customImage(rec, httptest.NewRequest("POST", "/dsvr/api/image?kind=movie&id="+strconv.Itoa(movie)+"&type="+c.typ, bytes.NewReader(img(c.w, c.h))), auth.Session{})
		if rec.Code != 200 {
			t.Fatalf("%s %dx%d: %d %s", c.typ, c.w, c.h, rec.Code, rec.Body)
		}
		it, _ := lib.Item(movie)
		p := map[string]string{"poster": it.CustomPoster, "backdrop": it.CustomBackdrop}[c.typ]
		if w, hh := size(p); [2]int{w, hh} != imageSize[c.typ] {
			t.Fatalf("%s %dx%d → %dx%d", c.typ, c.w, c.h, w, hh)
		}
		if c.typ == "backdrop" { // Fassung für die DS-video-Apps (1392×1080)
			if w, hh := size(library.AppBackdropVariant(p)); w != 1392 || hh != 1080 {
				t.Fatalf("App-Fassung %dx%d", w, hh)
			}
		}
	}
	// früherer Upload (quadratisch, nicht im Format) → beim Start umgewandelt
	old := filepath.Join(data, "images", "custom", "movie-"+strconv.Itoa(movie)+"-poster-1.png")
	_ = os.WriteFile(old, img(300, 300), 0o640)
	prev, _ := lib.SetCustomImage("movie", movie, "poster", old)
	_ = os.Remove(prev)
	h.NormalizeCustomImages(context.Background())
	it, _ := lib.Item(movie)
	if it.CustomPoster == old {
		t.Fatal("alter Upload nicht umgewandelt")
	}
	if w, hh := size(it.CustomPoster); w != 1000 || hh != 1500 {
		t.Fatalf("umgewandelt: %dx%d", w, hh)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("alte Datei noch da")
	}
	before := it.CustomBackdrop
	h.NormalizeCustomImages(context.Background()) // schon im Format: nichts tun
	if it, _ = lib.Item(movie); it.CustomBackdrop != before {
		t.Fatal("Banner im Format erneut umgewandelt")
	}
	// Banner aus 0.6.9-0006/0007 (16:9, ohne App-Fassung) → neu angelegt
	_ = os.Remove(library.AppBackdropVariant(before))
	h.NormalizeCustomImages(context.Background())
	it, _ = lib.Item(movie)
	if it.CustomBackdrop == before || !library.ValidImage(library.AppBackdropVariant(it.CustomBackdrop)) {
		t.Fatalf("App-Fassung nicht nachgeholt: %s", it.CustomBackdrop)
	}
	if _, err := os.Stat(before); !os.IsNotExist(err) {
		t.Fatal("altes Banner noch da")
	}
	if it.AppBackdropPath() != library.AppBackdropVariant(it.CustomBackdrop) || it.BackdropPath() != it.CustomBackdrop {
		t.Fatalf("Pfade: App %s, sonst %s", it.AppBackdropPath(), it.BackdropPath())
	}
	// Zurücksetzen entfernt beide Dateien
	cur := it.CustomBackdrop
	rec := httptest.NewRecorder()
	h.customImage(rec, httptest.NewRequest("DELETE", "/dsvr/api/image?kind=movie&id="+strconv.Itoa(movie)+"&type=backdrop", nil), auth.Session{})
	if _, err := os.Stat(library.AppBackdropVariant(cur)); rec.Code != 200 || !os.IsNotExist(err) {
		t.Fatalf("Zurücksetzen: %d, App-Fassung noch da: %v", rec.Code, err)
	}
}

// TestFitFilter: Cover bleiben ganz sichtbar (unscharf aufgefüllt, außer bei
// fast passendem Format), Banner füllen den Platz (beschnitten) – nur sehr
// breite oder hohe Bilder werden aufgefüllt.
func TestFitFilter(t *testing.T) {
	blur := func(f string) bool { return strings.Contains(f, "boxblur") }
	for _, c := range []struct {
		typ  string
		w, h int
		blur bool
	}{
		{"poster", 400, 400, true}, {"poster", 680, 1000, false}, {"poster", 0, 0, true},
		{"backdrop", 1200, 630, false}, {"backdrop", 1280, 720, false}, {"backdrop", 2400, 1000, false},
		{"backdrop", 1000, 1000, true}, {"backdrop", 1600, 420, true}, {"backdrop", 0, 0, false},
	} {
		s := imageSize[c.typ]
		if got := blur(fitFilter(c.typ, s[0], s[1], c.w, c.h)); got != c.blur {
			t.Errorf("%s %dx%d: aufgefüllt=%v, erwartet %v", c.typ, c.w, c.h, got, c.blur)
		}
	}
}
