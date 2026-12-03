package stream

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBestVariants(t *testing.T) {
	master := `#EXTM3U
#EXT-X-VERSION:3
#EXT-X-INDEPENDENT-SEGMENTS
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aac",LANGUAGE="de",NAME="Deutsch",DEFAULT=YES,URI="audio_de.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=1200000,AVERAGE-BANDWIDTH=1100000,CODECS="avc1.4d401f,mp4a.40.2",RESOLUTION=640x360,AUDIO="aac"
v360.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=3800000,CODECS="avc1.640028,mp4a.40.2",RESOLUTION=1280x720,AUDIO="aac"
v720.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=7800000,CODECS="avc1.640028,mp4a.40.2",RESOLUTION=1920x1080,FRAME-RATE=50.000,AUDIO="aac"
v1080p50.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=6000000,CODECS="avc1.640028,mp4a.40.2",RESOLUTION=1920x1080,FRAME-RATE=25.000,AUDIO="aac"
v1080p25.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=16000000,CODECS="hvc1.2.4.L153",RESOLUTION=3840x2160,AUDIO="aac"
v2160.m3u8
#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=200000,RESOLUTION=640x360,URI="iframe.m3u8"
`
	out, w, h := BestVariants(master)
	if w != 1920 || h != 1080 {
		t.Fatalf("Auflösung %dx%d", w, h)
	}
	for _, want := range []string{"v1080p50.m3u8", "v1080p25.m3u8", `URI="audio_de.m3u8"`, "#EXT-X-VERSION:3"} {
		if !strings.Contains(out, want) {
			t.Fatalf("fehlt %s:\n%s", want, out)
		}
	}
	for _, gone := range []string{"v360", "v720", "v2160", "iframe"} {
		if strings.Contains(out, gone) {
			t.Fatalf("%s noch drin:\n%s", gone, out)
		}
	}
	// nur höhere Auflösungen: die niedrigste darüber
	if _, _, h := BestVariants("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=3840x2160\na\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=2560x1440\nb\n"); h != 1440 {
		t.Fatalf("über Full HD: %d", h)
	}
	// ohne Auflösungen: höchste Datenrate
	out, _, _ = BestVariants("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=5000000\nhigh.m3u8\n")
	if !strings.Contains(out, "high.m3u8") || strings.Contains(out, "low.m3u8") {
		t.Fatalf("Datenrate:\n%s", out)
	}
	// Medienliste und einzelne Variante unverändert
	media := "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg1.ts\n"
	if out, _, _ := BestVariants(media); out != media {
		t.Fatalf("Medienliste verändert:\n%s", out)
	}
}

func TestMasterResolution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1200000,RESOLUTION=640x360\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=7800000,RESOLUTION=1920x1080\nhigh.m3u8\n")
	}))
	defer srv.Close()
	w, h, err := MasterResolution(context.Background(), srv.URL+"/master.m3u8")
	if err != nil || w != 1920 || h != 1080 {
		t.Fatalf("%dx%d %v", w, h, err)
	}
	// ServeRemoteHLS gibt nur die Full-HD-Variante weiter
	rec := httptest.NewRecorder()
	ServeRemoteHLS(rec, httptest.NewRequest("GET", "/x", nil), srv.URL+"/master.m3u8")
	if b := rec.Body.String(); !strings.Contains(b, srv.URL+"/high.m3u8") || strings.Contains(b, "low.m3u8") {
		t.Fatalf("weitergegeben:\n%s", b)
	}
}
