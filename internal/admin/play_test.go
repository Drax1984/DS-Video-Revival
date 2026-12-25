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
	"dsvideorevival/internal/stream"
	"dsvideorevival/internal/vs"
)

// Wiedergabe in der Weboberfläche: Einstellung „Umwandlung“ und „anderer
// Player“ (force=direct → Originaldatei mit Adresse ohne Anmeldung).
func TestPlayTranscodeSetting(t *testing.T) {
	dir := t.TempDir()
	media := filepath.Join(dir, "filme")
	_ = os.MkdirAll(media, 0o755)
	_ = os.WriteFile(filepath.Join(media, "Film B (2001).mkv"), []byte{0x1a, 0x45, 0xdf, 0xa3, 1, 2, 3}, 0o644)
	lib, _ := library.Open(filepath.Join(dir, "lib.json"))
	cfg := config.Defaults()
	cfg.AuthMode = "local"
	cfg.Folders = []config.Folder{{Path: media, Type: "movie"}}
	if _, err := lib.Scan(cfg.Folders); err != nil {
		t.Fatal(err)
	}
	srv := &vs.Server{Lib: lib, Streams: stream.NewManager()}
	srv.SetCfg(cfg)
	srv.HLS = stream.NewHLSManager("/nicht/vorhanden/ffmpeg", filepath.Join(dir, "hls"), 1)
	h := &Handler{S: srv, CfgPath: filepath.Join(dir, "config.json"), raw: map[string]rawToken{}}
	var fid int
	for i := 1; i < 10 && fid == 0; i++ {
		if _, ok := lib.File(i); ok {
			fid = i
		}
	}
	sess := auth.Session{Account: "anna", Key: "k"}
	play := func(force string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		body, _ := json.Marshal(map[string]any{"file_id": fid, "client": "browser", "force": force})
		h.play(rec, httptest.NewRequest("POST", "/dsvr/api/play", strings.NewReader(string(body))), sess)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	// anderer Player: immer Originaldatei
	code, m := play("direct")
	if code != 200 || m["mode"] != "direct" || !strings.HasPrefix(m["url"].(string), "/dsvr/media/raw/") || m["can_transcode"] != true {
		t.Fatalf("direct: %d %v", code, m)
	}
	c := *srv.Cfg()
	c.Transcode.OffWeb = true
	srv.SetCfg(c)
	// MKV im Browser: sonst Umwandlung, jetzt Original
	if code, m = play(""); code != 200 || m["mode"] != "direct" || m["can_transcode"] != false || !strings.Contains(m["reason"].(string), "ausgeschaltet") {
		t.Fatalf("aus: %d %v", code, m)
	}
	if code, _ = play("transcode"); code != 409 {
		t.Fatalf("Umwandeln trotz aus: %d", code)
	}
	// an, Datei kleiner als Mindestgröße: automatisch Original, „Umwandeln“ erlaubt
	c.Transcode.OffWeb, c.Transcode.MinMB = false, 1024
	srv.SetCfg(c)
	if code, m = play(""); m["mode"] != "direct" || m["can_transcode"] != true || !strings.Contains(m["reason"].(string), "1 GB") {
		t.Fatalf("Mindestgröße: %d %v", code, m)
	}
}
