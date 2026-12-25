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
	"dsvideorevival/internal/stream"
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
// geändert haben. Serien nur aus Livestreams der TV-Mediathek bekommen ein
// einziges Logo (siehe liveShowLogo); ohne Logo kein Bild statt des Bildes der
// Sendungsseite (zeigt oft die laufende Sendung).
func (m *Manager) listPosters(ctx context.Context) {
	ff := ""
	if m.FFmpeg != nil {
		ff = m.FFmpeg()
	}
	if ff == "" || m.ImageDir == "" {
		return
	}
	dead := map[string]error{}
	for _, t := range m.Lib.ListShowPosters(listBackdropLogos) {
		if ctx.Err() != nil {
			return
		}
		if t.Live {
			logo := m.liveShowLogo(ctx, t, dead)
			if logo == "" && len(t.Logos) > 0 {
				logo = t.Logos[0]
			}
			if logo == "" { // noch kein Logo: kein fremdes Bild stehen lassen
				if t.Poster && t.CurrentPoster != "" && !strings.HasPrefix(filepath.Base(t.CurrentPoster), "liste-") {
					m.Lib.SetShowChannelPoster(t.ShowID, "")
				}
				if t.Backdrop && t.CurrentBackdrop != "" && !strings.HasPrefix(filepath.Base(t.CurrentBackdrop), "liste-") {
					m.Lib.SetShowChannelBackdrop(t.ShowID, "")
				}
				continue
			}
			t.Logos = []string{logo}
		}
		pcols, bcols := 2, 4
		if t.Live { // ein Logo, groß
			pcols, bcols = 1, 2
		}
		if t.Poster {
			logos := t.Logos[:min(len(t.Logos), listPosterLogos)]
			if p, ok := m.listImage(ctx, ff, t.ShowID, "plakat", logos, t.CurrentPoster, 600, 900, pcols); ok {
				m.Lib.SetShowChannelPoster(t.ShowID, p)
			}
		}
		if t.Backdrop {
			if p, ok := m.listImage(ctx, ff, t.ShowID, "banner", t.Logos, t.CurrentBackdrop, 1280, 720, bcols); ok {
				m.Lib.SetShowChannelBackdrop(t.ShowID, p)
			}
		}
	}
}

// liveShowLogo: Senderlogo zum Namen einer Serie nur aus Livestreams („ARD
// Live“ → ARD, „MDR Live“ → MDR). Nur wenn jedes Wort des Namens auch in
// einem Titel oder Sender der Livestreams vorkommt – „Meine Sender“ oder
// „RBTV Live“ (Radio Bremen) nehmen das Logo des ersten Senders.
func (m *Manager) liveShowLogo(ctx context.Context, t library.ListShowPoster, dead map[string]error) string {
	name := liveShowName(t.Title, t.Names)
	if name == "" {
		m.Lib.SetShowChannelLogo(t.ShowID, "")
		return ""
	}
	sum := sha1.Sum([]byte(name))
	base := fmt.Sprintf("serie-%d-%x%s", t.ShowID, sum[:3], library.LiveLogoSuffix)
	if strings.HasPrefix(filepath.Base(t.CurrentLogo), base) && library.ValidImage(t.CurrentLogo) {
		return t.CurrentLogo
	}
	m.logoMu.Lock()
	tried, ok := m.showLogoTried[base]
	m.logoMu.Unlock()
	if ok && time.Since(tried) < time.Hour { // erst später erneut
		return ""
	}
	cands := namedLogoURLs(m.logos(ctx), name)
	p := ""
	if len(cands) > 0 {
		var err error
		if p, err = m.fetchLogo(ctx, library.MediathekImage{Name: base, Title: name}, cands, dead); err != nil {
			log.Printf("mediathek: Senderlogo für Serie „%s“: %v", t.Title, stream.HideCredentials(err.Error()))
		}
	}
	if p == "" {
		m.logoMu.Lock()
		if m.showLogoTried == nil {
			m.showLogoTried = map[string]time.Time{}
		}
		m.showLogoTried[base] = time.Now()
		m.logoMu.Unlock()
	}
	m.Lib.SetShowChannelLogo(t.ShowID, p)
	return p
}

// liveShowName: Name einer Serie aus Livestreams für die Logosuche – ohne
// „Live“, „Livestream(s)“; leer, wenn ein Wort in keinem der Livestreams
// (Titel, Sender) vorkommt.
func liveShowName(title string, names []string) string {
	have := map[string]bool{}
	for _, n := range names {
		for _, t := range logoTokens(n) {
			have[t] = true
		}
		have[strings.Join(logoTokens(n), "")] = true
	}
	var ts []string
	for _, t := range logoTokens(title) {
		switch t {
		case "live", "livestream", "livestreams", "stream", "streams", "tv":
			continue
		}
		if !have[t] {
			return ""
		}
		ts = append(ts, t)
	}
	return strings.Join(ts, " ")
}

// listImage: Bild aus den Logos (neu nur, wenn sich die Logos geändert
// haben); ok = neu erstellt.
func (m *Manager) listImage(ctx context.Context, ff string, show int, kind string, logos []string, current string, w, h, cols int) (string, bool) {
	sum := sha1.New()
	fmt.Fprintf(sum, "%d\n", cols) // Aufteilung gehört zum Bild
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
		log.Printf("mediathek: %s aus Senderlogos für Serie %d: %v", kind, show, err)
		return "", false
	}
	log.Printf("mediathek: %s aus %d Senderlogos für Serie %d", map[string]string{"plakat": "Plakat", "banner": "Banner"}[kind], len(logos), show)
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
