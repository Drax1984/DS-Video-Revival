package admin

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"dsvideorevival/internal/library"
)

// Merkmale für die Filter der Mediathek in der Weboberfläche (Art, Sprache,
// Untertitel, Bildqualität) – je Film, bei Serien über alle Folgen
// zusammengefasst. Gefiltert wird im Browser (siehe app.js, filterDefs).

// filterInfo sammelt die Merkmale der Dateien eines Eintrags.
type filterInfo struct {
	german, subs       bool
	height             int
	files, live, origs int // origs: Dateien in Originalfassung
}

// subDirs: Dateinamen je Ordner (externe Untertitel; einmal je Abruf lesen).
type subDirs map[string][]string

func (d subDirs) names(dir string) []string {
	if n, ok := d[dir]; ok {
		return n
	}
	var out []string
	if es, err := os.ReadDir(dir); err == nil {
		for _, e := range es {
			if !e.IsDir() && subExt[strings.ToLower(filepath.Ext(e.Name()))] {
				out = append(out, e.Name())
			}
		}
	}
	d[dir] = out
	return out
}

var subExt = map[string]bool{".srt": true, ".vtt": true, ".ass": true, ".ssa": true, ".sub": true, ".idx": true, ".sup": true}

// origRe: Originalfassung laut Titel oder Dateiname („Film (OmU)“,
// „Film.2019.OV.1080p“, „(Originalversion mit Untertitel)“).
var (
	origRe = regexp.MustCompile(`(?i)(^|[^\pL\d])(omu|omdu|ov|originalversion|originalfassung|original mit untertiteln?|englische fassung)([^\pL\d]|$)`)
	omuRe  = regexp.MustCompile(`(?i)(^|[^\pL\d])(omu|omdu|original mit untertiteln?|mit untertiteln?)([^\pL\d]|$)`)
)

// langKind: „de“ (deutsch), „“ (unbekannt) oder „x“ (andere Sprache).
func langKind(l string) string {
	switch strings.ToLower(strings.TrimSpace(l)) {
	case "de", "deu", "ger", "german", "deutsch", "gsw", "bar":
		return "de"
	case "", "und", "unk", "mis", "mul", "zxx", "qaa":
		return ""
	}
	return "x"
}

func (fi *filterInfo) add(f library.File, title string, dirs subDirs) {
	fi.files++
	if f.IsLive() {
		fi.live++
	}
	orig := false
	defer func() {
		if orig {
			fi.origs++
		}
	}()
	name := title + " " + filepath.Base(f.Path)
	if p := f.Probe; p != nil {
		fi.height = max(fi.height, p.Height)
		if len(p.Subtitles) > 0 {
			fi.subs = true
		}
		for i, a := range p.AudioTracks {
			switch langKind(a.Language) {
			case "de":
				fi.german = true
			case "x":
				if i == 0 { // erste (Standard-)Tonspur in anderer Sprache
					orig = true
				}
			}
		}
	}
	if r := f.Remote; r != nil {
		if r.Subtitle != "" {
			fi.subs = true
		}
		if strings.EqualFold(r.Channel, "ARTE.FR") {
			orig = true
		}
	} else if !f.IsRemote() {
		base := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
		for _, n := range dirs.names(filepath.Dir(f.Path)) {
			if strings.HasPrefix(n, base) {
				fi.subs = true
				break
			}
		}
	}
	if origRe.MatchString(name) {
		orig = true
		if omuRe.MatchString(name) {
			fi.subs = true
		}
	}
}

// apply schreibt die Merkmale in den Eintrag der Liste. Originalton: keine
// deutsche Tonspur und mehr als die Hälfte der Dateien in Originalfassung
// (eine OmU-Folge macht aus einer Serie keine Originalfassung).
func (fi *filterInfo) apply(e *libEntry) {
	e.Orig = !fi.german && fi.origs*2 > fi.files
	e.Subs = fi.subs
	e.Height = fi.height
}

// showType: Art einer Serie – „live“ (nur Livestreams/Sender), „single“
// (Mediathek-Abo mit einer einzigen Sendung, ohne Serien-Metadaten: Film,
// Dokumentation) oder „series“.
func showType(fi filterInfo, sh library.Show, remote bool) string {
	switch {
	case fi.files > 0 && fi.live == fi.files:
		return "live"
	case remote && fi.files == 1 && (sh.Meta == nil || sh.Meta.NotFound):
		return "single"
	}
	return "series"
}
