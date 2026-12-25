package vsimport

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"dsvideorevival/internal/library"
)

// Tabellen, die der Export enthält (pg_dump -t …).
var wantTables = map[string]bool{"video_file": true, "mapper": true, "watch_status": true}

// Kandidaten für die Spalten der Position und des Zeitpunkts (nicht belegt,
// daher über den Namen gesucht und in der Prüfung angezeigt).
var (
	posCols  = []string{"position", "last_position", "watch_position", "play_position", "pos", "progress"}
	timeCols = []string{"modify_date", "update_date", "last_update", "last_watch_date", "mtime", "modified", "create_date"}
)

// Options der Übernahme.
type Options struct {
	From      string `json:"from"`      // Pfadanfang in Video Station (z.B. /volume1/video)
	To        string `json:"to"`        // … ersetzt durch (z.B. /volume2/video)
	Overwrite bool   `json:"overwrite"` // vorhandene Positionen überschreiben
}

// UserReport: je DSM-Benutzer.
type UserReport struct {
	Account string `json:"account"`
	UID     int    `json:"uid"`
	Entries int    `json:"entries"`
	Matched int    `json:"matched"`
}

// Report: Ergebnis der Prüfung bzw. Übernahme.
type Report struct {
	File        string         `json:"file"`
	Tables      map[string]int `json:"tables"`
	Columns     []string       `json:"columns"` // Spalten von watch_status
	PosColumn   string         `json:"pos_column"`
	TimeColumn  string         `json:"time_column"`
	Unit        string         `json:"unit"` // "s" oder "ms"
	Entries     int            `json:"entries"`
	Matched     int            `json:"matched"`
	BySuffix    int            `json:"by_suffix"` // über Ordner/Dateiname zugeordnet
	ByName      int            `json:"by_name"`   // nur über den Dateinamen zugeordnet (eindeutig)
	LibFiles    int            `json:"lib_files"` // Videos in der Bibliothek (0: nichts eingelesen)
	Users       []UserReport   `json:"users"`
	UnknownUIDs []int          `json:"unknown_uids,omitempty"`
	Unmatched   []string       `json:"unmatched,omitempty"` // Beispiele
	Applied     int            `json:"applied"`
	Kept        int            `json:"kept"` // vorhandene neuere Positionen behalten
	Done        bool           `json:"done"`
	Removed     bool           `json:"removed,omitempty"` // Exportdatei danach gelöscht
}

type plan struct {
	account string
	fileID  int
	pos     float64
	at      int64
}

// Load liest die Exportdatei.
func Load(path string) (*Dump, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("Exportdatei nicht lesbar: %w", err)
	}
	defer f.Close()
	return Parse(f, wantTables)
}

func pick(t *Table, names []string, contains string) string {
	for _, n := range names {
		if t.Col(n) >= 0 {
			return n
		}
	}
	if contains != "" {
		for _, c := range t.Cols {
			if strings.Contains(strings.ToLower(c), contains) {
				return c
			}
		}
	}
	return ""
}

func parseTime(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	for _, l := range []string{"2006-01-02 15:04:05.999999-07", "2006-01-02 15:04:05.999999-07:00", "2006-01-02 15:04:05-07",
		"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", time.RFC3339Nano} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t.Unix(), true
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 1_000_000_000 {
		if n > 100_000_000_000 {
			n /= 1000
		}
		return n, true
	}
	return 0, false
}

func suffixKey(p string) string {
	p = filepath.ToSlash(filepath.Clean(p))
	parts := strings.Split(p, "/")
	if len(parts) >= 2 {
		return strings.ToLower(parts[len(parts)-2] + "/" + parts[len(parts)-1])
	}
	return strings.ToLower(p)
}

// nameKey: nur der Dateiname (eigener Schlüsselraum, beginnt mit \x00).
func nameKey(p string) string {
	return "\x00" + strings.ToLower(filepath.Base(filepath.ToSlash(p)))
}

