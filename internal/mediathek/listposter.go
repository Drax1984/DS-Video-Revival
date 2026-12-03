package mediathek

import (
	"context"
	"crypto/sha1"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"dsvideorevival/internal/library"
)

// Plakat und Banner der Serien aus Senderlisten: die Logos der ersten Sender
// auf dunklem Grund (sonst zeigt DS video für die Serie seine Platzhalter).
// Hochgeladenes Cover bzw. Banner hat Vorrang. Das Banner braucht DS video
// auf dem iPhone auch für die Bilder der Folgen: Bei Serien ohne Banner
// fragt es kein einziges Folgenbild an (Feldtest 0.7.0-0012 – „Tatort“ mit
// Banner: erst Banner, dann alle Folgenbilder; Senderliste ohne Banner: nichts,
// obwohl jede Folge poster_mtime meldet).

const (
	listPosterLogos   = 6 // Plakat 600×900, zwei Spalten
	listBackdropLogos = 8 // Banner 1280×720, vier Spalten
)

// listPosters erneuert Plakat und Banner, wenn sich die ersten Logos
// geändert haben.
func (m *Manager) listPosters(ctx context.Context) {
	ff := ""
	if m.FFmpeg != nil {
		ff = m.FFmpeg()
	}
	if ff == "" || m.ImageDir == "" {
		return
	}
	for _, t := range m.Lib.ListShowPosters(listBackdropLogos) {
		if ctx.Err() != nil {
			return
		}
		if t.Poster {
			logos := t.Logos[:min(len(t.Logos), listPosterLogos)]
			if p, ok := m.listImage(ctx, ff, t.ShowID, "plakat", logos, t.CurrentPoster, 600, 900, 2); ok {
				m.Lib.SetShowChannelPoster(t.ShowID, p)
			}
		}
		if t.Backdrop {
			if p, ok := m.listImage(ctx, ff, t.ShowID, "banner", t.Logos, t.CurrentBackdrop, 1280, 720, 4); ok {
				m.Lib.SetShowChannelBackdrop(t.ShowID, p)
			}
		}
	}
}

// listImage: Bild aus den Logos (neu nur, wenn sich die Logos geändert
// haben); ok = neu erstellt.
func (m *Manager) listImage(ctx context.Context, ff string, show int, kind string, logos []string, current string, w, h, cols int) (string, bool) {
	sum := sha1.New()
	var newest time.Time
	for _, p := range logos {
		sum.Write([]byte(p + "\n"))
		if st, err := os.Stat(p); err == nil && st.ModTime().After(newest) {
			newest = st.ModTime()
		}
	}
	dst := filepath.Join(m.ImageDir, fmt.Sprintf("liste-%d-%s-%x.jpg", show, kind, sum.Sum(nil)[:4]))
	if current == dst && library.ValidImage(dst) {
		if st, err := os.Stat(dst); err == nil && !newest.After(st.ModTime()) {
			return "", false
		}
	}
	if err := logoMosaic(ctx, ff, logos, dst, w, h, cols); err != nil {
		log.Printf("mediathek: %s für Senderliste (Serie %d): %v", kind, show, err)
		return "", false
	}
	log.Printf("mediathek: %s für Senderliste (Serie %d) aus %d Logos", map[string]string{"plakat": "Plakat", "banner": "Banner"}[kind], show, len(logos))
	return dst, true
}

// logoMosaic: Logos (16:9) in cols Spalten, Raster mittig auf w×h.
func logoMosaic(ctx context.Context, ff string, logos []string, dst string, w, h, cols int) error {
	const gap = 20
	tw := (w - (cols+1)*gap) / cols
	tw -= tw % 2
	th := tw * 9 / 16
	th -= th % 2
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	n := len(logos)
	rows := (n + cols - 1) / cols
	top := (h - rows*th - (rows-1)*gap) / 2
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	for _, p := range logos {
		args = append(args, "-i", p)
	}
	var f strings.Builder
	fmt.Fprintf(&f, "color=c=0x151a21:s=%dx%d[b0]", w, h)
	prev := "b0"
	for i := range logos {
		row, col := i/cols, i%cols
		inRow := min(cols, n-row*cols) // letzte Zeile: mittig
		left := (w - inRow*tw - (inRow-1)*gap) / 2
		x, y := left+col*(tw+gap), top+row*(th+gap)
		fmt.Fprintf(&f, ";[%d:v]scale=%d:%d[l%d];[%s][l%d]overlay=%d:%d[b%d]", i, tw, th, i, prev, i, x, y, i+1)
		prev = fmt.Sprintf("b%d", i+1)
	}
	tmp := dst + ".tmp.jpg"
	args = append(args, "-filter_complex", f.String()+";["+prev+"]format=yuvj420p[out]", "-map", "[out]", "-frames:v", "1", "-q:v", "3", tmp)
	if out, err := exec.CommandContext(ctx, ff, args...).CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("FFmpeg: %v %s", err, strings.TrimSpace(string(out)))
	}
	if !library.ValidImage(tmp) {
		_ = os.Remove(tmp)
		return fmt.Errorf("Bild nicht lesbar")
	}
	return os.Rename(tmp, dst)
}
