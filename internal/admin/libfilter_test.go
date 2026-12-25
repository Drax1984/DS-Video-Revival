package admin

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/vs"
)

// TestLibraryFilterInfo: Merkmale für die Filter der Mediathek – Sprache
// (Tonspur, „OmU“ im Namen), Untertitel (eingebettet, daneben, Mediathek),
// Bildhöhe und Art (Film, Serie, Einzelsendung, Live-TV).
func TestLibraryFilterInfo(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"Film A (2020).mkv", "Film A (2020).de.srt", "Film B (2001) OmU.mkv", "Film C (1999).mkv", "Film D (2010).mkv"} {
		_ = os.WriteFile(filepath.Join(root, p), []byte("x"), 0o644)
	}
	cfg := config.Defaults()
	cfg.Folders = []config.Folder{{Path: root, Type: "movie"}}
	cfg.Mediathek = config.Mediathek{Enabled: true}
	lib, _ := library.Open(filepath.Join(t.TempDir(), "lib.json"))
	if _, err := lib.Scan(cfg.Folders); err != nil {
		t.Fatal(err)
	}
	items, _ := lib.Items(library.Query{Kind: "movie"})
	for _, it := range items {
		p := &library.Probe{OK: true, Height: 1080, AudioTracks: []library.StreamTrack{{Language: "ger"}}}
		switch it.Title {
		case "Film C": // englischer Originalton mit eingebetteten Untertiteln
			p = &library.Probe{OK: true, Height: 2160, AudioTracks: []library.StreamTrack{{Language: "eng"}}, Subtitles: []library.StreamTrack{{Codec: "subrip", Language: "ger"}}}
		case "Film D": // deutsch und englisch
			p = &library.Probe{OK: true, Height: 720, AudioTracks: []library.StreamTrack{{Language: "eng"}, {Language: "deu"}}}
		case "Film B (2001) OmU", "Film B":
			p = &library.Probe{OK: true, Height: 576, AudioTracks: []library.StreamTrack{{Language: "und"}}}
		}
		lib.SetProbe(it.FileIDs[0], p)
	}
	abos := map[string]bool{"a": true, "b": true, "c": true}
	lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{
		{Abo: "a", Show: "HR Live", Key: "l1", Title: "HR Livestream", Channel: "HR", Time: 1, URL: "https://x.example/hr/master.m3u8"},
		{Abo: "b", Show: "Kampf um Rohstoffe", Key: "k1", Title: "Kampf um Rohstoffe", Time: 1767000000, Duration: 2700, URL: "https://x.example/k.mp4",
			Subtitle: "https://x.example/k.xml"},
		{Abo: "c", Show: "Alpenwacht", Key: "1", Title: "Eins", Time: 1767000000, Duration: 2700, URL: "https://x.example/1.mp4"},
		{Abo: "c", Show: "Alpenwacht", Key: "2", Title: "Zwei (OmU)", Time: 1767600000, Duration: 2700, URL: "https://x.example/2.mp4"},
	}, abos, abos)
	s := &vs.Server{Lib: lib, Auth: &auth.Adapter{}}
	s.SetCfg(cfg)
	h := &Handler{S: s}
	yes := true
	admin := auth.Session{Account: "admin", IsManager: &yes}
	get := func(q string) map[string]libEntry {
		rec := httptest.NewRecorder()
		h.library(rec, httptest.NewRequest("GET", "/dsvr/api/library?"+q, nil), admin)
		var l []libEntry
		_ = json.Unmarshal(rec.Body.Bytes(), &l)
		out := map[string]libEntry{}
		for _, e := range l {
			out[e.Title] = e
		}
		return out
	}
	m := get("kind=movie")
	for title, want := range map[string]libEntry{
		"Film A": {Type: "movie", Subs: true, Height: 1080},
		"Film B": {Type: "movie", Orig: true, Subs: true, Height: 576},
		"Film C": {Type: "movie", Orig: true, Subs: true, Height: 2160},
		"Film D": {Type: "movie", Height: 720},
	} {
		got, ok := m[title]
		if !ok {
			for k, v := range m {
				if len(k) >= len(title) && k[:len(title)] == title {
					got, ok = v, true
				}
			}
		}
		if !ok || got.Type != want.Type || got.Orig != want.Orig || got.Subs != want.Subs || got.Height != want.Height {
			t.Errorf("%s: %+v (erwartet %+v) – Liste %v", title, got, want, m)
		}
	}
	sh := get("kind=tvshow&library=" + itoa(config.MediathekLibraryID))
	if e := sh["HR Live"]; e.Type != "live" {
		t.Errorf("HR Live: %+v", e)
	}
	if e := sh["Kampf um Rohstoffe"]; e.Type != "single" || !e.Subs || e.Orig {
		t.Errorf("Einzelsendung: %+v", e)
	}
	// Serie: eine Folge deutsch (unbekannt), eine OmU → gilt nicht als Originalton
	if e := sh["Alpenwacht"]; e.Type != "series" || !e.Subs {
		t.Errorf("Serie: %+v", e)
	}
}
