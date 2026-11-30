package vs

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// TestCustomShowBackdrop: Ein in der Weboberfläche gesetztes Banner einer
// Serie kommt in den DS-video-Apps an (backdrop_mtime, Backdrop get).
func TestCustomShowBackdrop(t *testing.T) {
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	serien := filepath.Join(dir, "serien")
	_ = os.MkdirAll(filepath.Join(serien, "HR", "Season 01"), 0o755)
	_ = os.WriteFile(filepath.Join(serien, "HR", "Season 01", "HR - S01E01.mkv"), []byte("x"), 0o644)
	cfg := *s.Cfg()
	cfg.Folders = append(cfg.Folders, config.Folder{Path: serien, Type: "tvshow"})
	s.SetCfg(cfg)
	if _, err := s.Lib.Scan(cfg.Folders); err != nil {
		t.Fatal(err)
	}
	shows, _ := s.Lib.Shows(nil, 0, 0)
	sh := shows[0]
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 9)))
	p := filepath.Join(dir, "banner.png")
	_ = os.WriteFile(p, b.Bytes(), 0o644)
	if _, ok := s.Lib.SetCustomImage("tvshow", sh.ID, "backdrop", p); !ok {
		t.Fatal("SetCustomImage")
	}
	sid := login(t, ts.URL)
	m := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShow"}, "version": {"1"}, "method": {"getinfo"}, "id": {"[" + strconv.Itoa(sh.ID) + "]"},
		"additional": {`["summary","backdrop_mtime","poster_mtime"]`}, "_sid": {sid}})
	list, _ := m["data"].(map[string]any)["tvshow"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["additional"].(map[string]any)["backdrop_mtime"] == nil {
		t.Fatalf("backdrop_mtime fehlt: %v", m)
	}
	resp, err := http.Get(ts.URL + "/webapi/entry.cgi?api=SYNO.VideoStation2.Backdrop&version=1&method=get&mapper_id=" + strconv.Itoa(sh.ID) + "&_sid=" + sid)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("Backdrop get: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// Mit App-Fassung (4:3) bekommen die DS-video-Apps diese, das
	// Änderungsdatum bleibt das des Banners.
	var jb bytes.Buffer
	_ = jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 4, 3)), nil)
	_ = os.WriteFile(library.AppBackdropVariant(p), jb.Bytes(), 0o644)
	resp, err = http.Get(ts.URL + "/webapi/entry.cgi?api=SYNO.VideoStation2.Backdrop&version=1&method=get&mapper_id=" + strconv.Itoa(sh.ID) + "&_sid=" + sid)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("App-Fassung: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}
