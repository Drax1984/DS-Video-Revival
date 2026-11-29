package mediathek

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"dsvideorevival/internal/library"
)

// Vorschaubilder der Folgen: MediathekViewWeb liefert keine Bilder, die
// Sendungsseiten der Sender (ARD-, ZDF-Mediathek …) geben aber für Vorschauen
// ein Bild an (<meta property="og:image">). Das wird einmal geholt, auf
// höchstens imageWidth Pixel verkleinert (mit FFmpeg) und als Szenenbild der
// Folge gezeigt.
const (
	imageRetry = 48 * time.Hour // Seite ohne Bild: erst dann erneut fragen
	imageWidth = 960
	maxPage    = 3 << 20
	maxImage   = 12 << 20
)

var errNoImage = errors.New("kein Vorschaubild auf der Seite")

// Images holt fehlende Vorschaubilder und räumt nicht mehr gebrauchte weg
// (läuft nach jedem Abgleich im Hintergrund).
func (m *Manager) Images(ctx context.Context) {
	if m.ImageDir == "" || !m.imaging.TryLock() {
		return
	}
	defer m.imaging.Unlock()
	if err := os.MkdirAll(m.ImageDir, 0o750); err != nil {
		log.Printf("mediathek: Bilder: %v", err)
		return
	}
	got, none, posters := 0, 0, 0
	pause := func(i int) {
		if i > 0 && m.imagePause > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(m.imagePause):
			}
		}
	}
	if m.Cfg().Mediathek.Enabled {
		// Serien ohne Plakat aus den Metadaten: Bild des Senders
		for i, t := range m.Lib.MediathekShowTargets(imageRetry) {
			if ctx.Err() != nil || !m.Cfg().Mediathek.Enabled {
				break
			}
			pause(i)
			p, err := m.fetchShowPoster(ctx, t)
			if err != nil && !errors.Is(err, errNoImage) {
				log.Printf("mediathek: Plakat für Serie %d: %v", t.ShowID, err)
			}
			if p != "" {
				posters++
			}
			m.Lib.SetShowChannelPoster(t.ShowID, p)
		}
		res := map[int]string{}
		for i, t := range m.Lib.MediathekImageTargets(imageRetry) {
			if ctx.Err() != nil || !m.Cfg().Mediathek.Enabled {
				break
			}
			pause(i)
			p, err := m.fetchImage(ctx, t)
			if err != nil {
				if none < 3 && !errors.Is(err, errNoImage) {
					log.Printf("mediathek: Bild für %s: %v", t.Website, err)
				}
				none++
			} else {
				got++
			}
			res[t.FileID] = p
			if len(res) >= 25 {
				m.Lib.SetMediathekImages(res)
				res = map[int]string{}
			}
		}
		m.Lib.SetMediathekImages(res)
	}
	m.cleanImages()
	if got+none > 0 {
		log.Printf("mediathek: %d Vorschaubilder geladen, %d ohne Bild", got, none)
	}
	if posters > 0 {
		log.Printf("mediathek: %d Serienplakate vom Sender", posters)
	}
}

// cleanImages löscht Bilder von Sendungen, die es nicht mehr gibt.
func (m *Manager) cleanImages() {
	used := m.Lib.MediathekImageFiles()
	ents, _ := os.ReadDir(m.ImageDir)
	for _, e := range ents {
		p := filepath.Join(m.ImageDir, e.Name())
		if e.Type().IsRegular() && !used[p] {
			_ = os.Remove(p)
		}
	}
}

// fetchImage: Sendungsseite laden, Vorschaubild suchen, holen und ablegen.
func (m *Manager) fetchImage(ctx context.Context, t library.MediathekImage) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	page, err := m.download(ctx, t.Website, htmlAccept, maxPage, false)
	if err != nil {
		return "", err
	}
	src := ogImage(page, t.Website)
	if src == "" {
		return "", errNoImage
	}
	img, err := m.download(ctx, src, imageAccept, maxImage, true)
	if err != nil {
		return "", err
	}
	return m.storeImage(ctx, img, filepath.Join(m.ImageDir, t.Name), fmt.Sprintf("scale='min(%d,iw)':-2", imageWidth))
}

