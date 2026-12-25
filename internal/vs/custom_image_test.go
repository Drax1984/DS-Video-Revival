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
	"strings"
	"testing"
	"time"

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

// TestSenderlisteBild: Sender einer Senderliste zeigen ihr Logo, auch wenn die
// Serie ein eigenes Cover hat und die App „type=tvshow“ schickt. Ohne Logo
// kommt ein neutrales Bild (nicht das Cover der Serie) – mit poster_mtime: Die
// iOS-App hört beim ersten Sender ohne poster_mtime auf, Bilder zu laden.
func TestSenderlisteBild(t *testing.T) {
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	s.CacheDir = filepath.Join(dir, "cache")
	cfg := *s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	s.SetCfg(cfg)
	var es []library.MediathekEntry
	for i, n := range []string{"ProSieben HD", "Ohne Logo"} {
		es = append(es, library.MediathekEntry{Abo: "a1", Show: "Meine Senderliste", Key: "l" + strconv.Itoa(i), Title: n, Season: 1, Episode: i + 1,
			Time: int64(100 - i), URL: "http://box:8001/1:0:19:" + strconv.Itoa(i) + ":0:0:0:", Live: true, List: true})
	}
	s.Lib.SyncMediathek(config.MediathekLibraryID, es, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	img := func(name string, w, h int) (string, []byte) {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil)
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, b.Bytes(), 0o644)
		return p, b.Bytes()
	}
	shows, _ := s.Lib.Shows(nil, 0, 0)
	cover, _ := img("cover.jpg", 20, 30)
	if _, ok := s.Lib.SetCustomImage("tvshow", shows[0].ID, "poster", cover); !ok {
		t.Fatal("Cover")
	}
	p7, _ := s.Lib.Items(library.Query{Kind: "episode", Title: "ProSieben HD"})
	other, _ := s.Lib.Items(library.Query{Kind: "episode", Title: "Ohne Logo"})
	logo, logoBytes := img("logo.jpg", 96, 54)
	s.Lib.SetMediathekImages(map[int]string{p7[0].FileIDs[0]: logo})
	sid := login(t, ts.URL)
	get := func(id int, typ string) (int, []byte, string) {
		t.Helper()
		resp, err := http.Get(ts.URL + "/webapi/entry.cgi?" + url.Values{"api": {"SYNO.VideoStation.Poster"}, "version": {"1"}, "method": {"getimage"},
			"id": {strconv.Itoa(id)}, "type": {typ}, "_sid": {sid}}.Encode())
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp.StatusCode, b.Bytes(), resp.Header.Get("Cache-Control")
	}
	for _, typ := range []string{"tvshow_episode", "tvshow"} {
		if code, b, cc := get(p7[0].ID, typ); code != 200 || !bytes.Equal(b, logoBytes) || cc != "no-cache" {
			t.Fatalf("Logo (type %s): %d, %d Bytes, Cache-Control %q", typ, code, len(b), cc)
		}
	}
	coverBytes, _ := os.ReadFile(cover)
	if code, b, _ := get(other[0].ID, "tvshow_episode"); code != 200 || bytes.Equal(b, coverBytes) || bytes.Equal(b, logoBytes) {
		t.Fatalf("Sender ohne Logo: %d, %d Bytes (Cover der Serie?)", code, len(b))
	}
	if code, _, _ := get(shows[0].ID, "tvshow"); code != 200 {
		t.Fatalf("Cover der Serie: %d", code)
	}
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation.TVShowEpisode"}, "version": {"2"}, "method": {"list"}, "_sid": {sid},
		"tvshow_id": {strconv.Itoa(shows[0].ID)}, "additional": {`["poster_mtime"]`}})
	for _, e := range r["data"].(map[string]any)["episodes"].([]any) {
		m := e.(map[string]any)
		if _, has := m["additional"].(map[string]any)["poster_mtime"]; !has {
			t.Fatalf("poster_mtime fehlt: %v", m)
		}
	}
}

