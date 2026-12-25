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
	var es []library.MediathekEntry
	for i := 1; i <= 3; i++ {
		es = append(es, library.MediathekEntry{Abo: "a1", Show: "tagesschau", Key: fmt.Sprintf("k%d", i), Channel: "ARD",
			Title: fmt.Sprintf("tagesschau %d", i), Time: time.Date(2026, 3, i, 20, 0, 0, 0, time.Local).Unix(), Duration: 900, URL: "https://cdn.example.org/" + strconv.Itoa(i) + ".mp4",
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
	for _, e := range r["data"].(map[string]any)["episodes"].([]any) {
		em := e.(map[string]any)
		got = append(got, fmt.Sprint(em["episode"], "=", em["tagline"]))
		if em["tagline"] == "tagesschau 3" {
			newest = em
		}
	}
	// Staffel = Jahr, Folgen ab 1 in Sendefolge (Feldtest 0.7.0-0016)
	if strings.Join(got, ",") != "1=tagesschau 1,2=tagesschau 2,3=tagesschau 3" {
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

// TestSenderliste: Sender einer hochgeladenen Senderliste – in den Apps mit
// Namen statt „S01E07“ (Staffel/Folge 0, Reihenfolge der Liste); MPEG-TS
// vom Receiver: „raw“ unverändert durchgereicht, HLS-Wunsch (iPhone) als
// Live-HLS (Bild in Vollbildern als H.264, ohne vorherige Analyse); keine
// Wiedergabeposition.
func TestSenderliste(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	dir0 := t.TempDir()
	src := filepath.Join(dir0, "sender.ts")
	if out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25",
		"-f", "lavfi", "-i", "sine=sample_rate=48000", "-t", "12", "-c:v", "libx264", "-preset", "ultrafast", "-g", "12", "-pix_fmt", "yuv420p",
		"-c:a", "mp2", "-f", "mpegts", src).CombinedOutput(); err != nil {
		t.Skipf("Testsender: %v %s", err, out)
	}
	tsData, _ := os.ReadFile(src)
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		chunk := len(tsData) / 120 / 188 * 188 // Echtzeit: 12 s in 120 Teilen
		for i := 0; i < len(tsData); i += chunk {
			if _, err := w.Write(tsData[i:min(i+chunk, len(tsData))]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	}))
	defer box.Close()
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	s.HLS = stream.NewHLSManager(ff, filepath.Join(dir, "hls"), 2)
	defer s.HLS.StopAll()
	if fp, err := exec.LookPath("ffprobe"); err == nil {
		s.FFprobe = fp
	}
	cfg := *s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	s.SetCfg(cfg)
	now := time.Now().Unix()
	var es []library.MediathekEntry
	for i, n := range []string{"Das Erste HD", "ZDF HD", "Pro 7 HD"} {
		es = append(es, library.MediathekEntry{Abo: "a1", Show: "Live-TV", Key: "l" + strconv.Itoa(i), Title: n, Season: 1, Episode: i + 1,
			Time: now - int64(i), URL: box.URL + "/1:0:19:" + strconv.Itoa(i) + ":0:0:0:", Live: true, List: true})
	}
	s.Lib.SyncMediathek(config.MediathekLibraryID, es, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	shows, _ := s.Lib.Shows(nil, 0, 0)
	sid := login(t, ts.URL)
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShowEpisode"}, "version": {"1"}, "method": {"list"}, "_sid": {sid},
		"tvshow_id": {strconv.Itoa(shows[0].ID)}, "additional": {`["file"]`}})
	eps := r["data"].(map[string]any)["episode"].([]any)
	var names []string
	for _, e := range eps {
		m := e.(map[string]any)
		if m["season"] != 0.0 || m["episode"] != 0.0 {
			t.Fatalf("Staffel/Folge: %v", m)
		}
		names = append(names, m["tagline"].(string))
		// Laufzeit ≠ 0: sonst gilt jedes Zurückgehen als „zu Ende gesehen“ (Nächstes Video?)
		if d := m["additional"].(map[string]any)["file"].([]any)[0].(map[string]any)["duration"]; d != "24:00:00" {
			t.Fatalf("Laufzeit: %v", d)
		}
	}
	if strings.Join(names, "|") != "Das Erste HD|ZDF HD|Pro 7 HD" {
		t.Fatalf("Sender: %v", names)
	}
	// DS video für iPhone/iPad: Platz in der Liste als Folge (findet so den
	// zuletzt gesehenen Sender)
	form := url.Values{"api": {"SYNO.VideoStation2.TVShowEpisode"}, "version": {"1"}, "method": {"list"}, "_sid": {sid},
		"tvshow_id": {strconv.Itoa(shows[0].ID)}, "additional": {`["file"]`}}
	req, _ := http.NewRequest("POST", ts.URL+"/webapi/entry.cgi", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Synology-DS_video_3.4.5_iPhone_iOS_27.2.1 (iPhone; iOS 27.2.1)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var ios map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&ios)
	resp.Body.Close()
	var nums []string
	for _, e := range ios["data"].(map[string]any)["episode"].([]any) {
		m := e.(map[string]any)
		nums = append(nums, fmt.Sprint(m["season"], "/", m["episode"]))
	}
	if strings.Join(nums, ",") != "0/1,0/2,0/3" {
		t.Fatalf("iOS: %v", nums)
	}
	items, _ := s.Lib.Items(library.Query{Kind: "episode", Title: "Pro 7 HD"})
	fid := items[0].FileIDs[0]
	open := func(format string) (string, *stream.Session) {
		t.Helper()
		r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "version": {"1"}, "method": {"open"}, "_sid": {sid},
			"file": {`{"id":` + strconv.Itoa(fid) + `}`}, format: {`{"device":"ios"}`}})
		if r["success"] != true {
			t.Fatalf("open %s: %v", format, r)
		}
		id := r["data"].(map[string]any)["stream_id"].(string)
		st, _ := s.Streams.Get(id, "anna")
		return id, st
	}
	get := func(id, format string) (*http.Response, []byte) {
		t.Helper()
		resp, err := http.Get(ts.URL + "/webapi/VideoStation/vtestreaming.cgi/DTV.mov?api=SYNO.VideoStation.Streaming&version=1&method=stream&format=" + format + "&id=%22" + id + "%22&_sid=" + sid)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return resp, b
	}
	// „raw“: Strom unverändert
	id, st := open("raw")
	// zuletzt gestarteter Sender: last_watched (Apps springen dorthin), auch
	// ohne gespeicherte Position
	lw := map[string]float64{}
	r = call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShowEpisode"}, "version": {"1"}, "method": {"list"}, "_sid": {sid},
		"tvshow_id": {strconv.Itoa(shows[0].ID)}, "additional": {`["file"]`}})
	for _, e := range r["data"].(map[string]any)["episode"].([]any) {
		m := e.(map[string]any)
		lw[m["tagline"].(string)] = m["last_watched"].(float64)
	}
	if lw["Pro 7 HD"] == 0 || lw["ZDF HD"] != 0 {
		t.Fatalf("last_watched: %v", lw)
	}
	if st.HLSJob != "" {
		t.Fatal("raw: FFmpeg gestartet")
	}
	if resp, b := get(id, "raw"); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp2t" || len(b) == 0 || b[0] != 0x47 {
		t.Fatalf("raw: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// DS video für Android TV fordert „raw“ an: Standard ist der Original-Strom
	// direkt an den Player (VLC …); mit „live_tv_hls“ bekommt sie „hls“ (eigener
	// Player statt des Players des Fernsehers, der am MPEG-TS scheiterte)
	tvOpen := func() map[string]any {
		form := url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "version": {"1"}, "method": {"open"}, "_sid": {sid},
			"file": {`{"id":` + strconv.Itoa(fid) + `}`}, "raw": {`{}`}}
		req, _ := http.NewRequest("POST", ts.URL+"/webapi/entry.cgi", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", "TV DS video 1.1.8 rv:10085 (Dalvik/2.1.0 (Linux; U; Android 10; BRAVIA 4K UR3 Build/QTG3.200305.006.S292))")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var tv map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&tv)
		resp.Body.Close()
		return tv
	}
	if d, _ := tvOpen()["data"].(map[string]any); d == nil || d["format"] != "raw" {
		t.Fatalf("Android TV, raw (Standard): %v", d)
	} else if st, _ := s.Streams.Get(d["stream_id"].(string), "anna"); st == nil || st.HLSJob != "" {
		t.Fatalf("Android TV: FFmpeg gestartet")
	}
	tc := *s.Cfg()
	tc.LiveTVHLS = true
	s.SetCfg(tc)
	if d, _ := tvOpen()["data"].(map[string]any); d == nil || d["format"] != "hls" {
		t.Fatalf("Android TV, raw mit HLS-Einstellung: %v", d)
	} else if st, _ := s.Streams.Get(d["stream_id"].(string), "anna"); st == nil || st.HLSJob == "" {
		t.Fatalf("Android TV: keine Live-HLS")
	} else if resp, b := get(d["stream_id"].(string), "hls"); resp.StatusCode != 200 || !strings.Contains(string(b), "#EXTM3U") {
		t.Fatalf("Android TV, Liste (%d):\n%s", resp.StatusCode, b)
	}
	// iPhone (HLS): Live-Liste
	t0 := time.Now()
	id, st = open("hls_remux")
	j, ok := s.HLS.Get(st.HLSJob)
	if !ok || !j.Decision.Live || j.Decision.CopyVideo {
		t.Fatalf("Live-HLS: %+v %v", j, ok)
	}
	if resp, b := get(id, "hls_remux"); resp.StatusCode != 200 || !strings.Contains(string(b), "seg00001.ts") || strings.Contains(string(b), "ENDLIST") {
		t.Fatalf("Liste (%d):\n%s", resp.StatusCode, b)
	}
	t.Logf("Liste nach %.1f s", time.Since(t0).Seconds())
	call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation.WatchStatus"}, "version": {"1"}, "method": {"setinfo"}, "_sid": {sid},
		"id": {strconv.Itoa(fid)}, "position": {"125"}})
	if w := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation.WatchStatus"}, "version": {"1"}, "method": {"getinfo"}, "_sid": {sid},
		"id": {strconv.Itoa(fid)}}); w["data"].(map[string]any)["watch_status"].(map[string]any)["position"] != 0.0 {
		t.Fatalf("Position gespeichert: %v", w)
	}
}
