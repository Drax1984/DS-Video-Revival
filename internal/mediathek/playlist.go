package mediathek

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// Senderlisten: IPTV-Listen im Format M3U/M3U8 (#EXTINF-Einträge mit
// Internetadressen), in der Weboberfläche hochgeladen. Jeder Sender wird eine
// Folge der Serie des Abos, in der Reihenfolge der Liste. Gespielt wird direkt
// die Adresse aus der Liste – wie bei den Livestreams der Sender lädt der
// Player einer HLS-Adresse (.m3u8) Teillisten und Segmente selbst.

const (
	MaxListBytes   = 16 << 20
	MaxListEntries = 1000
)

// ListEntry: ein Sender der Liste.
type ListEntry struct {
	Name     string
	URL      string
	Logo     string  // tvg-logo
	Group    string  // group-title bzw. #EXTGRP
	Duration float64 // aus #EXTINF; ≤ 0 = Livestream
	// Program: Dienst im Transportstrom (#EXTVLCOPT:program=…), wenn der
	// Receiver mehrere Programme in einem Strom sendet (z.B. PCTV Broadway).
	Program int
}

// listFreqRe: Frequenz hinter dem Sendernamen („Das Erste HD @ 11493 MHz“,
// Senderlisten von PCTV Broadway) – stört Logo- und Programmzuordnung.
var listFreqRe = regexp.MustCompile(`(?i)\s*@\s*\d{2,6}(?:[.,]\d+)?\s*[MG]Hz\s*$`)

// ParsedList: eingelesene Senderliste.
type ParsedList struct {
	Entries []ListEntry
	Skipped int // ohne http/https-Adresse (rtsp, udp, relativ …) oder doppelt
	Cut     int // über MaxListEntries hinaus
}

var (
	ErrNoList    = errors.New("Keine Senderliste: erwartet wird eine M3U/M3U8-Datei mit #EXTINF-Einträgen und Internetadressen.")
	ErrHLSStream = errors.New("Die Datei ist selbst ein einzelner Videostream (HLS-Liste mit Segmenten), keine Senderliste.")
	ErrEmptyList = errors.New("Die Liste enthält keine Sender mit http/https-Adresse.")
)

var listAttrRe = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)

// ParseList liest eine Senderliste.
func ParseList(b []byte) (ParsedList, error) {
	var out ParsedList
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	s := string(b)
	if !utf8.ValidString(s) { // ältere Listen: Latin-1
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		s = string(r)
	}
	var cur *ListEntry
	seen := map[string]bool{}
	urls, program := 0, 0
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXT-X-TARGETDURATION"), strings.HasPrefix(line, "#EXT-X-STREAM-INF"),
			strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE"):
			return ParsedList{}, ErrHLSStream
		case strings.HasPrefix(line, "#EXTINF:"):
			e := parseExtInf(line[len("#EXTINF:"):])
			cur = &e
		case strings.HasPrefix(strings.ToLower(line), "#extvlcopt:program="):
			program, _ = strconv.Atoi(strings.TrimSpace(line[len("#EXTVLCOPT:program="):]))
		case strings.HasPrefix(line, "#EXTGRP:"):
			if cur != nil && cur.Group == "" {
				cur.Group = strings.TrimSpace(line[len("#EXTGRP:"):])
			}
		case strings.HasPrefix(line, "#"):
		default:
			urls++
			e := ListEntry{Duration: -1}
			if cur != nil {
				e = *cur
			}
			if program > 0 {
				e.Program = program
			}
			cur, program = nil, 0
			if i := strings.IndexByte(line, '|'); i > 0 { // Kodi: „adresse|User-Agent=…“
				line = line[:i]
			}
			u, err := url.Parse(line)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || seen[u.String()] {
				out.Skipped++
				continue
			}
			seen[u.String()] = true
			e.URL = u.String()
			if e.Name == "" {
				e.Name = nameFromURL(u)
			}
			if lu, err := url.Parse(e.Logo); err != nil || (lu.Scheme != "http" && lu.Scheme != "https") || lu.Host == "" {
				e.Logo = ""
			}
			if len(out.Entries) >= MaxListEntries {
				out.Cut++
				continue
			}
			out.Entries = append(out.Entries, e)
		}
	}
	switch {
	case urls == 0:
		return ParsedList{}, ErrNoList
	case len(out.Entries) == 0:
		return ParsedList{}, ErrEmptyList
	}
	return out, nil
}