const (
	htmlAccept  = "text/html,application/xhtml+xml"
	imageAccept = "image/jpeg,image/png;q=0.9,image/*;q=0.5"
	// Plakat 2:3 aus dem (meist breiten) Senderbild: ganz sichtbar auf
	// unscharf vergrößertem Hintergrund.
	posterFilter = "split[a][b];[a]scale=600:900:force_original_aspect_ratio=increase,crop=600:900,boxblur=20:3[bg];" +
		"[b]scale=600:900:force_original_aspect_ratio=decrease:force_divisible_by=2[fg];[bg][fg]overlay=(W-w)/2:(H-h)/2"
)

// fetchShowPoster: Bild der Serienseite (über die Brotkrumen der
// Sendungsseite, z.B. ZDF), sonst das Vorschaubild der neuesten Folge.
func (m *Manager) fetchShowPoster(ctx context.Context, t library.MediathekShow) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var img []byte
	err := errNoImage
	for _, w := range t.Websites {
		page, derr := m.download(ctx, w, htmlAccept, maxPage, false)
		if derr != nil {
			err = derr
			continue
		}
		if series := seriesPage(page, w); series != "" {
			if sp, derr := m.download(ctx, series, htmlAccept, maxPage, false); derr == nil {
				if src := ogImage(sp, series); src != "" {
					img, _ = m.download(ctx, src, imageAccept, maxImage, true)
				}
			}
		}
		if img == nil {
			if src := ogImage(page, w); src != "" {
				img, err = m.download(ctx, src, imageAccept, maxImage, true)
			}
		}
		if img != nil {
			return m.storeImage(ctx, img, filepath.Join(m.ImageDir, fmt.Sprintf("serie-%d", t.ShowID)), posterFilter)
		}
	}
	return "", err
}

var ldJSONRe = regexp.MustCompile(`(?is)<script[^>]+application/ld\+json[^>]*>(.*?)</script>`)

// seriesPage: Serienseite aus den Brotkrumen (schema.org BreadcrumbList) einer
// Sendungsseite – der vorletzte Eintrag, wenn die Folge darunter liegt (ZDF:
// /dokus/<serie>/<folge>). Der Rechnername der Seite gilt (das ZDF nennt dort
// seinen internen Server).
func seriesPage(page []byte, base string) string {
	bu, err := url.Parse(base)
	if err != nil {
		return ""
	}
	for _, m := range ldJSONRe.FindAllSubmatch(page, -1) {
		var v any
		if json.Unmarshal(bytes.TrimSpace(m[1]), &v) != nil {
			continue
		}
		for _, bl := range findType(v, "BreadcrumbList") {
			type crumb struct {
				pos float64
				u   *url.URL
			}
			var cs []crumb
			list, _ := bl["itemListElement"].([]any)
			for _, e := range list {
				em, _ := e.(map[string]any)
				if em == nil {
					continue
				}
				raw, _ := em["item"].(string)
				if im, ok := em["item"].(map[string]any); ok && raw == "" {
					raw, _ = im["@id"].(string)
				}
				if raw == "" {
					raw, _ = em["@id"].(string)
				}
				pos, _ := em["position"].(float64)
				if u, err := url.Parse(raw); err == nil && raw != "" {
					cs = append(cs, crumb{pos, u})
				}
			}
			sort.SliceStable(cs, func(i, j int) bool { return cs[i].pos < cs[j].pos })
			if len(cs) < 3 {
				continue
			}
			parent, last := cs[len(cs)-2].u, cs[len(cs)-1].u
			pp := strings.TrimSuffix(parent.Path, "/")
			if strings.Count(pp, "/") < 2 || !strings.HasPrefix(last.Path, pp+"/") {
				continue
			}
			return (&url.URL{Scheme: bu.Scheme, Host: bu.Host, Path: parent.Path, RawQuery: parent.RawQuery}).String()
		}
	}
	return ""
}

// findType: alle JSON-LD-Objekte eines Typs (auch in @graph und Listen).
func findType(v any, typ string) []map[string]any {
	var out []map[string]any
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = append(out, findType(e, typ)...)
		}
	case map[string]any:
		match := false
		switch t := x["@type"].(type) {
		case string:
			match = t == typ
		case []any:
			for _, e := range t {
				match = match || e == typ
			}
		}
		if match {
			out = append(out, x)
		}
		if g, ok := x["@graph"]; ok {
			out = append(out, findType(g, typ)...)
		}
	}
	return out
}

