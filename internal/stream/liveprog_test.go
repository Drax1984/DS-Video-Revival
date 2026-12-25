package stream

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLiveProgram: Transportstrom mit zwei Programmen (wie PCTV Broadway mit
// #EXTVLCOPT:program=…): Bild und Ton nur aus dem gewählten Programm; die
// Bildangaben der Quelle gehen an OnLiveInput. Fehlt das Programm im Strom,
// läuft der Livestream ohne Auswahl weiter.
func TestLiveProgram(t *testing.T) {
	ff := findTestFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "mpts.ts")
	out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=25", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-f", "lavfi", "-i", "sine=frequency=880:sample_rate=48000",
		"-t", "16", "-map", "0:v", "-map", "1:v", "-map", "2:a", "-map", "3:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "mp2",
		"-program", "program_num=10301:title=Eins:st=0:st=2", "-program", "program_num=10302:title=Zwei:st=1:st=3",
		"-f", "mpegts", src).CombinedOutput()
	if err != nil {
		t.Skipf("Testsender nicht erzeugbar: %v %s", err, out)
	}
	data, _ := os.ReadFile(src)
	rate := len(data) / 16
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

	got := make(chan LiveInput, 4)
	m := NewHLSManager(ff, filepath.Join(dir, "hls"), 2)
	m.OnLiveInput = func(src string, in LiveInput) {
		if strings.HasPrefix(src, box.URL) {
			got <- in
		}
	}
	run := func(program int) (LiveInput, string) {
		d := LiveDecision(nil, Caps{Name: "apple", Video: map[string]bool{"h264": true}})
		d.Program = program
		j, err := m.StartLive("anna", box.URL+"/TVC/Preview?channel=i111", d, LiveAudio(nil, -1))
		if err != nil {
			t.Fatal(err)
		}
		defer m.Stop(j.ID)
		var in LiveInput
		select {
		case in = <-got:
		case <-time.After(15 * time.Second):
			t.Fatalf("Programm %d: keine Bildangaben", program)
		}
		seg := filepath.Join(j.Dir, "seg00000.ts")
		for end := time.Now().Add(15 * time.Second); !fileExists(seg) && time.Now().Before(end); {
			time.Sleep(200 * time.Millisecond)
		}
		size, err := exec.Command(findTestFFprobe(t, ff), "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0", seg).Output()
		if err != nil {
			b, _ := os.ReadFile(filepath.Join(j.Dir, "ffmpeg.log"))
			t.Fatalf("Programm %d: kein Segment: %v\n%s", program, err, b)
		}
		return in, strings.Fields(string(size) + " ")[0] // ffprobe nennt Programmströme doppelt
	}
	in, size := run(10302)
	if in.Codec != "h264" || in.Width != 320 || in.Height != 240 || in.Field != "progressive" || size != "320,240" {
		t.Fatalf("Programm 10302: %+v, Segment %q", in, size)
	}
	if _, size = run(999); size != "1280,720" {
		t.Fatalf("fehlendes Programm: Segment %s", size)
	}
}

