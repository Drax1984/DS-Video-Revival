package stream

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MaxVariantHeight: höchste gewählte Auflösung einer HLS-Übersichtsliste
// (Full HD; UHD-Varianten bleiben außen vor).
const MaxVariantHeight = 1080

var (
	resolutionRe = regexp.MustCompile(`RESOLUTION=(\d+)x(\d+)`)
	bandwidthRe  = regexp.MustCompile(`(?:^|[:,])BANDWIDTH=(\d+)`)
)

// variant: Eintrag #EXT-X-STREAM-INF einer Übersichtsliste.
type variant struct {
	inf, uri string
	w, h     int
	bw       int64
}

// BestVariants: Übersichtsliste (Master) der Sender auf die beste Variante
// bis Full HD beschränken – die Player wählten sonst selbst und begannen oft
// niedrig (Feldtest 0.7.0-0020: HR-Livestream 640×360). Gibt es mehrere
// Varianten in dieser Auflösung (z.B. 25/50 Bilder), bleiben alle; ohne
// Auflösungsangaben zählt die höchste Datenrate. Tonspuren (EXT-X-MEDIA)
// bleiben, Vorschau-Varianten (I-FRAME) fallen weg. Medienlisten und Listen
// ohne Videovarianten kommen unverändert zurück. w, h: gewählte Auflösung
// (0 = unbekannt).
func BestVariants(body string) (out string, w, h int) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var vs []variant
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "#EXT-X-STREAM-INF:") {
			continue
		}
		v := variant{inf: l}
		for j := i + 1; j < len(lines); j++ {
			if u := strings.TrimSpace(lines[j]); u != "" && !strings.HasPrefix(u, "#") {
				v.uri = u
				break
			}
		}
		if m := resolutionRe.FindStringSubmatch(l); m != nil {
			v.w, _ = strconv.Atoi(m[1])
			v.h, _ = strconv.Atoi(m[2])
		}
		if m := bandwidthRe.FindStringSubmatch(l); m != nil {
			v.bw, _ = strconv.ParseInt(m[1], 10, 64)
		}
		vs = append(vs, v)
	}
	if len(vs) < 2 {
		if len(vs) == 1 {
			w, h = vs[0].w, vs[0].h
		}
		return body, w, h
	}
	// Zielhöhe: höchste bis Full HD (sonst die niedrigste darüber)
	target, over := 0, 0
	for _, v := range vs {
		switch {
		case v.h > 0 && v.h <= MaxVariantHeight && v.h > target:
			target = v.h
		case v.h > MaxVariantHeight && (over == 0 || v.h < over):
			over = v.h
		}
	}
	if target == 0 {
		target = over
	}
	keep := map[string]bool{} // Zeile #EXT-X-STREAM-INF → behalten
	if target > 0 {
		for _, v := range vs {
			if v.h == target {
				keep[v.inf] = true
				w, h = v.w, v.h
			}
		}
	} else { // ohne Auflösungen: höchste Datenrate
		best := vs[0]
		for _, v := range vs[1:] {
			if v.bw > best.bw {
				best = v
			}
		}
		keep[best.inf] = true
	}
	var sb strings.Builder
	skipURI := false
	for _, line := range lines {
		l := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(l, "#EXT-X-STREAM-INF:"):
			skipURI = !keep[l]
			if skipURI {
				continue
			}
		case strings.HasPrefix(l, "#EXT-X-I-FRAME-STREAM-INF:"):
			continue
		case l != "" && !strings.HasPrefix(l, "#"):
			if skipURI {
				skipURI = false
				continue
			}
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n") + "\n", w, h
}

// MasterResolution: Auflösung der Variante, die BestVariants aus der Liste
// des Senders wählt (0 = unbekannt bzw. Medienliste ohne Angabe).
func MasterResolution(ctx context.Context, src string) (w, h int, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	body, _, err := fetchPlaylist(ctx, src)
	if err != nil {
		return 0, 0, err
	}
	_, w, h = BestVariants(string(body))
	return w, h, nil
}
