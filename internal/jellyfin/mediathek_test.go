package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/mediathek"
	"dsvideorevival/internal/stream"
)

// TestMediathek: abonnierte Sendung in den Jellyfin-Apps – eigene Ansicht
// (Serien), Folge mit Laufzeit, Direktwiedergabe durchgereicht (mit
// Bereichsanfrage) und HLS aus der Mediathek.
func TestMediathek(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	cdnDir := t.TempDir()
	mp4 := filepath.Join(cdnDir, "anstalt.mp4")
	if b, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "10", "-c:v", "libx264", "-preset", "ultrafast", "-g", "50", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", mp4).CombinedOutput(); err != nil {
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
			"results": []any{map[string]any{"id": "z1", "channel": "ZDF", "topic": "Die Anstalt", "title": "Die Anstalt vom 25. November (S12/E08)",
				"description": "Kabarett.", "timestamp": now - 3600, "duration": 10, "size": st.Size(), "url_video": cdn.URL + "/anstalt.mp4",
				"url_video_hd": "", "url_video_low": "", "url_website": cdn.URL + "/seite.html", "url_subtitle": ""}}}})
	}))
	defer mvw.Close()

	e := newEnv(t)
	e.s.HLS = stream.NewHLSManager(ff, filepath.Join(e.dir, "hls"), 2)
	e.s.HLS.HWAccel = "off"
	defer e.s.HLS.StopAll()
	if fp, err := exec.LookPath("ffprobe"); err == nil {
		e.s.FFprobe = fp
	}
	cfg := *e.s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{{ID: "a1", Topic: "Die Anstalt", Channel: "ZDF"}}}
	e.s.SetCfg(cfg)
	e.s.Mediathek = mediathek.New(func() config.Config { return *e.s.Cfg() }, e.s.Lib, "test")
	e.s.Mediathek.Client.API = mvw.URL + "/api/query"
	e.s.Mediathek.ImageDir, e.s.Mediathek.AllowPrivate = filepath.Join(e.dir, "bilder"), true
	e.s.Mediathek.Sync(context.Background())
	e.s.Mediathek.Images(context.Background())

	tok := e.login("anna")
	var view string
	for _, v := range items(e.json("GET", "/UserViews", tok, nil)) {
		if v["Name"] == "TV-Mediathek" && v["CollectionType"] == "tvshows" {
			view = v["Id"].(string)
		}
	}
	if view == "" {
		t.Fatal("Ansicht TV-Mediathek fehlt")
	}
	shows := items(e.json("GET", "/Items?ParentId="+view+"&IncludeItemTypes=Series&Recursive=true", tok, nil))
	if len(shows) != 1 || shows[0]["Name"] != "Die Anstalt" {
		t.Fatalf("Serien: %v", names(shows))
	}
	eps := items(e.json("GET", "/Shows/"+shows[0]["Id"].(string)+"/Episodes?Fields=Path,MediaSources", tok, nil))
	if len(eps) != 1 || eps[0]["Name"] != "Die Anstalt vom 25. November" || eps[0]["ParentIndexNumber"] != float64(12) || eps[0]["IndexNumber"] != float64(8) {
		t.Fatalf("Folgen: %v", eps)
	}
	if eps[0]["Path"] != "Die Anstalt - Die Anstalt vom 25. November.mp4" && eps[0]["Path"] != "Die Anstalt vom 25. November.mp4" {
		t.Fatalf("Path: %v", eps[0]["Path"])
	}
	epID := eps[0]["Id"].(string)
	tags, _ := eps[0]["ImageTags"].(map[string]any)
	if tags["Primary"] == nil {
		t.Fatalf("Folgenbild fehlt: %v", eps[0]["ImageTags"])
	}
	if resp, err := http.Get(e.ts.URL + "/Items/" + epID + "/Images/Primary?tag=" + tags["Primary"].(string)); err != nil || resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		t.Fatalf("Folgenbild: %v %v", err, resp)
	}
	prof := map[string]any{"DeviceProfile": map[string]any{
		"DirectPlayProfiles":  []any{map[string]any{"Container": "mp4", "Type": "Video", "VideoCodec": "h264", "AudioCodec": "aac"}},
		"TranscodingProfiles": []any{map[string]any{"Container": "ts", "Type": "Video", "VideoCodec": "h264", "AudioCodec": "aac", "Protocol": "hls"}}}}
	pi := e.json("POST", "/Items/"+epID+"/PlaybackInfo", tok, prof)
	src := pi["MediaSources"].([]any)[0].(map[string]any)
	if src["SupportsDirectPlay"] != true || src["Container"] != "mp4" || src["Name"] != "ZDF Mediathek" {
		t.Fatalf("Quelle: %v", src)
	}
	get := func(u string, hdr map[string]string) (*http.Response, []byte) {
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
		return resp, b
	}
	resp, b := get(e.ts.URL+"/Videos/"+epID+"/stream?static=true&api_key="+tok, map[string]string{"Range": "bytes=100-299"})
	if resp.StatusCode != http.StatusPartialContent || len(b) != 200 {
		t.Fatalf("Direktwiedergabe: %d %d", resp.StatusCode, len(b))
	}
	// HLS (Umwandlung erzwungen: kein Direct Play)
	prof["DeviceProfile"].(map[string]any)["DirectPlayProfiles"] = []any{}
	pi = e.json("POST", "/Items/"+epID+"/PlaybackInfo", tok, prof)
	tu, _ := pi["MediaSources"].([]any)[0].(map[string]any)["TranscodingUrl"].(string)
	if !strings.Contains(tu, "master.m3u8") {
		t.Fatalf("TranscodingUrl: %q", tu)
	}
	resp, master := get(e.ts.URL+tu, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(master), "#EXT-X-STREAM-INF") {
		t.Fatalf("master (%d): %s", resp.StatusCode, master)
	}
}

