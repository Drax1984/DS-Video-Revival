package admin

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/vs"
)

// TestVSImportDataDir: Die Exportdatei liegt standardmäßig im Datenordner des
// Pakets (dort darf es lesen); das Script übergibt sie dem Paket. Nicht
// lesbare Dateien bekommen einen Hinweis, nach dem Übernehmen wird die Datei
// im Datenordner gelöscht.
func TestVSImportDataDir(t *testing.T) {
	data, media := t.TempDir(), t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = data
	cfg.Folders = []config.Folder{{Path: media, Type: "movie"}}
	lib, _ := library.Open(filepath.Join(data, "lib.json"))
	s := &vs.Server{Lib: lib, Auth: &auth.Adapter{}}
	s.SetCfg(cfg)
	h := &Handler{S: s}
	rec := httptest.NewRecorder()
	h.vsImport(rec, httptest.NewRequest("GET", "/dsvr/api/vsimport", nil))
	var g struct {
		Default string `json:"default_path"`
		Script  string `json:"script"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &g)
	want := filepath.Join(data, vsExportName)
	if g.Default != want || !strings.Contains(g.Script, `OUT="`+want+`"`) || !strings.Contains(g.Script, "chown ") {
		t.Fatalf("Standard: %+v", g)
	}
	for p, ok := range map[string]bool{want: true, filepath.Join(media, "x.sql"): true, filepath.Join(data, "sub", "x.sql"): false, "/etc/x.sql": false} {
		if _, got := h.vsImportPath(p); got != ok {
			t.Errorf("%s: %v", p, got)
		}
	}
	// Prüfen: Antwort sagt, ob die Datei löschbar ist und welche Ordner nicht lesbar sind
	dump := "-- dsvr-user anna:1026\nCOPY public.video_file (id, path) FROM stdin;\n1\t/volume1/video/a.mkv\n\\.\n" +
		"COPY public.watch_status (id, uid, video_file_id, position) FROM stdin;\n1\t1026\t1\t60\n\\.\n"
	_ = os.WriteFile(want, []byte(dump), 0o600)
	_ = os.WriteFile(want+".log", nil, 0o600)
	cfg.Folders = append(cfg.Folders, config.Folder{Path: filepath.Join(media, "fehlt"), Type: "movie"})
	s.SetCfg(cfg)
	rec = httptest.NewRecorder()
	h.vsImport(rec, httptest.NewRequest("POST", "/dsvr/api/vsimport", strings.NewReader(`{"action":"analyze","path":"`+want+`"}`)))
	var a struct {
		OK         bool     `json:"ok"`
		Deletable  bool     `json:"deletable"`
		Unreadable []string `json:"unreadable"`
		Report     struct {
			Entries  int `json:"entries"`
			LibFiles int `json:"lib_files"`
		} `json:"report"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &a)
	if !a.OK || !a.Deletable || len(a.Unreadable) != 1 || a.Report.Entries != 1 || a.Report.LibFiles != 0 {
		t.Fatalf("Prüfen: %s", rec.Body.String())
	}
	// Abbrechen: Datei im Datenordner löschen, im Medienordner nicht
	rec = httptest.NewRecorder()
	h.vsImport(rec, httptest.NewRequest("POST", "/dsvr/api/vsimport", strings.NewReader(`{"action":"delete","path":"`+filepath.Join(media, "x.sql")+`"}`)))
	if rec.Code != 400 {
		t.Fatalf("Medienordner gelöscht? %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.vsImport(rec, httptest.NewRequest("POST", "/dsvr/api/vsimport", strings.NewReader(`{"action":"delete","path":"`+want+`"}`)))
	if _, err := os.Stat(want); rec.Code != 200 || err == nil {
		t.Fatalf("löschen: %d %v", rec.Code, err)
	}
	if _, err := os.Stat(want + ".log"); err == nil {
		t.Fatal("Protokoll nicht gelöscht")
	}
	if os.Getuid() != 0 { // root liest alles
		_ = os.WriteFile(want, []byte("x"), 0o000)
		rec = httptest.NewRecorder()
		h.vsImport(rec, httptest.NewRequest("POST", "/dsvr/api/vsimport", strings.NewReader(`{"action":"analyze","path":"`+want+`"}`)))
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), "neu exportieren") {
			t.Fatalf("nicht lesbar: %d %s", rec.Code, rec.Body.String())
		}
	}
}
