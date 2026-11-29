package vs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/mediathek"
	"dsvideorevival/internal/stream"
)

// TestMediathek: abonnierte Sendung als Serie in DS video – Bibliothek
// „TV-Mediathek“, Serie und Folge, Wiedergabe als HLS direkt aus der
// Mediathek (hier ein Testserver), Download mit Bereichsanfrage und
// sinnvollem Dateinamen, Freigabe über Benutzerrechte.
func TestMediathek(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	cdnDir := t.TempDir()
	mp4 := filepath.Join(cdnDir, "tatort_hd.mp4")
	if b, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "12", "-c:v", "libx264", "-preset", "ultrafast", "-g", "50", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", mp4).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}
	st, _ := os.Stat(mp4)
	if b, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720", "-frames:v", "1", filepath.Join(cdnDir, "bild.jpg")).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}
	cdn := httptest.NewServer(http.FileServer(http.Dir(cdnDir)))
	defer cdn.Close()
	_ = os.WriteFile(filepath.Join(cdnDir, "seite.html"), []byte(`<head><meta property="og:image" content="`+cdn.URL+`/bild.jpg"></head>`), 0o644)
	now := time.Now().Unix()
	mvw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"err": nil, "result": map[string]any{"queryInfo": map[string]any{"totalResults": 1},
			"results": []any{map[string]any{"id": "x1", "channel": "ARD", "topic": "Tatort", "title": "Tatort: Der Fall A", "description": "Ein Fall.",
				"timestamp": now - 86400, "duration": 12, "size": st.Size(), "url_video": cdn.URL + "/tatort.mp4", "url_video_hd": cdn.URL + "/tatort_hd.mp4",
				"url_video_low": "", "url_website": cdn.URL + "/seite.html", "url_subtitle": ""}}}})
	}))
	defer mvw.Close()

	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	s.HLS = stream.NewHLSManager(ff, filepath.Join(dir, "hls"), 2)
	s.HLS.HWAccel = "off"
	defer s.HLS.StopAll()
	if fp, err := exec.LookPath("ffprobe"); err == nil {
		s.FFprobe = fp
	}
	cfg := *s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{{ID: "a1", Topic: "Tatort", Channel: "ARD"}}}
	s.SetCfg(cfg)
	s.Mediathek = mediathek.New(func() config.Config { return *s.Cfg() }, s.Lib, "test")
	s.Mediathek.Client.API = mvw.URL + "/api/query"
	s.Mediathek.ImageDir, s.Mediathek.AllowPrivate = filepath.Join(dir, "bilder"), true
	s.Mediathek.Sync(context.Background())
	s.Mediathek.Images(context.Background())

	sid := login(t, ts.URL)
	libs := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Library"}, "version": {"1"}, "method": {"list"}, "_sid": {sid}})
	found := false
	for _, l := range libs["data"].(map[string]any)["library"].([]any) {
		if lm := l.(map[string]any); lm["title"] == "TV-Mediathek" && lm["type"] == "tvshow" && lm["id"] == float64(config.MediathekLibraryID) {
			found = true
		}
	}
	if !found {
		t.Fatalf("Bibliothek fehlt: %v", libs)
	}
	shows := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShow"}, "version": {"1"}, "method": {"list"}, "_sid": {sid},
		"library_id": {strconv.Itoa(config.MediathekLibraryID)}})
	sl := shows["data"].(map[string]any)["tvshow"].([]any)
	if len(sl) != 1 || sl[0].(map[string]any)["title"] != "Tatort" {
		t.Fatalf("Serien: %v", shows)
	}
	showID := strconv.Itoa(int(sl[0].(map[string]any)["id"].(float64)))
	eps := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShowEpisode"}, "version": {"1"}, "method": {"list"}, "_sid": {sid},
		"library_id": {strconv.Itoa(config.MediathekLibraryID)}, "tvshow_id": {showID}, "additional": {`["file","summary"]`}})
	el := eps["data"].(map[string]any)["episode"].([]any)
	if len(el) != 1 {
		t.Fatalf("Folgen: %v", eps)
	}
	ep := el[0].(map[string]any)
	add := ep["additional"].(map[string]any)
	if ep["tagline"] != "Tatort: Der Fall A" && ep["title"] != "Tatort" {
		t.Logf("Folge: %v", ep)
	}
	if add["summary"] != "Ein Fall." {
		t.Fatalf("Inhalt: %v", add["summary"])
	}
	fileID := add["file"].([]any)[0].(map[string]any)["id"].(string)

	// Wiedergabe: HLS direkt aus der Mediathek
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "version": {"1"}, "method": {"open"}, "_sid": {sid},
		"file": {`{"id":` + fileID + `}`}, "hls_remux": {`{"device":"ios"}`}})
	if r["success"] != true {
		t.Fatalf("open: %v", r)
	}
	id := r["data"].(map[string]any)["stream_id"].(string)
	get := func(u string, hdr map[string]string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", u, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, string(b)
	}
	resp, pl := get(ts.URL+"/webapi/VideoStation/vtestreaming.cgi/DTV.mov?api=SYNO.VideoStation.Streaming&version=1&method=stream&format=hls_remux&id=%22"+id+"%22&_sid="+sid, nil)
	if resp.StatusCode != 200 || !strings.Contains(pl, "#EXTINF") {
		t.Fatalf("Liste (%d): %s", resp.StatusCode, pl)
	}
	var seg string
	for _, l := range strings.Split(pl, "\n") {
		if strings.HasPrefix(l, "/hls/") && seg == "" {
			seg = l
		}
	}
	if resp, body := get(ts.URL+seg, nil); resp.StatusCode != 200 || len(body) < 1000 {
		t.Fatalf("Segment %s: %d (%d Bytes)", seg, resp.StatusCode, len(body))
	}
	stOpen, _ := s.Streams.Get(id, "anna")
	if j, ok := s.HLS.Get(stOpen.HLSJob); !ok || !j.Decision.CopyVideo {
		t.Fatalf("H.264 aus der Mediathek: unverändert erwartet: %+v", j)
	}
	fid, _ := strconv.Atoi(fileID)
	if f, _ := s.Lib.File(fid); f.Probe == nil || !f.Probe.OK || f.Probe.VideoCodec != "h264" {
		t.Fatalf("Analyse der Sendung: %+v", f.Probe)
	}

	// Vorschaubild der Sendungsseite als Bild der Folge
	epID := strconv.Itoa(int(ep["id"].(float64)))
	if resp, body := get(ts.URL+"/webapi/entry.cgi?api=SYNO.VideoStation.Poster&version=2&method=getimage&_sid="+sid+"&id="+epID+"&type=tvshow_episode", nil); resp.StatusCode != 200 || !library.IsImage([]byte(body)) {
		t.Fatalf("Folgenbild: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// Download: durchgereicht, mit Bereichsanfrage, Name aus Serie und Titel
	dl := ts.URL + "/webapi/entry.cgi?api=SYNO.VideoStation2.File&version=1&method=download&id=" + fileID + "&_sid=" + sid
	resp, body := get(dl, map[string]string{"Range": "bytes=0-99"})
	if resp.StatusCode != http.StatusPartialContent || len(body) != 100 || !strings.Contains(resp.Header.Get("Content-Disposition"), "Tatort - Der Fall A.mp4") &&
		!strings.Contains(resp.Header.Get("Content-Disposition"), "Tatort%3A%20Der%20Fall%20A.mp4") {
		t.Fatalf("Download: %d %d %q", resp.StatusCode, len(body), resp.Header.Get("Content-Disposition"))
	}
	if resp, body := get(dl, nil); resp.StatusCode != 200 || int64(len(body)) != st.Size() {
		t.Fatalf("Download ganz: %d %d/%d", resp.StatusCode, len(body), st.Size())
	}

	// Benutzerrechte: nur „max“ – Administratorin anna sieht weiter alles, tom nicht
	cfg = *s.Cfg()
	cfg.Mediathek.Allow = []string{"user:max"}
	s.SetCfg(cfg)
	yes := true
	if !s.MediathekAllowed(auth.Session{Account: "anna", IsManager: &yes}) {
		t.Fatal("Administratorin ausgesperrt")
	}
	tom := auth.Session{Account: "tom"}
	if s.MediathekAllowed(tom) {
		t.Fatal("tom darf")
	}
	if items, _ := s.Lib.For(s.AccessFor(tom)).Items(library.Query{Kind: "episode"}); len(items) != 0 {
		t.Fatalf("tom sieht Folgen: %d", len(items))
	}
	if !s.MediathekAllowed(auth.Session{Account: "max"}) {
		t.Fatal("max darf nicht")
	}
	if items, _ := s.Lib.For(s.AccessFor(auth.Session{Account: "max"})).Items(library.Query{Kind: "episode"}); len(items) != 1 {
		t.Fatalf("max sieht %d Folgen", len(items))
	}
}

// TestMediathekOrder: Folgen einer Mediathek-Serie neueste zuerst (auch wenn
// die App sort_by=title asc schickt), Folgenbild mit poster_mtime (ohne lädt
// die iOS-App kein Bild).
func TestMediathekOrder(t *testing.T) {
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	cfg := *s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	s.SetCfg(cfg)
	now := time.Now().Unix()
	var es []library.MediathekEntry
	for i := 1; i <= 3; i++ {
		es = append(es, library.MediathekEntry{Abo: "a1", Show: "tagesschau", Key: fmt.Sprintf("k%d", i), Channel: "ARD",
			Title: fmt.Sprintf("tagesschau %d", i), Time: now - int64(4-i)*86400, Duration: 900, URL: "https://cdn.example.org/" + strconv.Itoa(i) + ".mp4",
			Website: "https://example.org/" + strconv.Itoa(i)})
	}
	s.Lib.SyncMediathek(config.MediathekLibraryID, es, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	img := filepath.Join(dir, "bild.jpg")
	_ = os.WriteFile(img, []byte("\xff\xd8\xff\xe0 JFIF Testbild"), 0o644)
	items, _ := s.Lib.Items(library.Query{Kind: "episode", Title: "tagesschau 3"})
	s.Lib.SetMediathekImages(map[int]string{items[0].FileIDs[0]: img})

	sid := login(t, ts.URL)
	shows, _ := s.Lib.Shows(nil, 0, 0)
	var showID int
	for _, sh := range shows {
		if sh.Title == "tagesschau" {
			showID = sh.ID
		}
	}
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation.TVShowEpisode"}, "version": {"2"}, "method": {"list"}, "_sid": {sid},
		"tvshow_id": {strconv.Itoa(showID)}, "library_id": {strconv.Itoa(config.MediathekLibraryID)}, "sort_by": {"title"}, "sort_direction": {"asc"},
		"limit": {"1000"}, "additional": {`["watched_ratio","file","backdrop_mtime","poster_mtime"]`}})
	var got []string
	var newest map[string]any
	for i, e := range r["data"].(map[string]any)["episodes"].([]any) {
		em := e.(map[string]any)
		got = append(got, fmt.Sprint(em["episode"], "=", em["tagline"]))
		if i == 0 {
			newest = em
		}
	}
	// die neueste Sendung ist Folge 1: Apps, die selbst nach Folgennummer
	// sortieren (DS video), zeigen sie oben
	if strings.Join(got, ",") != "1=tagesschau 3,2=tagesschau 2,3=tagesschau 1" {
		t.Fatalf("Reihenfolge: %v", got)
	}
	if add := newest["additional"].(map[string]any); add["poster_mtime"] == nil {
		t.Fatalf("poster_mtime fehlt: %v", add)
	}
}

