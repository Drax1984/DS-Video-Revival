package admin

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"dsvideorevival/internal/vsimport"
)

const vsExportName = "videostation-export.sql"

// vsImportPath: Exportdatei muss in einem Medienordner liegen (dort darf das
// Paket lesen) und auf .sql enden.
func (h *Handler) vsImportPath(p string) (string, bool) {
	p = filepath.Clean(strings.TrimSpace(p))
	if !filepath.IsAbs(p) || !strings.HasSuffix(strings.ToLower(p), ".sql") {
		return "", false
	}
	for _, f := range h.S.Cfg().Folders {
		root := filepath.Clean(f.Path)
		if strings.HasPrefix(p, root+string(filepath.Separator)) {
			return p, true
		}
	}
	return "", false
}

// vsImport: Übernahme aus Video Station (GET: Anleitung, POST: prüfen/übernehmen).
func (h *Handler) vsImport(w http.ResponseWriter, r *http.Request) {
	folders := h.S.Cfg().Folders
	def := ""
	if len(folders) > 0 {
		def = filepath.Join(filepath.Clean(folders[0].Path), vsExportName)
	}
	if r.Method == http.MethodGet {
		found := []string{}
		seen := map[string]bool{}
		for _, f := range folders {
			p := filepath.Join(filepath.Clean(f.Path), vsExportName)
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && !seen[p] {
				seen[p] = true
				found = append(found, p)
			}
		}
		writeJSON(w, map[string]any{"default_path": def, "script": vsimport.ExportScript(def), "found": found})
		return
	}
	var in struct {
		Action string `json:"action"` // analyze | apply
		Path   string `json:"path"`
		vsimport.Options
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) != nil {
		jsonErr(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	p, ok := h.vsImportPath(in.Path)
	if !ok {
		jsonErr(w, http.StatusBadRequest, "Die Exportdatei muss in einem Medienordner liegen und auf .sql enden.")
		return
	}
	d, err := vsimport.Load(p)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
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
	}
	writeJSON(w, map[string]any{"ok": true, "report": rep})
}

func lastLinesAdmin(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " ")
}
