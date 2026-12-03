package stream

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Kopf echter Listen (November 2026): WDR mit eigenen Tonspuren (mehrere
// DEFAULT=YES), ZDF mit Pfaden ab der Wurzel und http-Adresse.
const wdrMaster = `#EXTM3U
#EXT-X-VERSION:4
#EXT-X-INDEPENDENT-SEGMENTS
#EXT-X-MEDIA:TYPE=SUBTITLES,URI="master_subs.m3u8",GROUP-ID="subs",LANGUAGE="de",NAME="Untertitel",DEFAULT=YES,AUTOSELECT=YES
#EXT-X-MEDIA:TYPE=AUDIO,URI="master-audio1-128.m3u8",GROUP-ID="program_audio",LANGUAGE="de",NAME="Alternate Audio",DEFAULT=YES,AUTOSELECT=YES,CHANNELS="2"
#EXT-X-MEDIA:TYPE=AUDIO,URI="master-audio2-128.m3u8",GROUP-ID="program_audio",LANGUAGE="klare sprache",NAME="Klare Sprache",DEFAULT=YES,AUTOSELECT=YES,CHANNELS="2"
#EXT-X-MEDIA:TYPE=AUDIO,URI="master-audio3-128.m3u8",GROUP-ID="program_audio",LANGUAGE="ad",NAME="Audiodeskription",DEFAULT=YES,AUTOSELECT=YES,CHANNELS="2"
#EXT-X-STREAM-INF:BANDWIDTH=2147200,AVERAGE-BANDWIDTH=1460800,CODECS="avc1.4d401f,mp4a.40.2",RESOLUTION=640x360,FRAME-RATE=50,AUDIO="program_audio",SUBTITLES="subs"
master-360p-1200.m3u8
#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=1003200,AVERAGE-BANDWIDTH=660000,CODECS="avc1.4d401f",RESOLUTION=640x360,URI="master-360p-1200_I-Frame.m3u8"
`

func TestRewritePlaylist(t *testing.T) {
	base, _ := url.Parse("https://wdrlokalzeit.akamaized.net/hls/live/2018025/wdrlz_muensterland/master.m3u8")
	got := string(RewritePlaylist([]byte(wdrMaster), base))
	for _, want := range []string{
		`URI="https://wdrlokalzeit.akamaized.net/hls/live/2018025/wdrlz_muensterland/master_subs.m3u8"`,
		`URI="https://wdrlokalzeit.akamaized.net/hls/live/2018025/wdrlz_muensterland/master-audio1-128.m3u8",GROUP-ID="program_audio",LANGUAGE="de",NAME="Alternate Audio",DEFAULT=YES`,
		`NAME="Klare Sprache",DEFAULT=NO`, `NAME="Audiodeskription",DEFAULT=NO`,
		"\nhttps://wdrlokalzeit.akamaized.net/hls/live/2018025/wdrlz_muensterland/master-360p-1200.m3u8\n",
		`URI="https://wdrlokalzeit.akamaized.net/hls/live/2018025/wdrlz_muensterland/master-360p-1200_I-Frame.m3u8"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("fehlt %q in\n%s", want, got)
		}
	}
	zdf, _ := url.Parse("http://zdf-hls-17.akamaized.net/hls/live/2016500/de/high/master.m3u8")
	got = string(RewritePlaylist([]byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"A1\",NAME=\"TV Ton\",DEFAULT=YES,URI=\"/hls/live/2016500/de/x/4/4.m3u8\"\n"), zdf))
	if !strings.Contains(got, `URI="https://zdf-hls-17.akamaized.net/hls/live/2016500/de/x/4/4.m3u8"`) {
		t.Fatalf("ZDF: %s", got)
	}
	if IsRemoteHLS("https://x.example/a.mp4") || !IsRemoteHLS("https://x.example/live/master.m3u8?t=1") || IsRemoteHLS("/volume1/a.m3u8") {
		t.Fatal("IsRemoteHLS")
	}
}

// TestServeRawRemoteHLS: eine HLS-Quelle der Mediathek geht über ServeRaw als
// Liste mit absoluten Adressen an den Player (keine Umwandlung).
func TestServeRawRemoteHLS(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/live/master.m3u8" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, wdrMaster)
	}))
	defer cdn.Close()
	rec := httptest.NewRecorder()
	ServeRaw(rec, httptest.NewRequest("GET", "/x", nil), cdn.URL+"/live/master.m3u8")
	body := rec.Body.String()
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" || !strings.Contains(body, cdn.URL+"/live/master-360p-1200.m3u8") {
		t.Fatalf("%d %q\n%s", rec.Code, rec.Header().Get("Content-Type"), body)
	}
	rec = httptest.NewRecorder()
	ServeRaw(rec, httptest.NewRequest("GET", "/x", nil), cdn.URL+"/weg/master.m3u8")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("nicht erreichbar: %d", rec.Code)
	}
}

// TestServeRawListSniff: Senderlisten-Adressen ohne „.m3u8“: eine HLS-Liste
// wird am Inhalt erkannt (absolute Adressen), ein fortlaufender MPEG-TS-Strom
// geht unverändert mit Typ video/mp2t durch.
func TestServeRawListSniff(t *testing.T) {
	ts := append([]byte{0x47, 0x40, 0x11, 0x10}, make([]byte, 184+188*20)...)
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/live/ch1":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "\xef\xbb\xbf#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nhd/index.m3u8\n")
		case "/1:0:19:EF10:421:1:C00000:0:0:0:":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(ts)
		default:
			http.NotFound(w, r)
		}
	}))
	defer box.Close()
	rec := httptest.NewRecorder()
	ServeRaw(rec, httptest.NewRequest("GET", "/x", nil), box.URL+"/live/ch1")
	if rec.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" || !strings.HasPrefix(rec.Body.String(), "#EXTM3U\n") ||
		!strings.Contains(rec.Body.String(), box.URL+"/live/hd/index.m3u8") {
		t.Fatalf("HLS: %q %s", rec.Header().Get("Content-Type"), rec.Body)
	}
	rec = httptest.NewRecorder()
	ServeRaw(rec, httptest.NewRequest("GET", "/x", nil), box.URL+"/1:0:19:EF10:421:1:C00000:0:0:0:")
	if rec.Header().Get("Content-Type") != "video/mp2t" || !bytes.Equal(rec.Body.Bytes(), ts) {
		t.Fatalf("MPEG-TS: %q, %d Bytes", rec.Header().Get("Content-Type"), rec.Body.Len())
	}
}