// TestMediathekOrder: Staffeln und Folgen einer Mediathek-Serie neueste
// zuerst; die Wiedergabeliste ab einer Folge (StartItemId) bleibt aufsteigend.
func TestMediathekOrder(t *testing.T) {
	e := newEnv(t)
	cfg := *e.s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	e.s.SetCfg(cfg)
	localShows := e.s.Lib.Stats()["shows"].(int)
	if localShows == 0 {
		t.Fatal("Testbibliothek ohne Serien")
	}
	last := time.Date(time.Now().Year()-1, 12, 30, 20, 0, 0, 0, time.Local).Unix()
	var es []library.MediathekEntry
	for i, ts := range []int64{last - 86400, last, time.Now().Unix() - 3600} {
		es = append(es, library.MediathekEntry{Abo: "a1", Show: "tagesschau", Key: fmt.Sprintf("k%d", i), Channel: "ARD",
			Title: fmt.Sprintf("Folge %d", i+1), Time: ts, Duration: 900, URL: "https://cdn.example.org/x.mp4"})
	}
	e.s.Lib.SyncMediathek(config.MediathekLibraryID, es, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	if n := e.s.Lib.Stats()["shows"].(int); n != localShows { // Status: Mediathek-Serie zählt nicht bei „Serien“
		t.Fatalf("Serien im Status: %d statt %d", n, localShows)
	}
	tok := e.login("anna")
	var show string
	for _, v := range items(e.json("GET", "/UserViews", tok, nil)) {
		if v["Name"] == "TV-Mediathek" {
			show = items(e.json("GET", "/Items?ParentId="+v["Id"].(string)+"&IncludeItemTypes=Series&Recursive=true", tok, nil))[0]["Id"].(string)
		}
	}
	seasons := items(e.json("GET", "/Shows/"+show+"/Seasons", tok, nil))
	if len(seasons) != 2 || seasons[0]["IndexNumber"] != float64(time.Now().Year()) {
		t.Fatalf("Staffeln: %v", names(seasons))
	}
	eps := items(e.json("GET", "/Shows/"+show+"/Episodes", tok, nil))
	// neueste Staffel oben, darin Folge 1, 2, … (Sendefolge)
	if len(eps) != 3 || eps[0]["Name"] != "Folge 3" || eps[1]["Name"] != "Folge 1" || eps[2]["Name"] != "Folge 2" {
		t.Fatalf("Folgen: %v", names(eps))
	}
	queue := items(e.json("GET", "/Shows/"+show+"/Episodes?StartItemId="+eps[1]["Id"].(string), tok, nil))
	if len(queue) != 3 || queue[0]["Name"] != "Folge 1" || queue[1]["Name"] != "Folge 2" || queue[2]["Name"] != "Folge 3" {
		t.Fatalf("Wiedergabeliste: %v", names(queue))
	}
}

// TestMediathekLivestream: Jellyfin-Apps bekommen für einen Livestream eine
// endlose Quelle, deren master.m3u8 die Liste des Senders ist.
func TestMediathekLivestream(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2147200,RESOLUTION=640x360\nmaster-360p.m3u8\n")
	}))
	defer cdn.Close()
	e := newEnv(t)
	cfg := *e.s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	e.s.SetCfg(cfg)
	e.s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Livestream", Key: "arte", Channel: "ARTE.FR",
		Title: "ARTE.FR Livestream", Time: time.Now().Unix() - 60, URL: cdn.URL + "/live/index.m3u8"}}, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	items, _ := e.s.Lib.Items(library.Query{Kind: "episode", Title: "ARTE.FR Livestream"})
	tok := e.login("anna")
	pi := e.json("POST", "/Items/"+makeID(kItem, uint64(items[0].ID))+"/PlaybackInfo", tok, map[string]any{"DeviceProfile": map[string]any{
		"DirectPlayProfiles": []any{map[string]any{"Container": "mp4", "Type": "Video"}}}})
	src := pi["MediaSources"].([]any)[0].(map[string]any)
	tu, _ := src["TranscodingUrl"].(string)
	if src["SupportsDirectPlay"] != false || src["IsInfiniteStream"] != true || !strings.Contains(tu, "master.m3u8") {
		t.Fatalf("Quelle: %v", src)
	}
	resp, err := http.Get(e.ts.URL + tu)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), cdn.URL+"/live/master-360p.m3u8") {
		t.Fatalf("master (%d): %s", resp.StatusCode, b)
	}
}

