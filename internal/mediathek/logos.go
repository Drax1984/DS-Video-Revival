package mediathek

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"dsvideorevival/internal/stream"
)

// Senderlogos nach Namen – für Senderlisten ohne tvg-logo (z.B. vom
// Sat-Receiver), aus zwei Quellen, zu einem kleinen Index „Name →
// Logo-Adressen“ (LogoIndexFile) zusammengefasst und wöchentlich erneuert:
//   - tv-logo/tv-logos (GitHub): Logos für dunklen Hintergrund, je Land ein
//     Verzeichnis mit Übersicht (0_all_logos_mosaic.md: „[pro-sieben-hd]:
//     hd/pro-sieben-hd-de.png“), geladen von raw.githubusercontent.com;
//   - die Senderdatenbank von iptv-org (API https://github.com/iptv-org/api,
//     Daten CC0) mit Namen, alternativen Namen, Land und Logo-Adressen.

const (
	LogoAPIDefault  = "https://iptv-org.github.io/api"
	logoIndexMaxAge = 7 * 24 * time.Hour
	logoRetry       = 30 * time.Minute // nach einem Fehler
	maxLogoJSON     = 96 << 20
)

// logoIndex: normalisierter Name → Logo-Adressen.
type logoIndex struct {
	Version int               `json:"v"`
	Built   int64             `json:"built"`
	Logos   map[string]string `json:"logos"` // iptv-org
	TV      map[string]tvLogo `json:"tv"`    // tv-logo/tv-logos
}

// logoIndexVersion: ältere Zwischenspeicher (nur iptv-org) neu aufbauen.
const logoIndexVersion = 2

// tvLogo: Logo ohne und mit „HD“ im Bild.
type tvLogo struct {
	Plain string `json:"p,omitempty"`
	HD    string `json:"hd,omitempty"`
}

// findKey: Schlüssel zum Sendernamen („Pro 7 HD“, „DE: PRO 7 HD“, „WDR HD
// Köln“) – zuerst der ganze Name, dann ohne „Fernsehen“, dann ohne angehängte
// Region („Köln“, „Süd“); Nummern bleiben (Sky Sport 1 ≠ Sky Sport 2).
func findKey(name string, has func(string) bool) string {
	toks := logoTokens(name)
	for drop := 0; drop <= 2 && drop < len(toks); drop++ {
		t := toks[:len(toks)-drop]
		if drop > 0 && isNumber(toks[len(toks)-drop]) {
			break
		}
		for _, k := range logoKeys(t) {
			if len(k) < 2 || (drop > 0 && len(k) < 3) {
				continue
			}
			if has(k) {
				return k
			}
		}
	}
	return ""
}

// lookup: Logo aus der Senderdatenbank von iptv-org.
func (ix *logoIndex) lookup(name string) string {
	if ix == nil || len(ix.Logos) == 0 {
		return ""
	}
	return ix.Logos[findKey(name, func(k string) bool { return ix.Logos[k] != "" })]
}

// candidates: alle Logo-Adressen zum Namen, beste zuerst (tv-logos, bei
// „HD“ im Namen die HD-Fassung, dann iptv-org).
func (ix *logoIndex) candidates(name string) []string {
	if ix == nil {
		return nil
	}
	var out []string
	if k := findKey(name, func(k string) bool { _, ok := ix.TV[k]; return ok }); k != "" {
		t := ix.TV[k]
		hd := false
		for _, w := range strings.Fields(strings.ToLower(name)) {
			hd = hd || w == "hd" || w == "uhd" || w == "fhd" || strings.HasPrefix(w, "hd")
		}
		if hd && t.HD != "" {
			out = append(out, t.HD)
		}
		if t.Plain != "" {
			out = append(out, t.Plain)
		}
		if !hd && t.HD != "" {
			out = append(out, t.HD)
		}
	}
	if u := ix.lookup(name); u != "" {
		out = append(out, u)
	}
	return out
}

// TVLogosBase: Verzeichnis der Länder bei tv-logo/tv-logos.
const (
	tvLogosRaw  = "https://raw.githubusercontent.com/tv-logo/tv-logos/main/"
	tvLogosCDN  = "https://cdn.jsdelivr.net/gh/tv-logo/tv-logos@main/" // Spiegel (jsDelivr)
	TVLogosBase = tvLogosRaw + "countries/"
)

// tvLogosMirror: dieselbe Datei von tv-logos über jsDelivr ("" = keine
// Adresse von tv-logos).
func tvLogosMirror(u string) string {
	if rest, ok := strings.CutPrefix(u, tvLogosRaw); ok {
		return tvLogosCDN + rest
	}
	return ""
}