func TestLiveLogFilter(t *testing.T) {
	log := strings.Join([]string{
		"[info] Input #0, mpegts, from 'http://User:abc123@192.168.178.20:80/basicauth/TVC/Preview?channel=i111':",
		"[info]   Program 10301 ",
		"[info]     Stream #0:0[0x100]: Video: h264 (High) ([27][0][0][0] / 0x001B), yuv420p(tv, bt709, top first), 1920x1080 [SAR 1:1 DAR 16:9], 25 fps, 50 tbr, 90k tbn",
		"[info]   Program 10302 ",
		"[info]     Stream #0:2[0x200]: Video: h264 (High), yuv420p(tv, bt709, progressive), 1280x720 [SAR 1:1 DAR 16:9], 50 fps, 50 tbr, 90k tbn",
		"[info] Stream mapping:",
		"[info]   Stream #0:2 -> #0:0 (h264 (native) -> h264 (libx264))",
		"[info] Output #0, hls, to 'index.m3u8':",
		"[hls @ 0x1] [info] Opening 'seg00000.ts.tmp' for writing",
		"[mpegts @ 0x2] [warning] PES packet size mismatch",
		"[http @ 0x3] [error] HTTP error 401 Unauthorized",
	}, "\n")
	var b strings.Builder
	var in LiveInput
	calls := 0
	liveLog(strings.NewReader(log), &b, func(x LiveInput) { in = x; calls++ })
	if calls != 1 {
		t.Fatalf("%d Meldungen", calls)
	}
	if in.Codec != "h264" || in.Field != "progressive" || in.Width != 1280 || in.FPS != 50 {
		t.Fatalf("%+v", in)
	}
	w := b.String()
	if strings.Contains(w, "abc123") || strings.Contains(w, "Opening") || !strings.Contains(w, "PES packet") {
		t.Fatalf("Protokoll:\n%s", w)
	}
	if e := liveErrLines(w, 3); !strings.Contains(e, "401") || strings.Contains(e, "Input #0") {
		t.Fatalf("Fehler: %q", e)
	}
	if got := strings.Join(liveMaps(10301, -1), " "); got != "-map 0:p:10301:v:0 -map 0:p:10301:a:0?" {
		t.Fatal(got)
	}
	if got := strings.Join(liveMaps(0, 1), " "); got != "-map 0:v:0 -map 0:a:1?" {
		t.Fatal(got)
	}
	if liveMaps(0, -1) != nil {
		t.Fatal("ohne Auswahl")
	}
}

// TestLiveLight: Schafft die Umwandlung keine Echtzeit, startet der nächste
// Livestream sparsam (bis 720p, 25 Bilder/s); Einstellung „full“ nicht.
func TestLiveLight(t *testing.T) {
	ff := findTestFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "hd.ts")
	out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=50",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "12", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25",
		"-pix_fmt", "yuv420p", "-c:a", "mp2", "-f", "mpegts", src).CombinedOutput()
	if err != nil {
		t.Skipf("Testsender nicht erzeugbar: %v %s", err, out)
	}
	data, _ := os.ReadFile(src)
	rate := len(data) / 12
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		for i := 0; i < len(data); i += 188 * 50 {
			end := min(i+188*50, len(data))
			if _, err := w.Write(data[i:end]); err != nil {
				return
			}
			fl.Flush()
			time.Sleep(time.Duration(float64(end-i) / float64(rate) * float64(time.Second)))
		}
	}))
	defer box.Close()
	defer func(a, b time.Duration, c float64) { liveSpeedWarmup, liveSpeedWindow, liveSpeedMin = a, b, c }(liveSpeedWarmup, liveSpeedWindow, liveSpeedMin)
	liveSpeedWarmup, liveSpeedWindow, liveSpeedMin = 3*time.Second, 2*time.Second, 50 // nie erreichbar: gilt als zu langsam

	m := NewHLSManager(ff, filepath.Join(dir, "hls"), 2)
	m.HWAccel = "off"
	probe := func(seg string) string {
		b, err := exec.Command(findTestFFprobe(t, ff), "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=height,r_frame_rate", "-of", "csv=p=0", seg).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Fields(string(b) + " ")[0]
	}
	run := func() string {
		d := LiveDecision(nil, Caps{Name: "apple", Video: map[string]bool{"h264": true}})
		j, err := m.StartLive("anna", box.URL+"/live", d, -1)
		if err != nil {
			t.Fatal(err)
		}
		seg := filepath.Join(j.Dir, "seg00000.ts")
		for end := time.Now().Add(20 * time.Second); !fileExists(seg) && time.Now().Before(end); {
			time.Sleep(200 * time.Millisecond)
		}
		got := probe(seg)
		time.Sleep(liveSpeedWarmup + liveSpeedWindow + time.Second) // Prüfung auf Echtzeit abwarten
		m.Stop(j.ID)
		return got
	}
	if got := run(); got != "1080,50/1" {
		t.Fatalf("erster Start: %s", got)
	}
	if !m.liveLight() {
		t.Fatal("zu langsam nicht erkannt")
	}
	if got := run(); got != "720,25/1" {
		t.Fatalf("sparsam: %s", got)
	}
	m.LiveQuality = "full"
	if m.liveLight() {
		t.Fatal("„volle Qualität“ trotzdem sparsam")
	}
}
