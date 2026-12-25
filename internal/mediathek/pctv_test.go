package mediathek

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// Senderliste wie von PCTV Broadway (Zugangsdaten hier erfunden): Name ohne
// Frequenz, Programm aus #EXTVLCOPT:program, Programmdaten vom Gerät.
func TestPCTVList(t *testing.T) {
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	var gotPath, gotUser, gotPass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ard" { // Das Erste: Programm der ARD (hier ohne Daten)
			http.NotFound(w, r)
			return
		}
		gotPath = r.URL.Path + "?" + r.URL.RawQuery
		gotUser, gotPass, _ = r.BasicAuth()
		if gotUser != "User" || gotPass != "0123456789abcdef0123456789abcdef" {
			http.Error(w, "nein", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/basicauth/TVC/user/data/tv/channels" {
			fmt.Fprint(w, `[{"Id":224,"DisplayName":"RTL Television"},{"Id":5,"DisplayName":"Das Erste HD"}]`)
			return
		}
		if r.URL.Path != "/basicauth/TVC/user/data/epg" || r.URL.Query().Get("ids") != "224" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `[{"Id":224,"Entries":[
			{"Id":3,"Title":"Nachtjournal","StartTime":%d,"EndTime":%d},
			{"Id":1,"Title":"Vorher","StartTime":%d,"EndTime":%d},
			{"Id":2,"Title":"Wer wird Millionär?","StartTime":%d,"EndTime":%d,"ShortDescription":"Quiz","LongDescription":"Die Quizshow mit vier Kandidaten."}]}]`,
			ms(time.Hour), ms(2*time.Hour), ms(-3*time.Hour), ms(-time.Hour), ms(-time.Hour), ms(time.Hour))
	}))
	defer srv.Close()
	defer func(a string) { ardNowNextURL = a }(ardNowNextURL)
	ardNowNextURL = srv.URL + "/ard?channel="
	box := strings.TrimPrefix(srv.URL, "http://")
	m3u := "#EXTM3U\n" +
		"#EXTINF:0,RTL Television @ 12187 MHz\n#EXTVLCOPT:http-caching=800\n#EXTVLCOPT:program=12003\n" +
		"http://User:0123456789abcdef0123456789abcdef@" + box + "/basicauth/TVC/Preview?channel=i224:DDvbS:f12187500:pH:mqpsk:s27500:o3_4:N1:T1089:S12003:E3:b8000:a6;192;1:nRTL+Television&profile=&stid=1\n" +
		"#EXTINF:0,Das Erste HD @ 11493 MHz\n#EXTVLCOPT:program=10301\n" +
		"http://User:0123456789abcdef0123456789abcdef@" + box + "/basicauth/TVC/Preview?channel=i111:DDvbS2:f11493750:pH:m8psk:s22000:o2_3:N1:T1019:S10301:E3:b8000:a6;192;1:nDas+Erste+HD&profile=&stid=1\n"
	l, err := ParseList([]byte(m3u))
	if err != nil || len(l.Entries) != 2 {
		t.Fatal(err, l)
	}
	if e := l.Entries[0]; e.Name != "RTL Television" || e.Program != 12003 || !strings.Contains(e.URL, "a6;192;1:nRTL+Television") {
		t.Fatalf("%+v", e)
	}
	if e := l.Entries[1]; e.Name != "Das Erste HD" || e.Program != 10301 || epgPublic(e.Name, "") != "ard:das_erste" {
		t.Fatalf("%+v", e)
	}
	if base, id, name := epgPCTV(l.Entries[1].URL); id != "111" || name != "Das Erste HD" || base != "http://User:0123456789abcdef0123456789abcdef@"+box+"/basicauth" {
		t.Fatal(base, id, name)
	}
	names := map[int]string{224: "RTL Television", 5: "Das Erste HD", 7: "BR Süd HD"}
	for _, c := range []struct{ id, name, want string }{{"224", "RTL Television", "224"}, {"111", "Das Erste HD", "5"}, {"141", "BR Süd", "7"}} {
		if got, ok := pctvResolve(names, c.id, c.name, ""); !ok || got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
	if _, ok := pctvResolve(names, "999", "Unbekannt TV", ""); ok {
		t.Error("unbekannter Sender zugeordnet")
	}

	dir := t.TempDir()
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	a := config.MediathekAbo{ID: "a1", Topic: "Sat"}
	lib.SyncMediathek(config.MediathekLibraryID, ListEntries(l, a, now.Unix()), map[string]bool{"a1": true}, map[string]bool{"a1": true})
	eps, _ := lib.Items(library.Query{Kind: "episode"})
	var rtl library.Item
	for _, it := range eps {
		if it.Title == "RTL Television" {
			rtl = it
		}
	}
	f, _ := lib.File(rtl.FileIDs[0])
	if f.LiveProgram() != 12003 {
		t.Fatalf("Programm: %+v", f.Remote)
	}
	cfg := config.Config{Mediathek: config.Mediathek{Enabled: true, Abos: []config.MediathekAbo{a}}}
	m := New(func() config.Config { return cfg }, lib, "test")
	m.AllowPrivate = true
	m.epgRound(context.Background())
	n, ok := lib.LiveNow(rtl.ID)
	if !ok || n.Title != "Wer wird Millionär?" || n.Subtitle != "Quiz" || n.Text != "Die Quizshow mit vier Kandidaten." || n.NextTitle != "Nachtjournal" ||
		n.Start != now.Add(-time.Hour).Unix() || n.Source != "Receiver" {
		t.Fatalf("RTL: %+v %v (Anfrage %s)", n, ok, gotPath)
	}
	// Bildangaben vom Livestream lernen → beim nächsten Start Vollbilder kopieren
	lib.LearnLiveInput(f.Source(), "h264", "progressive", 1280, 720, 50)
	if f, _ = lib.File(f.ID); f.Probe == nil || !f.Probe.OK || f.Probe.Height != 720 || f.Probe.FieldOrder != "progressive" {
		t.Fatalf("gelernt: %+v", f.Probe)
	}
}