// parseExtInf: „-1 tvg-logo="…" group-title="News",Das Erste HD“.
func parseExtInf(s string) ListEntry {
	var e ListEntry
	comma, quoted := -1, false
	for i, c := range s {
		if c == '"' {
			quoted = !quoted
		} else if c == ',' && !quoted {
			comma = i
			break
		}
	}
	head := s
	if comma >= 0 {
		head, e.Name = s[:comma], strings.TrimSpace(s[comma+1:])
		if n := listFreqRe.ReplaceAllString(e.Name, ""); n != "" {
			e.Name = n
		}
	}
	dur := head
	if i := strings.IndexAny(dur, " \t"); i >= 0 {
		dur = dur[:i]
	}
	e.Duration, _ = strconv.ParseFloat(strings.TrimSpace(dur), 64)
	if e.Duration == 0 {
		e.Duration = -1
	}
	for _, m := range listAttrRe.FindAllStringSubmatch(head, -1) {
		v := strings.TrimSpace(m[2])
		switch strings.ToLower(m[1]) {
		case "tvg-logo":
			e.Logo = v
		case "group-title":
			e.Group = v
		case "tvg-name":
			if e.Name == "" {
				e.Name = v
			}
		}
	}
	return e
}

// nameFromURL: Name für Einträge ohne #EXTINF („…/daserste/master.m3u8“ →
// „daserste“).
func nameFromURL(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		n := strings.TrimSuffix(parts[i], path.Ext(parts[i]))
		switch strings.ToLower(n) {
		case "", "index", "master", "playlist", "live", "stream", "manifest", "chunklist", "hls", "mono", "main":
			continue
		}
		return n
	}
	return u.Hostname()
}

// listAbo: Sender eines Abos aus der hochgeladenen Senderliste.
func (m *Manager) listAbo(ctx context.Context, a config.MediathekAbo) ([]library.MediathekEntry, error) {
	if m.ListDir == "" {
		return nil, errors.New("Senderlisten nicht verfügbar (Datenordner unbekannt)")
	}
	p := filepath.Join(m.ListDir, filepath.Base(a.Playlist))
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, errors.New("Senderliste fehlt – bitte neu hochladen")
	}
	l, err := ParseList(b)
	if err != nil {
		return nil, err
	}
	var at int64
	if st, err := os.Stat(p); err == nil {
		at = st.ModTime().Unix()
	}
	// Logos: Remote.Logo hält nur das tvg-logo der Liste; Picon des Receivers
	// und Logos nach dem Namen sucht listLogos beim Laden der Bilder (mit der
	// dann aktuellen Senderdatenbank).
	return ListEntries(l, a, at), nil
}

