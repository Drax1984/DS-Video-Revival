package mediathek

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

func TestEPGPublic(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"Das Erste HD", ""}: "ard:das_erste", {"ZDF HD", ""}: "zdf:zdf", {"3sat HD", ""}: "zdf:3sat", {"ONE HD", ""}: "ard:one",
		{"tagesschau24 HD", ""}: "ard:tagesschau24", {"ZDF Info HD", ""}: "zdf:zdfinfo", {"ZDFinfo HD", ""}: "zdf:zdfinfo",
		{"ZDF Neo HD", ""}: "zdf:ZDFneo", {"KiKA HD", ""}: "zdf:ki.ka", {"phoenix HD", ""}: "zdf:phoenix", {"arte HD", ""}: "ard:arte",
		{"HR-Fernsehen", ""}: "ard:hr", {"WDR HD Köln", ""}: "ard:wdr", {"BR Fernsehen Süd HD", ""}: "ard:br_sued",
		{"NDR FS HH HD", ""}: "ard:ndr_hh", {"SWR BW HD", ""}: "ard:swr_bw", {"rbb Berlin HD", ""}: "ard:rbb_berlin",
		{"MDR Sachsen HD", ""}: "ard:mdr_sachsen", {"SR Fernsehen HD", ""}: "ard:sr", {"Radio Bremen HD", ""}: "ard:rb",
		{"ARD-alpha HD", ""}: "ard:ard_alpha",
		// Livestreams der TV-Mediathek: Titel, sonst Sender
		{"Das Erste Livestream", "ARD"}: "ard:das_erste", {"Livestream", "ZDF"}: "zdf:zdf", {"Livestream", "ARTE.DE"}: "ard:arte",
		// private und ausländische Sender: keine
		{"RTL HD", ""}: "", {"ProSieben HD", ""}: "", {"ORF1 HD", ""}: "", {"Sky One", ""}: "", {"WELT HD", ""}: "", {"SRF 1 HD", ""}: "",
		{"ServusTV HD", ""}: "", {"IPcam Wohnzimmer", ""}: "",
	} {
		if got := epgPublic(in[0], in[1]); got != want {
			t.Errorf("%q/%q: %q, erwartet %q", in[0], in[1], got, want)
		}
	}
}

func TestEPGParse(t *testing.T) {
	now := time.Date(2026, 12, 2, 20, 30, 0, 0, time.UTC)
	ard := `{"events":[
	 {"title":{"short":"Tagesschau"},"synopsis":"Nachrichten","startDate":"2026-12-02T20:00:00Z","endDate":"2026-12-02T20:15:00Z"},
	 {"title":{"short":"Tatort","subTitle":"Der Fall"},"synopsis":"Kommissarin &amp; Kollege<br/>ermitteln.","startDate":"2026-12-02T20:15:00Z","endDate":"2026-12-02T21:45:00Z",
	  "images":{"aspect16x9":{"title":"Bild","src":"https://img.ard.de/bild.jpg?w={width}"}}},
	 {"title":{"short":"Tagesthemen"},"startDate":"2026-12-02T21:45:00Z","endDate":"2026-12-02T22:15:00Z"}]}`
	r := parseARD([]byte(ard), now)
	if r.err != nil || r.now.Title != "Tatort" || r.now.Subtitle != "Der Fall" || r.now.Text != "Kommissarin & Kollege\nermitteln." ||
		r.now.NextTitle != "Tagesthemen" || r.image != "https://img.ard.de/bild.jpg?w=1280" {
		t.Fatalf("ARD: %+v", r)
	}
	zdf := `{"http://zdf.de/rels/cmdm/broadcasts":[{"title":"Volle Kanne","subtitle":null,"text":"<b>Pasta</b><br/>Teuer?",
	 "airtimeBegin":"2026-12-02T21:05:00+01:00","airtimeEnd":"2026-12-02T22:30:00+01:00",
	 "http://zdf.de/rels/image":{"layouts":{"276x155":"https://epg-image.zdf.de/a?layout=276x155","1280x720":"https://epg-image.zdf.de/a?layout=1280x720"}}}]}`
	z := parseZDF([]byte(zdf), now)
	if z.err != nil || z.now.Title != "Volle Kanne" || z.now.Text != "Pasta\nTeuer?" || z.image != "https://epg-image.zdf.de/a?layout=1280x720" {
		t.Fatalf("ZDF: %+v", z)
	}
	if z := parseZDF([]byte(strings.ReplaceAll(zdf, "22:30", "21:20")), now); z.now.Title != "" {
		t.Fatalf("ZDF vorbei: %+v", z)
	}
	e2 := `{"events":[{"title":"Wer wird Millionär?","shortdesc":"Quiz","longdesc":"Mit Günther Jauch","begin_timestamp":1796240100,"duration_sec":5400},
	 {"title":"RTL Nachtjournal","begin_timestamp":1796245500,"duration_sec":1800}]}`
	rr := parseReceiver([]byte(e2), []byte(`{"events":[{"title":"RTL Nachtjournal","begin_timestamp":1796245500,"duration_sec":1800}],"result":true}`))
	if rr.err != nil || rr.now.Title != "Wer wird Millionär?" || rr.now.End != 1796240100+5400 || rr.now.NextTitle != "RTL Nachtjournal" {
		t.Fatalf("Receiver: %+v", rr)
	}
	if rr := parseReceiver([]byte(`{"events":[{"title":"N/A","begin_timestamp":0}]}`), nil); rr.now.Title != "" || rr.err != nil {
		t.Fatalf("Receiver ohne Programm: %+v", rr)
	}
	s := library.LiveNow{Title: "Tatort", Subtitle: "Der Fall", Text: "Text", Start: 1, End: 2, NextTitle: "Tagesthemen", NextStart: 2}.Summary()
	if !strings.HasPrefix(s, "Jetzt ") || !strings.Contains(s, ": Tatort\nDer Fall\n\nText\n\nDanach ") {
		t.Fatalf("Beschreibung: %q", s)
	}
}