// TestEpisodePosterFallback: Folge ohne eigenes Bild meldet poster_mtime des
// Serienplakats und liefert es – sonst lädt die iOS-App die Bilder der
// folgenden Folgen nicht.
func TestEpisodePosterFallback(t *testing.T) {
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	cfg := *s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	s.SetCfg(cfg)
	s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a1", Show: "Tatort", Key: "t1", Title: "Herz aus Eis",
		Season: 2026, Episode: 1, Time: 100, URL: "https://example.org/a.mp4", Website: "https://example.org/p", Duration: 5400}},
		map[string]bool{"a1": true}, map[string]bool{"a1": true})
	shows, _ := s.Lib.Shows(nil, 0, 0)
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 30)), nil)
	cover := filepath.Join(dir, "cover.jpg")
	_ = os.WriteFile(cover, b.Bytes(), 0o644)
	s.Lib.SetCustomImage("tvshow", shows[0].ID, "poster", cover)
	sid := login(t, ts.URL)
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShowEpisode"}, "version": {"1"}, "method": {"list"}, "_sid": {sid},
		"tvshow_id": {strconv.Itoa(shows[0].ID)}, "additional": {`["poster_mtime"]`}})
	e := r["data"].(map[string]any)["episode"].([]any)[0].(map[string]any)
	if e["additional"].(map[string]any)["poster_mtime"] == nil {
		t.Fatalf("poster_mtime fehlt: %v", e)
	}
	resp, err := http.Get(ts.URL + "/webapi/entry.cgi?" + url.Values{"api": {"SYNO.VideoStation.Poster"}, "version": {"1"}, "method": {"getimage"},
		"id": {strconv.Itoa(int(e["id"].(float64)))}, "type": {"tvshow_episode"}, "_sid": {sid}}.Encode())
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("Bild: %v %v", resp, err)
	}
	resp.Body.Close()
}