// listLogoURLs: Logo-Adressen eines Senders ohne Senderdatenbank – tvg-logo
// aus der Liste, dann Picon des Receivers (Enigma2/OpenWebif).
func listLogoURLs(t library.MediathekImage, receiver string) (out []string, picon bool) {
	out = append(out, strings.Fields(t.Logo)...)
	pc := e2PiconURLs(t.URL, t.Title, receiver)
	for _, u := range pc {
		if !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out, len(pc) > 0
}

// namedLogoURLs: Logos nach dem Sendernamen – tv-logos (dahinter dieselben
// Dateien über den Spiegel jsDelivr, falls raw.githubusercontent.com nicht
// erreichbar ist), dann iptv-org.
func namedLogoURLs(ix *logoIndex, name string) []string {
	var tv, mirror, other []string
	for _, u := range ix.candidates(name) {
		if mu := tvLogosMirror(u); mu != "" {
			tv, mirror = append(tv, u), append(mirror, mu)
		} else {
			other = append(other, u)
		}
	}
	return slices.Concat(tv, mirror, other)
}

var e2RefRe = regexp.MustCompile(`^/?((?:[0-9A-Fa-f]+:){10})`)

// e2PiconURLs: Senderlogo (Picon) vom Enigma2-Receiver, wenn die Adresse ein
// Receiver-Strom ist (http://box:8001/1:0:19:EF10:421:1:C00000:0:0:0:).
// OpenWebif liefert Picons unter /picon/<Dienstreferenz mit „_“>.png (Port 80
// der Box); wie OpenWebif auch mit Diensttyp 1 und nach dem Sendernamen
// („prosiebenhd.png“).
func e2PiconURLs(raw, name, receiver string) []string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	m := e2RefRe.FindStringSubmatch(u.Path)
	if m == nil {
		return nil
	}
	f := strings.Split(strings.TrimSuffix(m[1], ":"), ":")
	base := url.URL{Scheme: u.Scheme, Host: u.Hostname(), User: u.User}
	if strings.Contains(base.Host, ":") { // IPv6
		base.Host = "[" + base.Host + "]"
	}
	if r, err := url.Parse(receiver); receiver != "" && err == nil && r.Host != "" { // angegebene Weboberfläche
		base = *r
		base.Path = strings.TrimRight(r.Path, "/")
	}
	prefix := base.Path
	var out []string
	seen := map[string]bool{}
	add := func(file string) {
		b := base
		b.Path = prefix + "/picon/" + file
		if s := b.String(); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(strings.Join(f, "_") + ".png")
	if f[2] != "1" { // HD-Dienste (Typ 19, 25 …): Picons meist mit Typ 1
		g := append([]string(nil), f...)
		g[2] = "1"
		add(strings.Join(g, "_") + ".png")
	}
	if n := snpName(name); n != "" {
		add(n + ".png")
	}
	return out
}

// snpName: Picon-Dateiname nach dem Sendernamen (wie OpenWebif: klein, „&“ →
// „and“, „+“ → „plus“, „*“ → „star“, nur Buchstaben und Ziffern).
func snpName(name string) string {
	s := logoFold.Replace(strings.ToLower(name))
	s = strings.NewReplacer("&", "and", "+", "plus", "*", "star").Replace(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ListEntries: Folgen eines Abos aus der Senderliste – Staffel 1, Folge =
// Platz in der Liste (nach dem Filter „Titel enthält“). at: Zeitpunkt des
// Hochladens; je Platz eine Sekunde früher, denn Weboberfläche, DS-video- und
// Jellyfin-Apps zeigen die Mediathek „neueste zuerst“ – so steht der erste
// Sender oben.
func ListEntries(l ParsedList, a config.MediathekAbo, at int64) []library.MediathekEntry {
	var out []library.MediathekEntry
	for _, e := range l.Entries {
		if a.Title != "" && !strings.Contains(strings.ToLower(e.Name), strings.ToLower(a.Title)) {
			continue
		}
		h := sha1.Sum([]byte(e.URL))
		me := library.MediathekEntry{Abo: a.ID, Show: a.ShowName(), Key: "l" + hex.EncodeToString(h[:8]), Title: e.Name,
			Season: 1, Episode: len(out) + 1, Time: at - int64(len(out)), Summary: e.Group, URL: e.URL, Logo: e.Logo, Live: e.Duration <= 0, List: true,
			Program: e.Program}
		if e.Duration > 0 {
			me.Duration = e.Duration
		}
		out = append(out, me)
	}
	return out
}