// download: GET mit Größengrenze; strict = zu groß ist ein Fehler (Bilder),
// sonst wird abgeschnitten (Seiten: das Bild steht im Kopf).
func (m *Manager) download(ctx context.Context, raw, accept string, limit int64, strict bool) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("ungültige Adresse")
	}
	if err := m.publicHost(ctx, u); err != nil {
		return nil, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	req.Header.Set("User-Agent", m.Client.UserAgent)
	req.Header.Set("Accept", accept)
	resp, err := m.imageHTTP().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		if strict {
			return nil, fmt.Errorf("zu groß")
		}
		b = b[:limit]
	}
	return b, nil
}

func (m *Manager) imageHTTP() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("zu viele Weiterleitungen")
		}
		return m.publicHost(req.Context(), req.URL)
	}}
}

// publicHost: Adressen stammen aus der Filmliste – nichts im Heimnetz abrufen.
func (m *Manager) publicHost(ctx context.Context, u *url.URL) error {
	if m.AllowPrivate {
		return nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil {
		return err
	}
	for _, ip := range ips {
		if a := ip.IP; a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
			return fmt.Errorf("%s: Adresse im Heimnetz abgelehnt", u.Hostname())
		}
	}
	return nil
}

// storeImage legt das Bild ab (base ohne Endung): mit FFmpeg umgerechnet
// (Filter) als JPEG, sonst JPEG/PNG unverändert.
func (m *Manager) storeImage(ctx context.Context, b []byte, base, filter string) (string, error) {
	ext := ""
	switch {
	case len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff:
		ext = ".jpg"
	case len(b) >= 8 && bytes.Equal(b[:8], []byte("\x89PNG\r\n\x1a\n")):
		ext = ".png"
	}
	if ff := m.ffmpeg(); ff != "" {
		src, dst := base+".src.tmp", base+".tmp.jpg"
		if err := os.WriteFile(src, b, 0o640); err == nil {
			cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-y", "-i", src,
				"-vf", filter, "-frames:v", "1", "-update", "1", "-q:v", "4", dst)
			out, err := cmd.CombinedOutput()
			_ = os.Remove(src)
			if err == nil && library.ValidImage(dst) {
				_ = os.Remove(base + ".png")
				return base + ".jpg", os.Rename(dst, base+".jpg")
			}
			_ = os.Remove(dst)
			if ext == "" {
				return "", fmt.Errorf("Bild nicht lesbar: %v %s", err, bytes.TrimSpace(out))
			}
		}
	}
	if ext == "" {
		return "", errors.New("Bildformat ohne FFmpeg nicht nutzbar")
	}
	tmp := base + ".tmp" + ext
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return "", err
	}
	return base + ext, os.Rename(tmp, base+ext)
}

func (m *Manager) ffmpeg() string {
	if m.FFmpeg == nil {
		return ""
	}
	return m.FFmpeg()
}

var (
	metaTagRe = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	attrRe    = regexp.MustCompile(`(?is)([a-z:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// ogImage: Vorschaubild einer Seite (og:image, sonst twitter:image).
func ogImage(page []byte, base string) string {
	rank := map[string]int{"og:image": 1, "og:image:secure_url": 2, "og:image:url": 2, "twitter:image": 3, "twitter:image:src": 3}
	best, bestRank := "", 99
	bu, _ := url.Parse(base)
	for _, tag := range metaTagRe.FindAll(page, -1) {
		attrs := map[string]string{}
		for _, a := range attrRe.FindAllSubmatch(tag, -1) {
			attrs[strings.ToLower(string(a[1]))] = string(a[2]) + string(a[3])
		}
		key := strings.ToLower(strings.TrimSpace(attrs["property"]))
		if key == "" {
			key = strings.ToLower(strings.TrimSpace(attrs["name"]))
		}
		r, ok := rank[key]
		v := strings.TrimSpace(html.UnescapeString(attrs["content"]))
		if !ok || r >= bestRank || v == "" {
			continue
		}
		ref, err := url.Parse(v)
		if err != nil {
			continue
		}
		if bu != nil {
			ref = bu.ResolveReference(ref)
		}
		if ref.Scheme == "https" || ref.Scheme == "http" {
			best, bestRank = ref.String(), r
		}
	}
	return best
}
