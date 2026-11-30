package vs

import (
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"dsvideorevival/internal/library"
	"dsvideorevival/internal/stream"
)

// TestNoServerResume: Die Apps fragen selbst „Fortsetzen?“ (Position steht im
// Dateiobjekt) und springen bei „Ja“ selbst an die Stelle. Der Server startet
// die HLS-Liste deshalb immer am Anfang – sonst setzte er auch bei „Nein“ fort.
func TestNoServerResume(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg fehlt")
	}
	fp, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe fehlt")
	}
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	movies, _ := s.Lib.Items(library.Query{Kind: "movie"})
	f, _ := s.Lib.File(movies[0].FileIDs[0])
	// 10 Minuten Testbild (klein, schnell) an die Stelle der Testdatei
	if b, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=160x90:rate=5", "-t", "600",
		"-c:v", "libx264", "-preset", "ultrafast", "-f", "matroska", f.Path).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, b)
	}
	s.HLS = stream.NewHLSManager(ff, filepath.Join(dir, "hls"), 1)
	s.HLS.HWAccel = "off"
	defer s.HLS.StopAll()
	s.FFprobe = fp
	sid := login(t, ts.URL)
	if err := s.Lib.SetWatch("anna", f.ID, 240); err != nil {
		t.Fatal(err)
	}
	r := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "version": {"1"}, "method": {"open"}, "_sid": {sid},
		"file": {`{"id":` + strconv.Itoa(f.ID) + `}`}, "hls_remux": {`{"device":"ios"}`}})
	if r["success"] != true {
		t.Fatalf("open: %v", r)
	}
	st, _ := s.Streams.Get(r["data"].(map[string]any)["stream_id"].(string), "anna")
	j, ok := s.HLS.Get(st.HLSJob)
	if !ok {
		t.Fatal("keine Umwandlung")
	}
	if pf, _ := s.Lib.File(f.ID); pf.Probe == nil || pf.Probe.Duration < 590 {
		t.Fatalf("Laufzeit nicht ermittelt: %+v", pf.Probe)
	}
	if j.ResumeAt != 0 {
		t.Fatalf("Server setzt selbst fort bei %.0f s", j.ResumeAt)
	}
}
