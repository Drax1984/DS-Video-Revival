package vs

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// TestSamsungTVLibrary: Aufrufe von DS video 10.7.0 für Samsung-TV (Tizen 5.5)
// laut Mitschnitt – Serie öffnen (TVShow getinfo v2), Film abspielen
// (Streaming open mit Datei-ID als Zeichenkette), Plakat ohne Bild.
func TestSamsungTVLibrary(t *testing.T) {
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	serien := filepath.Join(dir, "serien")
	_ = os.MkdirAll(filepath.Join(serien, "Dark", "Season 01"), 0o755)
	_ = os.WriteFile(filepath.Join(serien, "Dark", "Season 01", "Dark - S01E01.mkv"), []byte("x"), 0o644)
	cfg := *s.Cfg()
	cfg.Folders = append(cfg.Folders, config.Folder{Path: serien, Type: "tvshow"})
	s.SetCfg(cfg)
	if _, err := s.Lib.Scan(cfg.Folders); err != nil {
		t.Fatal(err)
	}
	sid := login(t, ts.URL)

	shows := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation.TVShow"}, "version": {"2"}, "method": {"list"}, "library_id": {"0"},
		"offset": {"0"}, "limit": {"-1"}, "sort_by": {"added"}, "sort_direction": {"desc"}, "additional": {`["watched_ratio"]`}, "_sid": {sid}})
	list, _ := shows["data"].(map[string]any)["tvshows"].([]any)
	if len(list) != 1 {
		t.Fatalf("Serien: %v", shows)
	}
	showID := strconv.Itoa(int(list[0].(map[string]any)["id"].(float64)))
	info := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation.TVShow"}, "version": {"2"}, "method": {"getinfo"}, "id": {showID},
		"additional": {`["summary"]`}, "_sid": {sid}})
	got, _ := info["data"].(map[string]any)["tvshows"].([]any)
	if info["success"] != true || len(got) != 1 || got[0].(map[string]any)["title"] != "Dark" {
		t.Fatalf("TVShow getinfo: %v", info)
	}

	movies, _ := s.Lib.Items(library.Query{Kind: "movie"})
	if len(movies) == 0 {
		t.Fatal("keine Filme")
	}
	fid := strconv.Itoa(s.Lib.Files(movies[0])[0].ID)
	open := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "method": {"open"}, "version": {"1"},
		"file": {`{"id":"` + fid + `"}`}, "raw": {`{"profile":"hd_high"}`}, "_sid": {sid}})
	if open["success"] != true || open["data"].(map[string]any)["format"] != "raw" {
		t.Fatalf("Streaming open: %v", open)
	}
	// Der Player des Fernsehers holt die Datei selbst: stream_id statt id,
	// Werte in Anführungszeichen, kein Cookie, eigener User-Agent.
	stID := open["data"].(map[string]any)["stream_id"].(string)
	req, _ := http.NewRequest("GET", ts.URL+"/webapi/entry.cgi?api=SYNO.VideoStation2.Streaming&method=stream&version=1&stream_id="+
		url.QueryEscape(`"`+stID+`"`)+"&format=raw&_sid="+url.QueryEscape(`"`+sid+`"`), nil)
	req.Header.Set("User-Agent", "samsung-agent/1.1")
	req.Header.Set("Range", "bytes=0-")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") == "" {
		t.Fatalf("stream mit stream_id: %d %v", resp.StatusCode, resp.Header)
	}
	if m := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "method": {"close"}, "version": {"1"},
		"stream_id": {`"` + stID + `"`}, "format": {`"raw"`}, "_sid": {sid}}); m["success"] != true {
		t.Fatalf("close: %v", m)
	}
	if _, err := s.Streams.Get(stID, "anna"); err == nil {
		t.Fatal("Stream nach close noch offen")
	}

	// Plakat ohne Bild: Samsung-TV bekommt ein Platzhalterbild, andere 404
	poster := func(ua string) *http.Response {
		req, _ := http.NewRequest("GET", ts.URL+"/webapi/VideoStation/poster.cgi?type=tvshow&id="+showID+
			"&api=SYNO.VideoStation.Poster&method=getimage&version=1&_sid="+sid, nil)
		req.Header.Set("User-Agent", ua)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if r := poster("Mozilla/5.0 (SMART-TV; LINUX; Tizen 5.5) AppleWebKit/537.36"); r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/jpeg" || r.ContentLength < 500 {
		t.Fatalf("Platzhalter: %d %s %d", r.StatusCode, r.Header.Get("Content-Type"), r.ContentLength)
	}
	if r := poster("DS video/3.4.7"); r.StatusCode != 404 {
		t.Fatalf("andere Apps: %d", r.StatusCode)
	}
}

// TestSamsungTVFolder: Ordneransicht – Dateiobjekte für die Samsung-App mit
// Typ „file“, für die übrigen Apps unverändert mit dem Bibliothekstyp.
func TestSamsungTVFolder(t *testing.T) {
	ts, _, _ := newTestServer(t, "local")
	sid := login(t, ts.URL)
	list := func(ua, id string) []map[string]any {
		t.Helper()
		v := url.Values{"api": {"SYNO.VideoStation.Folder"}, "method": {"list"}, "version": {"1"}, "library_id": {"0"}, "offset": {"0"},
			"limit": {"-1"}, "id": {id}, "type": {"movie"}, "sort_by": {"filename"}, "sort_direction": {"asc"}, "_sid": {sid}}
		req, _ := http.NewRequest("POST", ts.URL+"/webapi/VideoStation/folder.cgi", strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", ua)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m struct {
			Data struct {
				Objects []map[string]any `json:"objects"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m.Data.Objects
	}
	const tv = "Mozilla/5.0 (SMART-TV; LINUX; Tizen 5.5) AppleWebKit/537.36"
	root := list(tv, "")
	if len(root) == 0 || root[0]["type"] != "folder" {
		t.Fatalf("Wurzel: %v", root)
	}
	folder := root[0]["id"].(string)
	for ua, want := range map[string]string{tv: "file", "Synology-DS_video_3.4.7": "movie"} {
		files := list(ua, folder)
		if len(files) == 0 {
			t.Fatalf("%s: leer", ua)
		}
		for _, o := range files {
			if o["type"] != want || o["additional"].(map[string]any)["metadata"].(map[string]any)["type"] != "movie" {
				t.Fatalf("%s: %v", ua, o)
			}
		}
	}
}
