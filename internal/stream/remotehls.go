package stream

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Livestreams und manche Sendungen der Mediatheken (ARD/ZDF-Livestreams,
// Arte, ORF, SRF) liegen als HLS-Liste vor, oft mit eigenen Tonspuren
// (Deutsch, Klare Sprache, Audiodeskription) neben dem Bild. FFmpeg kann das
// nicht zuverlässig umverpacken („sample rate not set“). Die Player der Apps
// (AVPlayer, ExoPlayer, Safari, hls.js) spielen HLS aber selbst: Sie bekommen
// die Liste des Senders mit absoluten Adressen und laden Teillisten und
// Segmente direkt beim Sender.

// IsRemoteHLS: Internetquelle, die eine HLS-Liste ist.
func IsRemoteHLS(src string) bool {
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		return false
	}
	u, err := url.Parse(src)
	return err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".m3u8")
}

// ServeRemoteHLS gibt die HLS-Liste des Senders mit absoluten Adressen weiter.
func ServeRemoteHLS(w http.ResponseWriter, r *http.Request, src string) {
	body, final, err := fetchPlaylist(r.Context(), src)
	if err != nil {
		log.Printf("streaming: HLS-Liste des Senders nicht abrufbar (%s): %v", src, err)
		http.Error(w, "Sendung nicht erreichbar", http.StatusBadGateway)
		return
	}
	out := RewritePlaylist(body, final)
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(out)
}

func fetchPlaylist(ctx context.Context, src string) ([]byte, *url.URL, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, secureURL(src), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "DS-Video-Revival")
	resp, err := remoteClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, nil, err
	}
	if !bytes.HasPrefix(bytes.TrimLeft(b, "\ufeff \r\n"), []byte("#EXTM3U")) {
		return nil, nil, fmt.Errorf("keine HLS-Liste")
	}
	return b, resp.Request.URL, nil
}

var (
	uriAttrRe = regexp.MustCompile(`URI="([^"]*)"`)
	groupRe   = regexp.MustCompile(`GROUP-ID="([^"]*)"`)
)

// RewritePlaylist macht alle Adressen einer HLS-Liste absolut und lässt von
// einer Übersichtsliste nur die beste Variante bis Full HD (BestVariants). Mehrere
// Standard-Tonspuren einer Gruppe (DEFAULT=YES, z.B. Klare Sprache und
// Audiodeskription beim WDR): nur die erste bleibt Standard.
func RewritePlaylist(body []byte, base *url.URL) []byte {
	if best, _, _ := BestVariants(string(body)); best != string(body) {
		body = []byte(best) // nur die beste Variante bis Full HD
	}
	abs := func(ref string) string {
		u, err := url.Parse(strings.TrimSpace(ref))
		if err != nil {
			return ref
		}
		return secureURL(base.ResolveReference(u).String())
	}
	defaults := map[string]bool{}
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")) // BOM
	var out strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "#"):
			if strings.HasPrefix(line, "#EXT-X-MEDIA:") && strings.Contains(line, "DEFAULT=YES") {
				g := ""
				if m := groupRe.FindStringSubmatch(line); m != nil {
					g = m[1]
				}
				if defaults[g] {
					line = strings.Replace(line, "DEFAULT=YES", "DEFAULT=NO", 1)
				}
				defaults[g] = true
			}
			line = uriAttrRe.ReplaceAllStringFunc(line, func(m string) string {
				return `URI="` + abs(uriAttrRe.FindStringSubmatch(m)[1]) + `"`
			})
		case strings.TrimSpace(line) != "":
			line = abs(line)
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return []byte(strings.TrimRight(out.String(), "\n") + "\n")
}

// secureURL: Akamai-Adressen der Sender gibt es auch per HTTPS (das ZDF nennt
// http://). Über HTTPS geladene Seiten (Weboberfläche, Jellyfin-App) dürften
// http-Inhalte sonst nicht laden.
func secureURL(s string) string {
	if u, err := url.Parse(s); err == nil && u.Scheme == "http" && strings.HasSuffix(u.Hostname(), ".akamaized.net") {
		u.Scheme = "https"
		return u.String()
	}
	return s
}

// Rechner der Sender und ihrer Netze (CDN), von denen die Player Livestreams
// direkt laden. Die Webseiten (Weboberfläche, Mediathek der Jellyfin-App)
// erlauben Medien- und Datenabrufe sonst nur vom eigenen Server
// (Content-Security-Policy) – Livestreams scheiterten dort.
var broadcasterHosts = []string{"*.akamaized.net", "*.akamaihd.net", "*.ard-mcdn.de", "*.ardmediathek.de", "*.tagesschau.de",
	"*.br.de", "*.hr.de", "*.mdr.de", "*.ndr.de", "*.rbb-online.de", "*.radiobremen.de", "*.sr.de", "*.swr.de", "*.wdr.de",
	"*.zdf.de", "*.3sat.de", "*.phoenix.de", "*.kika.de", "*.arte.tv", "*.dw.com", "*.orf.at", "*.apa.at", "*.srf.ch"}

var cspHostRe = regexp.MustCompile(`^[a-z0-9.-]+$`)

// CSPMediaHosts: Quellen für media-src/connect-src – die bekannten Netze der
// Sender und die Rechner der abonnierten HLS-Sendungen (extra).
func CSPMediaHosts(extra []string) string {
	seen := map[string]bool{}
	var out []string
	for _, h := range append(append([]string{}, broadcasterHosts...), extra...) {
		h = strings.ToLower(h)
		if seen[h] || !cspHostRe.MatchString(strings.TrimPrefix(h, "*.")) {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return strings.Join(out, " ")
}