// Analyze ordnet die Einträge den Dateien der Bibliothek zu (ohne zu ändern).
func Analyze(d *Dump, lib *library.Index, opt Options) (Report, []plan, error) {
	rep := Report{Tables: map[string]int{}}
	for n, t := range d.Tables {
		rep.Tables[n] = len(t.Rows)
	}
	vf, ws := d.Tables["video_file"], d.Tables["watch_status"]
	if vf == nil || ws == nil {
		return rep, nil, errors.New("In der Datei fehlen die Tabellen video_file bzw. watch_status – ist die Video-Station-Datenbank auf dieser NAS noch vorhanden? (Ausgabe des Exports prüfen)")
	}
	rep.Columns = append([]string{}, ws.Cols...)
	iID, iPath := vf.Col("id"), vf.Col("path")
	iUID, iVF := ws.Col("uid"), ws.Col("video_file_id")
	if iID < 0 || iPath < 0 || iUID < 0 || iVF < 0 {
		return rep, nil, errors.New("Spalten in der Datei passen nicht (erwartet: video_file.id/path, watch_status.uid/video_file_id)")
	}
	rep.PosColumn = pick(ws, posCols, "position")
	rep.TimeColumn = pick(ws, timeCols, "")
	if rep.PosColumn == "" {
		return rep, nil, fmt.Errorf("Spalte mit der Wiedergabeposition nicht erkannt (Spalten: %s)", strings.Join(ws.Cols, ", "))
	}
	iPos, iTime := ws.Col(rep.PosColumn), ws.Col(rep.TimeColumn)
	paths := map[string]string{}
	for _, r := range vf.Rows {
		if r[iID] != nil && r[iPath] != nil {
			paths[*r[iID]] = *r[iPath]
		}
	}
	// Dateien der Bibliothek: exakt, über „Ordner/Dateiname“ und zuletzt nur
	// über den Dateinamen (beides nur, wenn eindeutig – Ordner umbenannt oder
	// Filme umsortiert)
	exact := map[string]library.FileRef{}
	suffix, name := map[string]library.FileRef{}, map[string]library.FileRef{}
	dup := map[string]bool{}
	for _, f := range lib.FileRefs() {
		if strings.Contains(f.Path, "://") { // TV-Mediathek
			continue
		}
		rep.LibFiles++
		exact[f.Path] = f
		for _, k := range []string{suffixKey(f.Path), nameKey(f.Path)} {
			m := suffix
			if strings.HasPrefix(k, "\x00") {
				m = name
			}
			if _, ok := m[k]; ok {
				dup[k] = true
			}
			m[k] = f
		}
	}
	seenMiss := map[string]bool{}
	from, to := strings.TrimRight(strings.TrimSpace(opt.From), "/"), strings.TrimRight(strings.TrimSpace(opt.To), "/")
	users := map[int]*UserReport{}
	unknown := map[int]bool{}
	var out []plan
	var over, withDur int
	for _, r := range ws.Rows {
		if r[iUID] == nil || r[iVF] == nil || r[iPos] == nil {
			continue
		}
		uid, err := strconv.Atoi(*r[iUID])
		if err != nil {
			continue
		}
		pos, err := strconv.ParseFloat(*r[iPos], 64)
		if err != nil || pos <= 0 {
			continue
		}
		rep.Entries++
		acc, ok := d.Users[uid]
		if !ok {
			unknown[uid] = true
			continue
		}
		u := users[uid]
		if u == nil {
			u = &UserReport{Account: acc, UID: uid}
			users[uid] = u
		}
		u.Entries++
		p, ok := paths[*r[iVF]]
		if !ok {
			continue
		}
		if from != "" && (p == from || strings.HasPrefix(p, from+"/")) {
			p = to + strings.TrimPrefix(p, from)
		}
		f, ok := exact[p]
		if !ok {
			k := suffixKey(p)
			if f2, ok2 := suffix[k]; ok2 && !dup[k] {
				f, ok = f2, true
				rep.BySuffix++
			}
		}
		if !ok {
			k := nameKey(p)
			if f2, ok2 := name[k]; ok2 && !dup[k] {
				f, ok = f2, true
				rep.ByName++
			}
		}
		if !ok {
			if len(rep.Unmatched) < 10 && !seenMiss[p] {
				seenMiss[p] = true
				rep.Unmatched = append(rep.Unmatched, p)
			}
			continue
		}
		u.Matched++
		rep.Matched++
		at := time.Now().Unix()
		if iTime >= 0 && r[iTime] != nil {
			if t, ok := parseTime(*r[iTime]); ok {
				at = t
			}
		}
		if f.Duration > 0 {
			withDur++
			if pos > f.Duration*1.2 {
				over++
			}
		}
		out = append(out, plan{account: acc, fileID: f.ID, pos: pos, at: at})
	}
	// Einheit: liegen die meisten Positionen weit hinter dem Filmende, sind es Millisekunden.
	rep.Unit = "s"
	if withDur > 0 && over*2 > withDur {
		rep.Unit = "ms"
		for i := range out {
			out[i].pos /= 1000
		}
	}
	for uid := range unknown {
		rep.UnknownUIDs = append(rep.UnknownUIDs, uid)
	}
	sort.Ints(rep.UnknownUIDs)
	for _, u := range users {
		rep.Users = append(rep.Users, *u)
	}
	sort.Slice(rep.Users, func(i, j int) bool { return rep.Users[i].Account < rep.Users[j].Account })
	return rep, out, nil
}

// Apply übernimmt die zugeordneten Positionen.
func Apply(lib *library.Index, rep Report, plans []plan, overwrite bool) Report {
	for _, p := range plans {
		if lib.ImportWatch(p.account, p.fileID, int(p.pos), p.at, overwrite) {
			rep.Applied++
		} else {
			rep.Kept++
		}
	}
	rep.Done = true
	return rep
}

// ExportScript: Befehl für DSM (Aufgabenplaner als root oder per SSH nach
// „sudo -i“). Schreibt die DSM-Benutzer (Name:UID) und die drei Tabellen der
// Video-Station-Datenbank in out, Fehlermeldungen in out.log, und übergibt
// beide dem Benutzer des Pakets (uid) – nur er darf sie lesen. „chmod 644“
// allein half nicht: in freigegebenen Ordnern gelten die Windows-ACLs von DSM.
func ExportScript(out string, uid int) string {
	return `OUT="` + out + `"
{ awk -F: '$3>=1024 {print "-- dsvr-user " $1 ":" $3}' /etc/passwd
  sudo -u postgres pg_dump -d video_metadata --data-only -t video_file -t mapper -t watch_status
} > "$OUT" 2> "$OUT.log"; chown ` + strconv.Itoa(uid) + ` "$OUT" "$OUT.log"; chmod 600 "$OUT" "$OUT.log"`
}
