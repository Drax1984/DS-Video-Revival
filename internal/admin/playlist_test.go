package admin

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/mediathek"
	"dsvideorevival/internal/vs"
)

// TestMediathekPlaylist: Senderliste hochladen, als Abo speichern (Name frei,
// Thema = Dateiname); nicht mehr genutzte Listen werden beim Speichern
// aufgeräumt, frisch hochgeladene bleiben.
func TestMediathekPlaylist(t *testing.T) {
	data := t.TempDir()
	lib, _ := library.Open(filepath.Join(data, "lib.json"))
	srv := &vs.Server{Lib: lib}
	cfg := config.Defaults()
	cfg.DataDir = data
	srv.SetCfg(cfg)
	srv.Mediathek = mediathek.New(func() config.Config { return *srv.Cfg() }, lib, "test")
	srv.Mediathek.ListDir = filepath.Join(data, "playlists")
	h := &Handler{S: srv, CfgPath: filepath.Join(data, "config.json")}

	upload := func(body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.mediathekPlaylist(rec, httptest.NewRequest("POST", "/dsvr/api/mediathek/playlist", strings.NewReader(body)))
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	code, m := upload("#EXTM3U\n#EXTINF:-1,Das Erste\nhttps://example.org/a/master.m3u8\n#EXTINF:-1,Router\nrtsp://192.168.178.1/x\n")
	name, _ := m["playlist"].(string)
	if code != 200 || m["count"] != 1.0 || m["skipped"] != 1.0 || !config.PlaylistNameRe.MatchString(name) {
		t.Fatalf("Hochladen: %d %v", code, m)
	}
	if _, err := os.Stat(filepath.Join(data, "playlists", name)); err != nil {
		t.Fatal(err)
	}
	if code, m := upload("<html>kaputt</html>"); code != 400 || m["error"] == "" {
		t.Fatalf("ungültige Liste: %d %v", code, m)
	}

	// alte, nicht genutzte Liste: wird beim Speichern entfernt
	old := filepath.Join(data, "playlists", "liste-1.m3u8")
	_ = os.WriteFile(old, []byte("#EXTM3U\nhttps://example.org/x.m3u8\n"), 0o640)
	_ = os.Chtimes(old, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour))
	fresh := filepath.Join(data, "playlists", "liste-2.m3u8")
	_ = os.WriteFile(fresh, []byte("#EXTM3U\nhttps://example.org/y.m3u8\n"), 0o640)

	body := `{"enabled":true,"abos":[{"id":"","name":"Live-TV","topic":"","playlist":"` + name + `","channel":"ARD","min_minutes":5}]}`
	rec := httptest.NewRecorder()
	h.mediathek(rec, httptest.NewRequest("POST", "/dsvr/api/mediathek", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("Speichern: %d %s", rec.Code, rec.Body)
	}
	abos := srv.Cfg().Mediathek.Abos
	if len(abos) != 1 || abos[0].Playlist != name || abos[0].Topic != "Senderliste" || abos[0].Name != "Live-TV" ||
		abos[0].Channel != "" || abos[0].MinMinutes != 0 || abos[0].ID == "" {
		t.Fatalf("Abo: %+v", abos)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("alte Liste nicht aufgeräumt")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("frische Liste gelöscht")
	}
	if _, err := os.Stat(filepath.Join(data, "playlists", name)); err != nil {
		t.Fatal("genutzte Liste gelöscht")
	}

	// ungültiger Dateiname wird abgelehnt
	rec = httptest.NewRecorder()
	h.mediathek(rec, httptest.NewRequest("POST", "/dsvr/api/mediathek", strings.NewReader(`{"enabled":true,"abos":[{"topic":"x","playlist":"../config.json"}]}`)))
	if rec.Code != 400 {
		t.Fatalf("Pfad aus dem Datenordner angenommen: %d", rec.Code)
	}
}

// TestReceiverFields: Anmeldung am Receiver – Passwort nur verdeckt in der
// Anzeige, verdeckt zurückgeschickt bleibt das gespeicherte; ohne Benutzer
// kein Passwort; alte Adresse wird übernommen.
func TestReceiverFields(t *testing.T) {
	data := t.TempDir()
	lib, _ := library.Open(filepath.Join(data, "lib.json"))
	srv := &vs.Server{Lib: lib}
	cfg := config.Defaults()
	cfg.DataDir = data
	srv.SetCfg(cfg)
	h := &Handler{S: srv, CfgPath: filepath.Join(data, "config.json")}
	_ = os.MkdirAll(filepath.Join(data, "playlists"), 0o750)
	_ = os.WriteFile(filepath.Join(data, "playlists", "liste-1.m3u8"), []byte("#EXTM3U\nhttp://192.168.178.20:8001/1:0:19:283D:3FB:1:C00000:0:0:0:\n"), 0o640)
	post := func(abo string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		h.mediathek(rec, httptest.NewRequest("POST", "/dsvr/api/mediathek", strings.NewReader(`{"enabled":true,"abos":[`+abo+`]}`)))
		if rec.Code != 200 {
			t.Fatalf("Speichern: %d %s", rec.Code, rec.Body)
		}
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return m["abos"].([]any)[0].(map[string]any)
	}
	got := post(`{"id":"a1","topic":"Senderliste","playlist":"liste-1.m3u8","receiver_host":" 192.168.178.20 ","receiver_port":20000,"receiver_user":"root","receiver_pass":"geheim"}`)
	if got["receiver_pass"] != "••••••" || got["receiver_host"] != "192.168.178.20" {
		t.Fatalf("Anzeige: %v", got)
	}
	if a := srv.Cfg().Mediathek.Abos[0]; a.ReceiverPass != "geheim" || a.ReceiverBase("") != "http://root:geheim@192.168.178.20:20000" {
		t.Fatalf("gespeichert: %+v %s", a, a.ReceiverBase(""))
	}
	post(`{"id":"a1","topic":"Senderliste","playlist":"liste-1.m3u8","receiver_port":20000,"receiver_user":"root","receiver_pass":"••••••"}`)
	if a := srv.Cfg().Mediathek.Abos[0]; a.ReceiverPass != "geheim" || a.ReceiverBase("box") != "http://root:geheim@box:20000" {
		t.Fatalf("verdeckt zurück: %+v", a)
	}
	post(`{"id":"a1","topic":"Senderliste","playlist":"liste-1.m3u8","receiver_pass":"geheim"}`)
	if a := srv.Cfg().Mediathek.Abos[0]; a.ReceiverPass != "" || a.ReceiverBase("box") != "http://box" {
		t.Fatalf("ohne Benutzer: %+v", a)
	}
	rec := httptest.NewRecorder()
	h.mediathek(rec, httptest.NewRequest("POST", "/dsvr/api/mediathek", strings.NewReader(`{"enabled":true,"abos":[{"topic":"x","playlist":"liste-1.m3u8","receiver_host":"http://box"}]}`)))
	if rec.Code != 400 {
		t.Fatalf("Adresse statt Rechner angenommen: %d", rec.Code)
	}
	// alte Angabe (Testpaket 0015) beim Laden übernommen
	_ = os.WriteFile(h.CfgPath, []byte(`{"mediathek":{"abos":[{"id":"a1","topic":"Senderliste","playlist":"liste-1.m3u8","receiver":"http://root:pw@192.168.178.20:20000/"}]}}`), 0o600)
	c, err := config.Load(h.CfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if a := c.Mediathek.Abos[0]; a.Receiver != "" || a.ReceiverHost != "192.168.178.20" || a.ReceiverPort != 20000 || a.ReceiverUser != "root" || a.ReceiverPass != "pw" {
		t.Fatalf("Übernahme: %+v", a)
	}
}