func TestPCTVParse(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	if r := parsePCTV([]byte(`[{"Id":1,"Entries":[]}]`), now); r.err != nil || r.now.Title != "" {
		t.Fatalf("%+v", r)
	}
	if r := parsePCTV([]byte(`<html>`), now); r.err == nil {
		t.Fatal("kein Fehler")
	}
	if base, id, _ := epgPCTV("http://192.168.178.20:8001/1:0:19:283D:3FB:1:C00000:0:0:0:"); base != "" || id != "" {
		t.Fatal("Enigma2 als Broadway erkannt")
	}
}

// Namen öffentlich-rechtlicher Sender in Receiver-Listen → Programmdaten ARD/ZDF.
func TestEPGPublicReceiverNames(t *testing.T) {
	for name, want := range map[string]string{
		"Das Erste HD": "ard:das_erste", "ZDF HD": "zdf:zdf", "hr-fernsehen HD": "ard:hr", "3sat HD": "zdf:3sat", "arte HD": "ard:arte",
		"KiKA HD": "zdf:ki.ka", "BR Süd HD": "ard:br_sued", "SWR BW HD": "ard:swr_bw", "WDR HD Köln": "ard:wdr",
		"MDR S-Anhalt HD": "ard:mdr_sachsen_anhalt", "NDR FS NDS HD": "ard:ndr_nds", "rbb Berlin HD": "ard:rbb_berlin",
		"SR Fernsehen": "ard:sr", "Radio Bremen TV": "ard:rb", "tagesschau24 HD": "ard:tagesschau24", "Einsfestival HD": "ard:one",
		"PHOENIX HD": "zdf:phoenix", "ZDFinfo HD": "zdf:zdfinfo", "zdf_neo HD": "zdf:ZDFneo", "RTL Television": "",
	} {
		if got := epgPublic(name, ""); got != want {
			t.Errorf("%s: %q, erwartet %q", name, got, want)
		}
	}
}