// TestMediathekLivestream: Livestream (HLS-Liste des Senders mit eigenen
// Tonspuren) – DS video bekommt die Liste des Senders mit absoluten Adressen,
// FFmpeg wird nicht gestartet (dort scheiterte es an „sample rate not set“).
func TestMediathekLivestream(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,URI=\"audio1.m3u8\",GROUP-ID=\"a\",NAME=\"Deutsch\",DEFAULT=YES\n"+
			"#EXT-X-STREAM-INF:BANDWIDTH=2147200,CODECS=\"avc1.4d401f,mp4a.40.2\",RESOLUTION=640x360,AUDIO=\"a\"\nmaster-360p.m3u8\n")
	}))
	defer cdn.Close()
	ts, _, _ := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	cfg := *s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	s.SetCfg(cfg)
	s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Livestream", Key: "hr", Channel: "HR",
		Title: "HR Livestream", Time: time.Now().Unix() - 60, URL: cdn.URL + "/hls/live/hr/master.m3u8"}}, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	items, _ := s.Lib.Items(library.Query{Kind: "episode", Title: "HR Livestream"})
	fid := items[0].FileIDs[0]
	sid := login(t, ts.URL)
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "version": {"1"}, "method": {"open"}, "_sid": {sid},
		"file": {`{"id":` + strconv.Itoa(fid) + `}`}, "hls_remux": {`{"device":"ios"}`}})
	if r["success"] != true {
		t.Fatalf("open: %v", r)
	}
	id := r["data"].(map[string]any)["stream_id"].(string)
	resp, err := http.Get(ts.URL + "/webapi/VideoStation/vtestreaming.cgi/DTV.mov?api=SYNO.VideoStation.Streaming&version=1&method=stream&format=hls_remux&id=%22" + id + "%22&_sid=" + sid)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), cdn.URL+"/hls/live/hr/master-360p.m3u8") || !strings.Contains(string(b), `URI="`+cdn.URL+`/hls/live/hr/audio1.m3u8"`) {
		t.Fatalf("Liste (%d):\n%s", resp.StatusCode, b)
	}
	if st, _ := s.Streams.Get(id, "anna"); st.HLSJob != "" {
		t.Fatal("FFmpeg gestartet")
	}
}
