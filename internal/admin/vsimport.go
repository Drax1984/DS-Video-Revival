package admin

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"dsvideorevival/internal/vsimport"
)

const vsExportName = "videostation-export.sql"

// vsImportPath: Exportdatei muss im Datenordner des Pakets (Standard, siehe
// ExportScript) oder in einem Medienordner liegen und auf .sql enden.
func (h *Handler) vsImportPath(p string) (string, bool) {
	p = filepath.Clean(strings.TrimSpace(p))
	if !filepath.IsAbs(p) || !strings.HasSuffix(strings.ToLower(p), ".sql") {
		return "", false
	}
	if h.vsInDataDir(p) {
		return p, true
	}
	for _, f := range h.S.Cfg().Folders {
		root := filepath.Clean(f.Path)
		if strings.HasPrefix(p, root+string(filepath.Separator)) {
			return p, true
		}
	}
	return "", false
}

// vsInDataDir: Datei direkt im Datenordner des Pakets.
func (h *Handler) vsInDataDir(p string) bool {
	d := h.S.Cfg().DataDir
	return d != "" && filepath.Dir(p) == filepath.Clean(d)
}

// vsImport: Übernahme aus Video Station (GET: Anleitung, POST: prüfen/übernehmen).
// Die Exportdatei landet im Datenordner des Pakets: dort darf es sicher lesen
// (in freigegebenen Ordnern entscheiden die ACLs) und sonst niemand.
func (h *Handler) vsImport(w http.ResponseWriter, r *http.Request) {
	folders := h.S.Cfg().Folders
	def := ""
	dirs := []string{}
	if d := h.S.Cfg().DataDir; d != "" {
		def = filepath.Join(filepath.Clean(d), vsExportName)
		dirs = append(dirs, filepath.Clean(d))
	} else if len(folders) > 0 {
		def = filepath.Join(filepath.Clean(folders[0].Path), vsExportName)
	}
	for _, f := range folders {
		dirs = append(dirs, filepath.Clean(f.Path))
	}
	if r.Method == http.MethodGet {
		found := []string{}
		seen := map[string]bool{}
		for _, d := range dirs {
			p := filepath.Join(d, vsExportName)
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && !seen[p] {
				seen[p] = true
				found = append(found, p)
			}
		}
		writeJSON(w, map[string]any{"default_path": def, "script": vsimport.ExportScript(def, os.Getuid()), "found": found})
		return
	}
	var in struct {
		Action string `json:"action"` // analyze | apply | delete
		Path   string `json:"path"`
		vsimport.Options
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) != nil {
		jsonErr(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	p, ok := h.vsImportPath(in.Path)
	if !ok {
		jsonErr(w, http.StatusBadRequest, "Die Exportdatei muss im Datenordner von DS Video Revival oder in einem Medienordner liegen und auf .sql enden.")
		return
	}
	if in.Action == "delete" { // abbrechen: Exportdatei weg (nur im Datenordner, sonst File Station)
		if !h.vsInDataDir(p) {
			jsonErr(w, http.StatusBadRequest, "Die Datei liegt in einem Medienordner – bitte in der File Station löschen.")
			return
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = os.Remove(p + ".log")
		log.Printf("admin: Übernahme aus Video Station – Exportdatei gelöscht")
		writeJSON(w, map[string]any{"ok": true, "deleted": true})
		return
	}
	d, err := vsimport.Load(p)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, fs.ErrPermission) {
			msg += " – DS Video Revival darf die Datei nicht lesen. Das Script aus Schritt 1 (ab 0.7.3) legt sie im eigenen Datenordner ab und gibt sie dem Paket; bitte damit neu exportieren."
		}
		jsonErr(w, http.StatusBadRequest, msg)
		return
	}
	rep, plans, err := vsimport.Analyze(d, h.S.Lib, in.Options)
	rep.File = p
	if err != nil {
		msg := err.Error()
		if b, e := os.ReadFile(p + ".log"); e == nil && len(strings.TrimSpace(string(b))) > 0 {
			msg += " – Meldung des Exports: " + strings.TrimSpace(lastLinesAdmin(string(b), 3))
		}
		writeJSON(w, map[string]any{"ok": false, "error": msg, "report": rep})
		return
	}
	if in.Action == "apply" {
		rep = vsimport.Apply(h.S.Lib, rep, plans, in.Overwrite)
		log.Printf("admin: Übernahme aus Video Station – %d Positionen übernommen, %d neuere behalten (%d Einträge, %d zugeordnet)", rep.Applied, rep.Kept, rep.Entries, rep.Matched)
		if h.vsInDataDir(p) { // enthält Pfade und Stände aller Benutzer – nicht liegen lassen
			_ = os.Remove(p)
			_ = os.Remove(p + ".log")
			rep.Removed = true
		}
	}
	// Medienordner, die das Paket nicht lesen darf (dann fehlen ihre Videos)
	unreadable := []string{}
	for _, f := range folders {
		if _, err := os.ReadDir(f.Path); err != nil {
			unreadable = append(unreadable, f.Path)
		}
	}
	writeJSON(w, map[string]any{"ok": true, "report": rep, "unreadable": unreadable, "deletable": h.vsInDataDir(p)})
}

func lastLinesAdmin(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " ")
}