// TestLiveProgramme: Livesender zeigen die laufende Sendung als Beschreibung;
// Livestreams der TV-Mediathek als Plakat und Banner ihr Senderlogo (nicht das
// Bild der Sendung).
func TestLiveProgramme(t *testing.T) {
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	cfg := *s.Cfg()
	cfg.Mediathek = config.Mediathek{Enabled: true}
	s.SetCfg(cfg)
	s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a2", Show: "Livestream", Key: "z1", Title: "ZDF Livestream",
		Channel: "ZDF", Time: 1, URL: "https://example.org/zdf/master.m3u8", Live: true}}, map[string]bool{"a2": true}, map[string]bool{"a2": true})
	eps, _ := s.Lib.Items(library.Query{Kind: "episode"})
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 36)), nil)
	logo := filepath.Join(dir, "a2-z1"+library.LiveLogoSuffix+".jpg")
	_ = os.WriteFile(logo, b.Bytes(), 0o644)
	var cb bytes.Buffer
	_ = jpeg.Encode(&cb, image.NewRGBA(image.Rect(0, 0, 40, 60)), nil)
	cover := filepath.Join(dir, "liste-plakat.jpg") // Plakat aus dem Logo (listPosters)
	_ = os.WriteFile(cover, cb.Bytes(), 0o644)
	// Serie mit falschen Metadaten aus früheren Versionen (Suche nach „Livestream“)
	s.Lib.SetShowMeta(eps[0].ShowID, &library.Meta{Source: "tmdb", Title: "Phoenix Runde", Summary: "falsch", Fetched: 1})
	s.Lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{{Abo: "a2", Show: "Livestream", Key: "z1", Title: "ZDF Livestream",
		Channel: "ZDF", Time: 1, URL: "https://example.org/zdf/master.m3u8", Live: true}}, map[string]bool{"a2": true}, map[string]bool{"a2": true})
	if sh, _ := s.Lib.Show(eps[0].ShowID); sh.Meta != nil {
		t.Fatalf("Metadaten der Live-Serie: %+v", sh.Meta)
	}
	now := time.Now().Unix()
	s.Lib.SetLiveNow(eps[0].ID, library.LiveNow{Title: "heute journal", Text: "Nachrichten", Start: now - 60, End: now + 1800, Show: eps[0].ShowID})
	s.Lib.SetMediathekImages(map[int]string{eps[0].FileIDs[0]: logo})
	s.Lib.SetShowChannelPoster(eps[0].ShowID, cover)
	s.Lib.SetShowChannelBackdrop(eps[0].ShowID, logo)
	sid := login(t, ts.URL)
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShowEpisode"}, "version": {"1"}, "method": {"getinfo"}, "_sid": {sid},
		"id": {strconv.Itoa(eps[0].ID)}, "additional": {`["summary","poster_mtime","backdrop_mtime"]`}})
	e := r["data"].(map[string]any)["episode"].([]any)[0].(map[string]any)
	add := e["additional"].(map[string]any)
	if sum, _ := add["summary"].(string); !strings.Contains(sum, "heute journal") || !strings.Contains(sum, "Nachrichten") || add["poster_mtime"] == nil || add["backdrop_mtime"] == nil {
		t.Fatalf("Folge: %v", add)
	}
	for _, api := range []url.Values{
		{"api": {"SYNO.VideoStation.Poster"}, "version": {"1"}, "method": {"getimage"}, "id": {strconv.Itoa(eps[0].ID)}, "type": {"tvshow_episode"}},
		{"api": {"SYNO.VideoStation.Backdrop"}, "version": {"1"}, "method": {"get"}, "mapper_id": {strconv.Itoa(eps[0].ID)}},
	} {
		api.Set("_sid", sid)
		resp, err := http.Get(ts.URL + "/webapi/entry.cgi?" + api.Encode())
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		_, _ = got.ReadFrom(resp.Body)
		resp.Body.Close()
		if !bytes.Equal(got.Bytes(), b.Bytes()) || resp.Header.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: %d Bytes, Cache-Control %q", api.Get("api"), got.Len(), resp.Header.Get("Cache-Control"))
		}
	}
	// Livestream ohne Analyse: genau eine Videospur (TV-App liest video[0])
	ti := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.File"}, "version": {"1"}, "method": {"get_track_info"}, "_sid": {sid},
		"id": {strconv.Itoa(eps[0].FileIDs[0])}})
	if v, _ := ti["data"].(map[string]any)["video"].([]any); len(v) != 1 {
		t.Fatalf("get_track_info: %v", ti)
	}
	// Serie nur aus dem Livestream: Beschreibung der Sendung, Plakat und Banner aus dem Logo
	shID := strconv.Itoa(eps[0].ShowID)
	m := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShow"}, "version": {"1"}, "method": {"getinfo"}, "id": {"[" + shID + "]"},
		"additional": {`["summary","backdrop_mtime","poster_mtime"]`}, "_sid": {sid}})
	sh := m["data"].(map[string]any)["tvshow"].([]any)[0].(map[string]any)
	if add := sh["additional"].(map[string]any); !strings.HasPrefix(add["summary"].(string), "Jetzt ") || add["poster_mtime"] == nil || add["backdrop_mtime"] == nil || sh["title"] != "Livestream" {
		t.Fatalf("Serie: %v", sh)
	}
	// Beschreibung von Hand hat Vorrang vor der laufenden Sendung
	s.Lib.SetEdit("tvshow", eps[0].ShowID, library.EditInput{Summary: "Eigener Text", Actors: []string{"Anna A"}})
	m = call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.TVShow"}, "version": {"1"}, "method": {"getinfo"}, "id": {"[" + shID + "]"},
		"additional": {`["summary","actor"]`}, "_sid": {sid}})
	if add := m["data"].(map[string]any)["tvshow"].([]any)[0].(map[string]any)["additional"].(map[string]any); add["summary"] != "Eigener Text" || len(add["actor"].([]any)) != 1 {
		t.Fatalf("Serie mit Angaben von Hand: %v", add)
	}
	for api, want := range map[string][]byte{
		"api=SYNO.VideoStation.Poster&version=1&method=getimage&type=tvshow&id=" + shID: cb.Bytes(),
		"api=SYNO.VideoStation2.Backdrop&version=1&method=get&mapper_id=" + shID:        b.Bytes(),
	} {
		resp, err := http.Get(ts.URL + "/webapi/entry.cgi?" + api + "&_sid=" + sid)
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		_, _ = got.ReadFrom(resp.Body)
		resp.Body.Close()
		if !bytes.Equal(got.Bytes(), want) {
			t.Fatalf("Serie %s: %d Bytes", api, got.Len())
		}
	}
}
