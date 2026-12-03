package mediathek

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// TestListPoster: Serien aus Senderlisten bekommen ein Plakat aus den Logos
// der ersten Sender (DS video auf dem iPhone lädt ohne Serienplakat keine
// Bilder der Sender); erneuert nur, wenn sich die Logos ändern; ein
// hochgeladenes Cover hat Vorrang.
func TestListPoster(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	var es []library.MediathekEntry
	for i := 0; i < 8; i++ {
		es = append(es, library.MediathekEntry{Abo: "a1", Show: "Meine Senderliste", Key: "l" + strconv.Itoa(i), Title: "Sender " + strconv.Itoa(i),
			Season: 1, Episode: i + 1, Time: int64(100 - i), URL: "http://box:8001/" + strconv.Itoa(i), Live: true, List: true})
	}
	lib.SyncMediathek(config.MediathekLibraryID, es, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	imgDir := filepath.Join(dir, "img")
	_ = os.MkdirAll(imgDir, 0o755)
	res := map[int]string{}
	eps, _ := lib.Items(library.Query{Kind: "episode"})
	for _, it := range eps {
		if it.Episode == 2 { // Sender ohne Logo: wird übersprungen
			continue
		}
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 960, 540)), nil)
		p := filepath.Join(imgDir, "logo"+strconv.Itoa(it.Episode)+".jpg")
		_ = os.WriteFile(p, b.Bytes(), 0o644)
		res[it.FileIDs[0]] = p
	}
	lib.SetMediathekImages(res)
	targets := lib.ListShowPosters(listBackdropLogos)
	if len(targets) != 1 || len(targets[0].Logos) != 7 || !strings.HasSuffix(targets[0].Logos[1], "logo3.jpg") || !targets[0].Poster || !targets[0].Backdrop {
		t.Fatalf("Ziele: %+v", targets)
	}
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.ImageDir, m.FFmpeg = imgDir, func() string { return ff }
	m.listPosters(context.Background())
	shows, _ := lib.Shows(nil, 0, 0)
	p := shows[0].PosterPath()
	if p == "" {
		t.Fatal("kein Plakat")
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", p).Output()
	if err != nil || strings.TrimSpace(string(out)) != "600,900" {
		t.Fatalf("Plakat: %q %v", out, err)
	}
	bd := shows[0].BackdropPath()
	out, err = exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width,height", "-of", "csv=p=0", bd).Output()
	if err != nil || strings.TrimSpace(string(out)) != "1280,720" {
		t.Fatalf("Banner: %q %v", out, err)
	}
	if !m.Lib.MediathekImageFiles()[bd] || !m.Lib.MediathekImageFiles()[p] {
		t.Fatal("Plakat/Banner würden beim Aufräumen gelöscht")
	}
	st, _ := os.Stat(p)
	time.Sleep(20 * time.Millisecond)
	m.listPosters(context.Background())
	if st2, _ := os.Stat(p); !st2.ModTime().Equal(st.ModTime()) {
		t.Fatal("Plakat ohne Änderung neu erstellt")
	}
	// hochgeladenes Cover: kein Plakat aus Logos mehr nötig
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 30)), nil)
	cover := filepath.Join(dir, "cover.jpg")
	_ = os.WriteFile(cover, b.Bytes(), 0o644)
	lib.SetCustomImage("tvshow", shows[0].ID, "poster", cover)
	if ts := lib.ListShowPosters(listBackdropLogos); len(ts) != 1 || ts[0].Poster || !ts[0].Backdrop {
		t.Fatalf("Ziele trotz Cover: %+v", ts)
	}
	lib.SetCustomImage("tvshow", shows[0].ID, "backdrop", cover)
	if n := len(lib.ListShowPosters(listBackdropLogos)); n != 0 {
		t.Fatalf("%d Ziele trotz Cover und Banner", n)
	}
}
