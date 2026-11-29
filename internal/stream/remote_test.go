package stream

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// cuttingCDN: wie ein Server eines Senders, der lange (angehaltene)
// Verbindungen kappt – jede Antwort bricht nach limit Bytes ab, obwohl die
// volle Länge angekündigt ist. Fortsetzen geht über Bereichsanfragen.
type cuttingCDN struct {
	data  []byte
	limit int
	mu    sync.Mutex
	cuts  int
	reqs  int
}

func (c *cuttingCDN) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start, end := 0, len(c.data)-1
	if rg := r.Header.Get("Range"); strings.HasPrefix(rg, "bytes=") {
		parts := strings.SplitN(strings.TrimPrefix(rg, "bytes="), "-", 2)
		start, _ = strconv.Atoi(parts[0])
		if len(parts) == 2 && parts[1] != "" {
			end, _ = strconv.Atoi(parts[1])
		}
	}
	if start >= len(c.data) {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("ETag", `"v1"`)
	w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
	status := http.StatusOK
	if r.Header.Get("Range") != "" {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(c.data)))
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)
	n := end - start + 1
	c.mu.Lock()
	c.reqs++
	if n > c.limit {
		n = c.limit
		c.cuts++
	}
	c.mu.Unlock()
	_, _ = w.Write(c.data[start : start+n]) // Rest fehlt: Verbindung bricht ab
}

func testMP4(t *testing.T, ff string, sec int) []byte {
	p := filepath.Join(t.TempDir(), "x.mp4")
	if out, err := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", strconv.Itoa(sec), "-c:v", "libx264", "-preset", "ultrafast", "-g", "50", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", p).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	b, _ := os.ReadFile(p)
	return b
}

// TestHLSRemoteReconnect: bricht die Verbindung zur Mediathek ab, setzt FFmpeg
// an der Stelle fort, statt die Sendung vorzeitig zu beenden.
func TestHLSRemoteReconnect(t *testing.T) {
	ff := FindFFmpeg("")
	if ff == "" {
		t.Skip("kein ffmpeg")
	}
	cdn := &cuttingCDN{data: testMP4(t, ff, 30), limit: 150000}
	srv := httptest.NewServer(cdn)
	defer srv.Close()
	src := srv.URL + "/sendung.mp4"
	m := NewHLSManager(ff, filepath.Join(t.TempDir(), "hls"), 2)
	m.HWAccel = "off"
	// wie DS video (hls_remux): Video und Ton kopiert, durchsuchbare Liste
	d := Decision{Mode: ModeRemux, CopyVideo: true, CopyAudio: true, Duration: 30, Classic: true, Client: "apple", Reason: "Test"}
	j, err := m.Start("anna", src, d, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer m.StopAll()
	select {
	case <-j.doneCh():
	case <-time.After(60 * time.Second):
		t.Fatal("FFmpeg hängt")
	}
	if j.err != nil {
		t.Fatalf("FFmpeg: %v", j.err)
	}
	segs, _ := filepath.Glob(filepath.Join(j.Dir, "*.m4s"))
	ts, _ := filepath.Glob(filepath.Join(j.Dir, "*.ts"))
	if n := len(segs) + len(ts); j.segCount() < 5 || n < j.segCount() {
		t.Fatalf("nur %d von %d Segmenten (Abbrüche: %d)", n, j.segCount(), cdn.cuts)
	}
	if cdn.cuts == 0 {
		t.Fatal("Test ohne Abbruch")
	}
	t.Logf("Anfragen %d, Abbrüche %d", cdn.reqs, cdn.cuts)
}

// TestServeRemoteResume: die Direktwiedergabe (Durchreichen) setzt nach einem
// Abbruch der Mediathek mit einer Bereichsanfrage fort – der Player bekommt die
// ganze Antwort.
func TestServeRemoteResume(t *testing.T) {
	data := make([]byte, 1<<20)
	for i := range data {
		data[i] = byte(i * 7)
	}
	cdn := &cuttingCDN{data: data, limit: 100000}
	srv := httptest.NewServer(cdn)
	defer srv.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeRemote(w, r, srv.URL+"/x.mp4", "") }))
	defer front.Close()
	for _, rg := range []string{"", "bytes=300000-"} {
		req, _ := http.NewRequest("GET", front.URL, nil)
		if rg != "" {
			req.Header.Set("Range", rg)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		want := data
		if rg != "" {
			want = data[300000:]
		}
		if err != nil || len(b) != len(want) || string(b) != string(want) {
			t.Fatalf("Range %q: %v, %d von %d Bytes", rg, err, len(b), len(want))
		}
	}
}

// TestHLSParkResume: Ruft der Player eine Weile nichts ab (Pause, großer
// Puffer), ruht die Sitzung nur: FFmpeg endet, Segmente werden gelöscht, die
// Liste bleibt. Der nächste Abruf erzeugt die Segmente ab dort neu – bisher war
// die Sitzung nach 90 s weg und die Wiedergabe brach ab.
func TestHLSParkResume(t *testing.T) {
	ff := FindFFmpeg("")
	if ff == "" {
		t.Skip("kein ffmpeg")
	}
	src := filepath.Join(t.TempDir(), "film.mp4")
	_ = os.WriteFile(src, testMP4(t, ff, 30), 0o644)
	m := NewHLSManager(ff, filepath.Join(t.TempDir(), "hls"), 2)
	m.HWAccel = "off"
	defer m.StopAll()
	d := Decision{Mode: ModeRemux, CopyVideo: true, CopyAudio: true, Duration: 30, Classic: true, Client: "apple", Reason: "Test"}
	j, err := m.Start("anna", src, d, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	<-j.doneCh()
	get := func(name string) int {
		rec := httptest.NewRecorder()
		m.ServeFile(rec, httptest.NewRequest("GET", "/hls/"+j.ID+"/"+name, nil), j, name, "")
		return rec.Code
	}
	if get("index.m3u8") != 200 || get(j.segName(0)) != 200 {
		t.Fatal("Start")
	}
	// lange nichts abgerufen
	m.IdleTimeout = time.Second
	j.mu.Lock()
	j.lastUse = time.Now().Add(-time.Minute)
	j.mu.Unlock()
	m.reap()
	if _, ok := m.Get(j.ID); !ok {
		t.Fatal("Sitzung entfernt statt angehalten")
	}
	if segs, _ := filepath.Glob(filepath.Join(j.Dir, "*", "*.m4s")); len(segs) > 0 {
		t.Fatalf("Segmente nicht gelöscht: %d", len(segs))
	}
	if segs, _ := filepath.Glob(filepath.Join(j.Dir, "*.m4s")); len(segs) > 0 {
		t.Fatalf("Segmente nicht gelöscht: %d", len(segs))
	}
	// Player spielt weiter: Segment 3 entsteht neu, danach die folgenden
	if c := get(j.segName(3)); c != 200 {
		t.Fatalf("Segment 3 nach Ruhe: %d", c)
	}
	if c := get(j.segName(4)); c != 200 {
		t.Fatalf("Segment 4 nach Ruhe: %d", c)
	}
	// nach sehr langer Ruhe wird die Sitzung entfernt
	j.mu.Lock()
	j.lastUse = time.Now().Add(-parkFor - time.Minute)
	j.mu.Unlock()
	m.reap()
	if _, ok := m.Get(j.ID); ok {
		t.Fatal("Sitzung nach langer Ruhe noch da")
	}
}