// TestLivestreamCSP: Die Mediathek-Seite der App erlaubt dem Player, Listen
// und Segmente der Sender zu laden (sonst blockiert WebKit den Livestream:
// „Media failed to decode“, „Load failed“).
func TestLivestreamCSP(t *testing.T) {
	e := newEnv(t)
	e.s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Livestream", Key: "dw", Channel: "DW",
		Title: "DW Livestream", Time: time.Now().Unix(), URL: "https://live.example-cdn.net/dw/master.m3u8"}}, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	resp, err := http.Get(e.ts.URL + "/web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	for _, want := range []string{"media-src 'self' blob: *.akamaized.net", "*.ard-mcdn.de", "live.example-cdn.net", "connect-src 'self' *.akamaized.net"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP ohne %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "script-src") || strings.Contains(csp, "img-src 'self' data: blob: *") {
		t.Fatalf("CSP zu weit: %s", csp)
	}
}

// TestSenderlisteLive: Sender einer Senderliste als MPEG-TS (Sat-Receiver):
// endlose Quelle ohne Direktwiedergabe, master.m3u8 startet Live-HLS (sofort,
// ohne CODECS); die Folge hat keine Nummer.
func TestSenderlisteLive(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	src := filepath.Join(t.TempDir(), "sender.ts")
	if b, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25", "-f", "lavfi", "-i", "sine=sample_rate=48000",
		"-t", "12", "-c:v", "libx264", "-preset", "ultrafast", "-g", "12", "-pix_fmt", "yuv420p", "-c:a", "ac3", "-f", "mpegts", src).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, b)
	}
	data, _ := os.ReadFile(src)
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := len(data) / 120 / 188 * 188
		for i := 0; i < len(data); i += chunk {
			if _, err := w.Write(data[i:min(i+chunk, len(data))]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	}))
	defer box.Close()
	e := newEnv(t)
	e.s.HLS = stream.NewHLSManager(ff, filepath.Join(e.dir, "hls"), 2)
	defer e.s.HLS.StopAll()
	if fp, err := exec.LookPath("ffprobe"); err == nil {
		e.s.FFprobe = fp
	}
	cfg := *e.s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	e.s.SetCfg(cfg)
	e.s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Live-TV", Key: "l1", Title: "Pro 7 HD",
		Season: 1, Episode: 1, Time: time.Now().Unix(), URL: box.URL + "/1:0:19:EF10:421:1:C00000:0:0:0:", Live: true, List: true}},
		map[string]bool{"a1": true}, map[string]bool{"a1": true})
	items, _ := e.s.Lib.Items(library.Query{Kind: "episode", Title: "Pro 7 HD"})
	tok := e.login("anna")
	id := makeID(kItem, uint64(items[0].ID))
	now := time.Now().Unix()
	e.s.Lib.SetLiveNow(items[0].ID, library.LiveNow{Title: "Wer wird Millionär?", Text: "Quiz", Start: now - 60, End: now + 3600})
	if it := e.json("GET", "/Users/"+userID("anna")+"/Items/"+id, tok, nil); it["IndexNumber"] != nil || it["CanDownload"] != false ||
		!strings.Contains(fmt.Sprint(it["Overview"]), "Wer wird Millionär?") {
		t.Fatalf("Folge: IndexNumber %v, CanDownload %v, Overview %v", it["IndexNumber"], it["CanDownload"], it["Overview"])
	}
	pi := e.json("POST", "/Items/"+id+"/PlaybackInfo", tok, map[string]any{"DeviceProfile": map[string]any{
		"DirectPlayProfiles": []any{map[string]any{"Container": "ts", "Type": "Video"}}}})
	s := pi["MediaSources"].([]any)[0].(map[string]any)
	tu, _ := s["TranscodingUrl"].(string)
	if s["SupportsDirectPlay"] != false || s["IsInfiniteStream"] != true || !strings.Contains(tu, "master.m3u8") {
		t.Fatalf("Quelle: %v", s)
	}
	resp, err := http.Get(e.ts.URL + tu)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), "/index.m3u8") {
		t.Fatalf("master (%d): %s", resp.StatusCode, b)
	}
	job := strings.Split(strings.Split(string(b), "hls/")[1], "/")[0]
	if j, ok := e.s.HLS.Get(job); !ok || !j.Decision.Live || j.Decision.Mode != stream.ModeTranscode {
		t.Fatalf("Job %q: %+v", job, j)
	}
}