// TestEPGRound: Senderliste (öffentlich-rechtlich über ARD, privat vom
// Receiver) und Livestream der TV-Mediathek (ZDF, mit Bild der Sendung).
func TestEPGRound(t *testing.T) {
	now := time.Now().UTC()
	var pic bytes.Buffer
	_ = jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 64, 36)), nil)
	var zdfCalls, boxCalls atomic.Int32
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ard":
			fmt.Fprintf(w, `{"events":[{"title":{"short":"Tatort"},"synopsis":"Krimi","startDate":%q,"endDate":%q,"images":{"x":{"src":"%s/bild.jpg"}}}]}`,
				now.Add(-time.Hour).Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339), srvURL)
		case r.URL.Path == "/live-tv":
			fmt.Fprint(w, `<script>{"videoToken":{"apiToken":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}</script>`)
		case r.URL.Path == "/zdf":
			zdfCalls.Add(1)
			if r.Header.Get("Api-Auth") != "Bearer aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || r.URL.Query().Get("tvServices") != "zdf" {
				http.Error(w, "nein", http.StatusForbidden)
				return
			}
			fmt.Fprintf(w, `{"http://zdf.de/rels/cmdm/broadcasts":[{"title":"heute journal","text":"Nachrichten","airtimeBegin":%q,"airtimeEnd":%q,
				"http://zdf.de/rels/image":{"layouts":{"1280x720":"%s/zdf.jpg"}}}]}`, now.Add(-time.Minute).Format(time.RFC3339), now.Add(30*time.Minute).Format(time.RFC3339), srvURL)
		case r.URL.Path == "/api/epgservicenow" || r.URL.Path == "/api/epgservicenext":
			boxCalls.Add(1)
			if u, p, _ := r.BasicAuth(); u != "root" || p != "geheim" {
				http.Error(w, "401 Authentication required", http.StatusUnauthorized)
				return
			}
			if r.URL.Query().Get("sRef") != "1:0:19:2B66:3F3:1:C00000:0:0:0:" {
				http.NotFound(w, r)
				return
			}
			if strings.HasSuffix(r.URL.Path, "next") {
				fmt.Fprintf(w, `{"events":[{"title":"Nachtjournal","begin_timestamp":%d,"duration_sec":1800}],"result":true}`, now.Add(time.Hour).Unix())
				return
			}
			fmt.Fprintf(w, `{"events":[{"title":"Wer wird Millionär?","longdesc":"Quiz","begin_timestamp":%d,"duration_sec":7200}],"result":true}`,
				now.Add(-time.Hour).Unix())
		case strings.HasSuffix(r.URL.Path, ".jpg"):
			_, _ = w.Write(pic.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	defer func(a, b, c string) { ardNowNextURL, zdfLiveURL, zdfEPGURL = a, b, c }(ardNowNextURL, zdfLiveURL, zdfEPGURL)
	ardNowNextURL, zdfLiveURL, zdfEPGURL = srv.URL+"/ard?channel=", srv.URL+"/live-tv", srv.URL+"/zdf"

	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	box := strings.TrimPrefix(srv.URL, "http://")
	_, ps, _ := strings.Cut(box, ":")
	port, _ := strconv.Atoi(ps)
	lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{
		{Abo: "a1", Show: "Senderliste", Key: "l1", Title: "Das Erste HD", Season: 1, Episode: 1, Time: 3, URL: "http://" + box + "/1:0:19:283D:3FB:1:C00000:0:0:0:", Live: true, List: true},
		{Abo: "a1", Show: "Senderliste", Key: "l2", Title: "RTL HD", Season: 1, Episode: 2, Time: 2, URL: "http://" + box + "/1:0:19:2B66:3F3:1:C00000:0:0:0:", Live: true, List: true},
		{Abo: "a1", Show: "Senderliste", Key: "l3", Title: "IPcam", Season: 1, Episode: 3, Time: 1, URL: "http://cam.example/live.m3u8", Live: true, List: true},
		{Abo: "a2", Show: "Livestream", Key: "z1", Title: "ZDF Livestream", Channel: "ZDF", Season: 0, Episode: 0, Time: 1, URL: "https://example.org/zdf/master.m3u8", Live: true},
	}, map[string]bool{"a1": true, "a2": true}, map[string]bool{"a1": true, "a2": true})
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{
		{ID: "a1", Topic: "Senderliste", Playlist: "liste-1.m3u8", ReceiverPort: port, ReceiverUser: "root", ReceiverPass: "geheim"},
		{ID: "a2", Topic: "Livestream"},
	}}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.AllowPrivate, m.EPGDir = true, filepath.Join(dir, "epg")
	m.epgRound(context.Background())

	byTitle := map[string]library.Item{}
	eps, _ := lib.Items(library.Query{Kind: "episode"})
	for _, it := range eps {
		byTitle[it.Title] = it
	}
	if n, ok := lib.LiveNow(byTitle["Das Erste HD"].ID); !ok || n.Title != "Tatort" || n.Source != "ARD" || n.Image != "" {
		t.Fatalf("Das Erste: %+v %v (Senderliste: kein Bild der Sendung)", n, ok)
	}
	if n, ok := lib.LiveNow(byTitle["RTL HD"].ID); !ok || n.Title != "Wer wird Millionär?" || n.NextTitle != "Nachtjournal" || n.Source != "Receiver" {
		t.Fatalf("RTL: %+v %v", n, ok)
	}
	if _, ok := lib.LiveNow(byTitle["IPcam"].ID); ok {
		t.Fatal("IPcam mit Programm")
	}
	n, ok := lib.LiveNow(byTitle["ZDF Livestream"].ID)
	if !ok || n.Title != "heute journal" || lib.LiveImage(byTitle["ZDF Livestream"].ID) == "" {
		t.Fatalf("ZDF: %+v %v", n, ok)
	}
	// Serie nur aus dem Livestream: zeigt die Sendung; die Senderliste nicht
	if s, ok := lib.ShowLiveNow(byTitle["ZDF Livestream"].ShowID); !ok || s.Title != "heute journal" || lib.ShowLiveImage(byTitle["ZDF Livestream"].ShowID, true) == "" {
		t.Fatalf("Serie des Livestreams: %+v %v", s, ok)
	}
	if _, ok := lib.ShowLiveNow(byTitle["RTL HD"].ShowID); ok {
		t.Fatal("Senderliste zeigt eine Sendung")
	}
	st := m.Status()
	if a := st.Abos["a1"]; a.Live != 3 || a.EPG != 2 {
		t.Fatalf("Status a1: %+v", a)
	}
	// nächster Durchlauf: Sendungen laufen noch – keine neuen Abrufe
	z, b := zdfCalls.Load(), boxCalls.Load()
	m.epgRound(context.Background())
	if zdfCalls.Load() != z || boxCalls.Load() != b {
		t.Fatal("Programm erneut geladen, obwohl die Sendungen noch laufen")
	}
}