// tvLogoCountries: Länder in der Reihenfolge des Vorrangs.
var tvLogoCountries = []string{"germany", "austria", "switzerland", "international"}

var mosaicRe = regexp.MustCompile(`(?m)^\[([a-z0-9+-]+)\]:\s*(\S+\.png)\s*$`)

// addTVLogos liest eine Übersicht (0_all_logos_mosaic.md) eines Landes.
func addTVLogos(ix *logoIndex, md []byte, base string) int {
	n := 0
	for _, m := range mosaicRe.FindAllSubmatch(md, -1) {
		slug, file := string(m[1]), string(m[2])
		if strings.Contains(file, "..") {
			continue
		}
		words := strings.Split(slug, "-")
		switch words[len(words)-1] { // Länderkennung in den Schlüsseln
		case "int", "de", "at", "ch":
			if len(words) > 1 {
				words = words[:len(words)-1]
			}
		}
		hd := false
		for _, w := range words {
			hd = hd || w == "hd" || w == "uhd"
		}
		for _, k := range logoKeys(logoTokens(strings.Join(words, " "))) {
			if len(k) < 2 {
				continue
			}
			t := ix.TV[k]
			if hd && t.HD == "" {
				t.HD = base + file
			} else if !hd && t.Plain == "" {
				t.Plain = base + file
			} else {
				continue
			}
			ix.TV[k] = t
			n++
		}
	}
	return n
}

var (
	logoParenRe  = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)
	logoPrefixRe = regexp.MustCompile(`^\s*(de|ger|deu|at|ch)\s*[:|]\s*`)
	logoMidRe    = regexp.MustCompile(`\|\s*(de|ger|deu)\s*\|`)
	logoTokenRe  = regexp.MustCompile(`[a-z0-9+]+`)
	orfRegionRe  = regexp.MustCompile(`^orf2[a-z]$`)
	logoFold     = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "ê", "e", "á", "a",
		"à", "a", "â", "a", "ó", "o", "ò", "o", "ô", "o", "í", "i", "ì", "i", "î", "i", "ú", "u", "ù", "u", "û", "u", "ç", "c", "ñ", "n")
	// Zusätze ohne Bedeutung für das Logo (am Ende des Namens)
	logoTail = map[string]bool{"hd": true, "uhd": true, "fhd": true, "sd": true, "4k": true, "hevc": true, "h265": true, "h264": true,
		"1080p": true, "1080i": true, "720p": true, "50fps": true, "hq": true, "raw": true, "backup": true, "de": true, "ger": true,
		"germany": true, "deutschland": true, "tv": true}
)

// logoTokens: Name in Kleinbuchstaben-Wörter, ohne HD/Länderzusätze.
func logoTokens(name string) []string {
	s := strings.ToLower(name)
	s = logoParenRe.ReplaceAllString(s, " ")
	s = logoPrefixRe.ReplaceAllString(s, " ")
	s = logoMidRe.ReplaceAllString(s, " ")
	s = logoFold.Replace(s)
	all := logoTokenRe.FindAllString(s, -1)
	var toks []string
	for _, t := range all {
		switch {
		case (t == "hd" || t == "uhd" || t == "fhd") && len(all) > 1:
		case t == "natgeo": // übliche Kurzform
			toks = append(toks, "national", "geographic")
		case orfRegionRe.MatchString(t): // ORF2W, ORF2N … (Bundesländer) = ORF 2
			toks = append(toks, t[:4])
		default:
			toks = append(toks, t)
		}
	}
	for len(toks) > 1 && logoTail[toks[len(toks)-1]] && len(strings.Join(toks[:len(toks)-1], "")) >= 3 {
		toks = toks[:len(toks)-1]
	}
	return toks
}

// logoKeys: Schlüssel zu den Wörtern – zusammengeschrieben, Zahlwörter als
// Ziffern („kabel eins“ = „Kabel 1“, „ProSieben“ = „Pro7“); dazu ohne
// „Fernsehen“/„FS“ („SWR Fernsehen BW“ = „SWR BW“).
func logoKeys(toks []string) []string {
	key := func(ts []string) string {
		k := strings.Join(ts, "")
		for _, r := range [][2]string{{"eins", "1"}, {"zwei", "2"}, {"sieben", "7"}} {
			k = strings.ReplaceAll(k, r[0], r[1])
		}
		return k
	}
	out := []string{key(toks)}
	if k := out[0]; len(k) > 5 && strings.HasSuffix(k, "tv") { // „ServusTV“ = „Servus TV“
		out = append(out, k[:len(k)-2])
	}
	var short []string
	for _, t := range toks {
		if t != "fernsehen" && t != "fs" {
			short = append(short, t)
		}
	}
	if len(short) > 0 && len(short) < len(toks) {
		out = append(out, key(short))
	}
	return out
}