// TestLivestreamSerie: Serie nur aus einem Livestream der TV-Mediathek –
// Beschreibung der laufenden Sendung (nicht die einer gleichnamigen Serie aus
// TMDb); als Bild das Senderlogo bzw. das Plakat daraus, nicht das Bild der
// Sendung.
func TestLivestreamSerie(t *testing.T) {
	e := newEnv(t)
	cfg := *e.s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	e.s.SetCfg(cfg)
	e.s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Phoenix", Key: "p1", Title: "phoenix Livestream",
		Channel: "PHOENIX", Time: 1, URL: "https://example.org/phoenix/master.m3u8", Live: true}}, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	eps, _ := e.s.Lib.Items(library.Query{Kind: "episode"})
	write := func(name string, w, h int) string {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil)
		p := filepath.Join(e.dir, name)
		_ = os.WriteFile(p, b.Bytes(), 0o644)
		return p
	}
	logo, cover := write("a1-p1"+library.LiveLogoSuffix+".jpg", 64, 36), write("liste-plakat.jpg", 40, 60)
	now := time.Now().Unix()
	e.s.Lib.SetLiveNow(eps[0].ID, library.LiveNow{Title: "phoenix runde", Text: "Diskussion", Start: now - 60, End: now + 1800, Show: eps[0].ShowID})
	e.s.Lib.SetMediathekImages(map[int]string{eps[0].FileIDs[0]: logo})
	e.s.Lib.SetShowChannelPoster(eps[0].ShowID, cover)
	tok := e.login("anna")
	sh := e.json("GET", "/Users/"+userID("anna")+"/Items/"+makeID(kShow, uint64(eps[0].ShowID)), tok, nil)
	if ov := fmt.Sprint(sh["Overview"]); !strings.HasPrefix(ov, "Jetzt ") || !strings.Contains(ov, "Diskussion") {
		t.Fatalf("Overview: %v", sh["Overview"])
	}
	if p := e.h.imagePath(entry{kind: kShow, sh: mustShow(t, e, eps[0].ShowID)}, "Primary"); p != cover {
		t.Fatalf("Cover: %q", p)
	}
	it, _ := e.s.Lib.Item(eps[0].ID)
	if p := e.h.imagePath(entry{kind: kItem, it: it}, "Primary"); p != logo {
		t.Fatalf("Bild der Folge: %q", p)
	}
}

func mustShow(t *testing.T, e *env, id int) library.Show {
	t.Helper()
	sh, ok := e.s.Lib.Show(id)
	if !ok {
		t.Fatalf("Serie %d fehlt", id)
	}
	return sh
}
