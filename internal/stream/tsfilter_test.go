package stream

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestTSProgramFilter: aus einem Strom mit zwei Programmen nur das gewünschte
// (PAT neu, PMT, Bild, Ton); CRC wie bei FFmpeg; fehlt das Programm,
// unverändert.
func TestTSProgramFilter(t *testing.T) {
	ff := findTestFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "mpts.ts")
	out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-f", "lavfi", "-i", "sine=frequency=880:sample_rate=48000",
		"-t", "3", "-map", "0:v", "-map", "1:v", "-map", "2:a", "-map", "3:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "mp2",
		"-program", "program_num=10301:title=Eins:st=0:st=2", "-program", "program_num=10302:title=Zwei:st=1:st=3",
		"-f", "mpegts", src).CombinedOutput()
	if err != nil {
		t.Skipf("Testsender nicht erzeugbar: %v %s", err, out)
	}
	data, _ := os.ReadFile(src)
	// CRC: erste PAT von FFmpeg nachrechnen
	for i := 0; i+tsPacket <= len(data); i += tsPacket {
		if pk := data[i : i+tsPacket]; pk[1]&0x1f == 0 && pk[2] == 0 {
			s := tsSection(pk)
			n := len(s)
			if c := crc32MPEG(s[:n-4]); c != uint32(s[n-4])<<24|uint32(s[n-3])<<16|uint32(s[n-2])<<8|uint32(s[n-1]) {
				t.Fatalf("CRC %08x", c)
			}
			break
		}
	}
	probe := func(b []byte) string {
		p := filepath.Join(dir, "out.ts")
		_ = os.WriteFile(p, b, 0o644)
		o, err := exec.Command(findTestFFprobe(t, ff), "-v", "quiet", "-show_entries", "program=program_id:stream=codec_type,width", "-of", "csv=p=0", p).Output()
		if err != nil {
			t.Fatalf("%v %s", err, o)
		}
		return strings.Join(strings.Fields(string(o)), " ")
	}
	// in ungeraden Häppchen lesen (Pakete über Lesegrenzen)
	got, _ := io.ReadAll(NewTSProgramFilter(io.MultiReader(bytes.NewReader(data[:1000]), bytes.NewReader(data[1000:])), 10302, "test"))
	if p := probe(got); !strings.Contains(p, "10302") || strings.Contains(p, "10301") || !strings.Contains(p, "320") || strings.Contains(p, "640") {
		t.Fatalf("Programm 10302: %s", p)
	}
	if len(got) >= len(data) {
		t.Fatal("nichts gefiltert")
	}
	// mitten im Paket beginnen: Gleichlauf finden
	got, _ = io.ReadAll(NewTSProgramFilter(bytes.NewReader(data[100:]), 10301, "test"))
	if p := probe(got); !strings.Contains(p, "640") || strings.Contains(p, "320") {
		t.Fatalf("Programm 10301: %s", p)
	}
	// Programm fehlt: unverändert ab der dritten PAT (beide Programme)
	got, _ = io.ReadAll(NewTSProgramFilter(bytes.NewReader(data), 999, "test"))
	if p := probe(got); !strings.Contains(p, "10301") || !strings.Contains(p, "10302") {
		t.Fatalf("fehlendes Programm: %s", p)
	}
}

// ServeRawProgram: fortlaufender Strom des Receivers (ohne Länge) → nur das
// Programm; Dateien und HLS bleiben unberührt.
func TestServeRawProgram(t *testing.T) {
	ff := findTestFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "mpts.ts")
	if out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25",
		"-t", "2", "-map", "0:v", "-map", "1:v", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-program", "program_num=1:st=0", "-program", "program_num=2:st=1", "-f", "mpegts", src).CombinedOutput(); err != nil {
		t.Skipf("Testsender nicht erzeugbar: %v %s", err, out)
	}
	data, _ := os.ReadFile(src)
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.(http.Flusher).Flush() // ohne Länge (fortlaufend)
		_, _ = w.Write(data)
	}))
	defer box.Close()
	rec := httptest.NewRecorder()
	ServeRawProgram(rec, httptest.NewRequest("GET", "/", nil), box.URL+"/TVC/Preview?channel=i1", 2)
	b := rec.Body.Bytes()
	if rec.Header().Get("Content-Type") != "video/mp2t" || len(b) == 0 || len(b) >= len(data) || len(b)%tsPacket != 0 {
		t.Fatalf("%q %d von %d", rec.Header().Get("Content-Type"), len(b), len(data))
	}
	p := filepath.Join(dir, "out.ts")
	_ = os.WriteFile(p, b, 0o644)
	o, _ := exec.Command(findTestFFprobe(t, ff), "-v", "quiet", "-show_entries", "stream=width", "-of", "csv=p=0", p).Output()
	if w := strings.Fields(string(o)); len(w) == 0 || w[0] != "320" || strings.Contains(string(o), "640") {
		t.Fatalf("Breiten: %q", o)
	}
}