func isNumber(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// buildLogoIndex aus channels.json und logos.json der iptv-org-API.
func buildLogoIndex(channels, logos io.Reader) (*logoIndex, error) {
	var chs []struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		AltNames []string `json:"alt_names"`
		Country  string   `json:"country"`
		Closed   *string  `json:"closed"`
	}
	if err := json.NewDecoder(channels).Decode(&chs); err != nil && !typeErr(err) {
		return nil, fmt.Errorf("channels.json: %w", err)
	}
	var lgs []struct {
		Channel string   `json:"channel"`
		Feed    *string  `json:"feed"`
		InUse   bool     `json:"in_use"`
		Width   float64  `json:"width"`
		Height  float64  `json:"height"`
		Format  *string  `json:"format"`
		URL     string   `json:"url"`
		Tags    []string `json:"tags"`
	}
	if err := json.NewDecoder(logos).Decode(&lgs); err != nil && !typeErr(err) {
		return nil, fmt.Errorf("logos.json: %w", err)
	}
	// bestes Logo je Sender: Hauptprogramm, in Gebrauch, PNG/JPEG, groß
	type pick struct {
		url   string
		score int
	}
	best := map[string]pick{}
	for _, l := range lgs {
		f := ""
		if l.Format != nil {
			f = strings.ToUpper(*l.Format)
		}
		u, err := url.Parse(l.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		var sc int
		switch f {
		case "PNG", "JPEG":
			sc = 3 << 28
		case "WEBP", "GIF":
			sc = 2 << 28
		default: // SVG, AVIF, APNG: nicht ohne Weiteres lesbar
			continue
		}
		if l.Feed == nil || *l.Feed == "" {
			sc += 2 << 26
		}
		if l.InUse {
			sc += 1 << 26
		}
		sc += int(min(l.Width*l.Height, 1<<25))
		if b, ok := best[l.Channel]; !ok || sc > b.score {
			best[l.Channel] = pick{l.URL, sc}
		}
	}
	rank := map[string]int{"DE": 0, "AT": 1, "CH": 2, "LU": 3}
	type cand struct {
		url  string
		prio int
	}
	keys := map[string]cand{}
	for _, c := range chs {
		b, ok := best[c.ID]
		if !ok || c.Closed != nil && *c.Closed != "" {
			continue
		}
		r, ok := rank[c.Country]
		if !ok {
			r = 9
		}
		for i, n := range append([]string{c.Name}, c.AltNames...) {
			p := r * 2
			if i > 0 {
				p++ // Hauptname vor alternativen Namen
			}
			for _, k := range logoKeys(logoTokens(n)) {
				if len(k) < 2 {
					continue
				}
				if old, ok := keys[k]; !ok || p < old.prio {
					keys[k] = cand{b.url, p}
				}
			}
		}
	}
	ix := &logoIndex{Version: logoIndexVersion, Built: time.Now().Unix(), Logos: make(map[string]string, len(keys)), TV: map[string]tvLogo{}}
	for k, c := range keys {
		ix.Logos[k] = c.url
	}
	if len(ix.Logos) == 0 {
		return nil, errors.New("keine Sender")
	}
	return ix, nil
}

// typeErr: einzelnes Feld mit unerwartetem Typ – der Rest ist gelesen
// (die Datenbank wächst, ein neues Format soll nicht alles verhindern).
func typeErr(err error) bool {
	var te *json.UnmarshalTypeError
	return errors.As(err, &te)
}

// logos: Index der Senderlogos (aus dem Speicher, der Datei oder neu
// geladen; nil, wenn nicht verfügbar).
func (m *Manager) logos(ctx context.Context) *logoIndex {
	m.logoMu.Lock()
	defer m.logoMu.Unlock()
	// frisch: aktuelle Fassung mit tv-logos (die Hauptquelle) – fehlte sie
	// beim letzten Laden, wird nach logoRetry erneut versucht
	fresh := func(ix *logoIndex) bool {
		return ix != nil && ix.Version == logoIndexVersion && len(ix.TV) > 0 && time.Since(time.Unix(ix.Built, 0)) < logoIndexMaxAge
	}
	if m.logoIdx == nil && m.LogoIndexFile != "" {
		if b, err := os.ReadFile(m.LogoIndexFile); err == nil {
			var ix logoIndex
			if json.Unmarshal(b, &ix) == nil && len(ix.Logos)+len(ix.TV) > 0 {
				m.logoIdx = &ix
			}
		}
	}
	if fresh(m.logoIdx) || time.Since(m.logoTried) < logoRetry {
		return m.logoIdx
	}
	m.logoTried = time.Now()
	m.logoIdxErr = ""
	ix, err := m.fetchLogoIndex(ctx)
	if err != nil {
		m.logoIdxErr = stream.HideCredentials(err.Error())
		log.Printf("mediathek: Senderlogos nicht geladen: %v", err)
		return m.logoIdx // ältere Fassung, falls vorhanden
	}
	if len(ix.TV) == 0 && m.logoIdx != nil && len(m.logoIdx.TV) > 0 {
		ix.TV = m.logoIdx.TV // tv-logos diesmal nicht erreichbar: ältere Liste behalten
	}
	m.logoIdx = ix
	if m.LogoIndexFile != "" {
		if b, err := json.Marshal(ix); err == nil {
			_ = os.MkdirAll(filepath.Dir(m.LogoIndexFile), 0o750)
			tmp := m.LogoIndexFile + ".tmp"
			if os.WriteFile(tmp, b, 0o640) == nil {
				_ = os.Rename(tmp, m.LogoIndexFile)
			}
		}
	}
	log.Printf("mediathek: Senderlogos geladen: %d Namen von tv-logos, %d von iptv-org", len(ix.TV), len(ix.Logos))
	return ix
}

func (m *Manager) fetchLogoIndex(ctx context.Context) (*logoIndex, error) {
	api := m.LogoAPI
	if api == "" {
		api = LogoAPIDefault
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	get := func(name string) (io.ReadCloser, error) {
		u, err := url.Parse(strings.TrimRight(api, "/") + "/" + name)
		if err != nil {
			return nil, err
		}
		if err := m.publicHost(ctx, u); err != nil {
			return nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		req.Header.Set("User-Agent", m.Client.UserAgent)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("%s: HTTP %d", name, resp.StatusCode)
		}
		return struct {
			io.Reader
			io.Closer
		}{io.LimitReader(resp.Body, maxLogoJSON), resp.Body}, nil
	}
	// iptv-org
	ix, err := func() (*logoIndex, error) {
		chs, err := get("channels.json")
		if err != nil {
			return nil, err
		}
		defer chs.Close()
		lgs, err := get("logos.json")
		if err != nil {
			return nil, err
		}
		defer lgs.Close()
		return buildLogoIndex(chs, lgs)
	}()
	iptvErr := err
	if err != nil {
		log.Printf("mediathek: Senderdatenbank iptv-org nicht geladen: %v", err)
		ix = &logoIndex{Version: logoIndexVersion, Built: time.Now().Unix(), Logos: map[string]string{}, TV: map[string]tvLogo{}}
	}
	// tv-logos: Übersicht je Land (raw.githubusercontent.com, sonst jsDelivr)
	base := m.TVLogosBase
	if base == "" {
		base = TVLogosBase
	}
	mosaic := func(raw string) ([]byte, error) {
		u, _ := url.Parse(raw)
		if err := m.publicHost(ctx, u); err != nil {
			return nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		req.Header.Set("User-Agent", m.Client.UserAgent)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: HTTP %d", u.Host, resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	}
	var tvErr error
	for _, c := range tvLogoCountries {
		dir := strings.TrimRight(base, "/") + "/" + c + "/"
		b, err := mosaic(dir + "0_all_logos_mosaic.md")
		if mu := tvLogosMirror(dir + "0_all_logos_mosaic.md"); err != nil && mu != "" {
			rawErr := err
			if b, err = mosaic(mu); err == nil {
				log.Printf("mediathek: tv-logos (%s) über jsDelivr geladen – raw.githubusercontent.com: %v", c, rawErr)
			}
		}
		if err != nil {
			tvErr = err
			continue
		}
		addTVLogos(ix, b, dir) // Adressen immer von raw.githubusercontent.com (Spiegel beim Laden)
	}
	if tvErr != nil {
		log.Printf("mediathek: Senderlogos von tv-logos unvollständig: %v", tvErr)
		if len(ix.TV) == 0 {
			m.logoIdxErr = "tv-logos: " + stream.HideCredentials(tvErr.Error()) // für die Weboberfläche (unter logoMu)
		}
	}
	if len(ix.Logos)+len(ix.TV) == 0 {
		return nil, fmt.Errorf("keine Quelle erreichbar (tv-logos: %v; iptv-org: %v)", tvErr, iptvErr)
	}
	return ix, nil
}
