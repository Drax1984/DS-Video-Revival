package stream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dsvideorevival/internal/library"
)

// TestLiveTS: MPEG-TS wie vom Sat-Receiver (H.264 in Halbbildern wie 1080i,
// Tonspuren MP2 und AC-3, fortlaufend ohne Länge, in Echtzeit) wird zur
// Live-HLS-Liste: gleitendes Fenster ohne Ende/Startstelle, ausgeliefert ab
// zwei Segmenten, Bild in Vollbildern als H.264, Ton AAC, Bild und Ton
// beginnen gleichzeitig.
func TestLiveTS(t *testing.T) {
	ff := findTestFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "sender.ts")
	out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=50",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-f", "lavfi", "-i", "sine=frequency=880:sample_rate=48000",
		"-t", "20", "-map", "0:v", "-map", "1:a", "-map", "2:a", "-vf", "interlace", "-c:v", "libx264", "-preset", "ultrafast", "-flags", "+ilme+ildct",
		"-x264opts", "tff=1", "-g", "12", "-pix_fmt", "yuv420p",
		"-c:a:0", "mp2", "-ac:a:0", "2", "-c:a:1", "ac3", "-ac:a:1", "6", "-output_ts_offset", "36000", "-f", "mpegts", src).CombinedOutput()
	if err != nil {
		t.Skipf("Testsender nicht erzeugbar: %v %s", err, out)
	}
	data, _ := os.ReadFile(src)
	rate := len(data) / 20 // Bytes je Sekunde
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		fl := w.(http.Flusher)
		chunk := 188 * 50
		for i := 0; i < len(data); i += chunk {
			end := min(i+chunk, len(data))
			if _, err := w.Write(data[i:end]); err != nil {
				return
			}
			fl.Flush()
			time.Sleep(time.Duration(float64(end-i) / float64(rate) * float64(time.Second)))
		}
	}))
	defer box.Close()

	d := LiveDecision(nil, Caps{Name: "apple", Video: map[string]bool{"h264": true}})
	if d.CopyVideo || !d.Live || !d.TS || d.Mode != ModeTranscode {
		t.Fatalf("Entscheidung: %+v", d)
	}
	if c := LiveDecision(&library.Probe{OK: true, VideoCodec: "h264", FieldOrder: "progressive"}, Caps{}); !c.CopyVideo {
		t.Fatalf("Vollbilder nicht kopiert: %+v", c)
	}
	m := NewHLSManager(ff, filepath.Join(dir, "hls"), 2)
	start := time.Now()
	j, err := m.StartLive("anna", box.URL+"/1:0:19:EF10:421:1:C00000:0:0:0:", d, LiveAudio(nil, -1))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop(j.ID)
	rec := httptest.NewRecorder()
	m.ServeFile(rec, httptest.NewRequest("GET", "/index.m3u8", nil), j, "index.m3u8", "x/")
	pl := rec.Body.String()
	t.Logf("Liste nach %.1f s:\n%s", time.Since(start).Seconds(), pl)
	if rec.Code != 200 || liveSegments([]byte(pl)) < liveStartSegs || strings.Contains(pl, "#EXT-X-ENDLIST") ||
		strings.Contains(pl, "EXT-X-START") || strings.Contains(pl, "PLAYLIST-TYPE") || !strings.Contains(pl, "x/seg00000.ts") {
		t.Fatalf("Liste (%d):\n%s", rec.Code, pl)
	}
	// VLC: erst mit liveStartSegsVLC Segmenten (VLC lässt Rand und Anfang aus)
	vreq := httptest.NewRequest("GET", "/index.m3u8", nil)
	vreq.Header.Set("User-Agent", "VLC/3.0.24 LibVLC/3.0.24")
	rec = httptest.NewRecorder()
	m.ServeFile(rec, vreq, j, "index.m3u8", "x/")
	if n := liveSegments(rec.Body.Bytes()); rec.Code != 200 || n < liveStartSegsVLC {
		t.Fatalf("VLC: %d Segmente nach %.1f s (%d)", n, time.Since(start).Seconds(), rec.Code)
	}
	seg := filepath.Join(j.Dir, "seg00000.ts")
	info, err := exec.Command(findTestFFprobe(t, ff), "-v", "error", "-show_entries", "stream=codec_name,start_time,field_order", "-of", "json", seg).Output()
	if err != nil {
		t.Fatal(err)
	}
	var pr struct {
		Streams []struct {
			Codec string `json:"codec_name"`
			Start string `json:"start_time"`
			Field string `json:"field_order"`
		} `json:"streams"`
	}
	_ = json.Unmarshal(info, &pr)
	starts := map[string]float64{}
	for _, st := range pr.Streams {
		starts[st.Codec], _ = strconv.ParseFloat(st.Start, 64)
		if st.Codec == "h264" && st.Field != "progressive" {
			t.Fatalf("Bild nicht in Vollbildern: %+v", st)
		}
	}
	if len(starts) != 2 || starts["h264"] == 0 || starts["aac"] == 0 {
		t.Fatalf("Segment: %q", info)
	}
	if diff := starts["aac"] - starts["h264"]; diff < -0.1 || diff > 0.1 {
		t.Fatalf("Ton beginnt %.3f s neben dem Bild", diff)
	}
	if c := j.VideoCodecTag(time.Second); !strings.HasPrefix(c, "avc1.") {
		t.Fatalf("Kennung: %q", c)
	}
}

func findTestFFmpeg(t *testing.T) string {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	return ff
}

func findTestFFprobe(t *testing.T, ff string) string {
	if p, err := exec.LookPath("ffprobe"); err == nil {
		return p
	}
	return ff
}
