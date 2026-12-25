package vs

import (
	"net/url"
	"strings"
	"testing"
)

// Einstellungen „Umwandlung“: für DS video aus bzw. Datei unter der
// Mindestgröße → Originaldatei; bei „hls“ antwortet das Paket mit „raw“.
func TestTranscodeSettingDSVideo(t *testing.T) {
	ts, _, _ := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	sid := login(t, ts.URL)
	m := call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Movie"}, "version": {"1"}, "method": {"list"}, "_sid": {sid}, "additional": {`["file"]`}})
	var mkvID string
	for _, x := range m["data"].(map[string]any)["movie"].([]any) {
		f := x.(map[string]any)["additional"].(map[string]any)["file"].([]any)[0].(map[string]any)
		if strings.HasSuffix(f["path"].(string), ".mkv") {
			mkvID = itoa(int(num(f["id"])))
		}
	}
	open := func(kind, val string) map[string]any {
		return call(t, ts.URL, url.Values{"api": {"SYNO.VideoStation2.Streaming"}, "version": {"1"}, "method": {"open"}, "_sid": {sid},
			"file": {`{"id":` + mkvID + `}`}, kind: {val}})
	}
	// an (Standard): MKV für tvOS müsste umgewandelt werden, ohne FFmpeg → 1211
	if m := open("hls_remux", `{"device":"tvos"}`); errCode(m) != 1211 {
		t.Fatalf("an: %v", m)
	}
	c := *s.Cfg()
	c.Transcode.OffDSVideo = true
	s.SetCfg(c)
	if m := open("hls_remux", `{"device":"tvos"}`); m["success"] != true || m["data"].(map[string]any)["format"] != "hls_remux" {
		t.Fatalf("aus, hls_remux: %v", m)
	}
	if m := open("hls", `{"device":"tvos"}`); m["success"] != true || m["data"].(map[string]any)["format"] != "raw" {
		t.Fatalf("aus, hls: %v", m)
	}
	// an, aber Datei (7 Byte) kleiner als die Mindestgröße
	c.Transcode.OffDSVideo, c.Transcode.MinMB = false, 1
	s.SetCfg(c)
	if m := open("hls_remux", `{"device":"tvos"}`); m["success"] != true {
		t.Fatalf("Mindestgröße: %v", m)
	}
	// Weboberfläche/Jellyfin aus ändert DS video nicht
	c.Transcode.MinMB, c.Transcode.OffWeb, c.Transcode.OffJellyfin = 0, true, true
	s.SetCfg(c)
	if m := open("hls_remux", `{"device":"tvos"}`); errCode(m) != 1211 {
		t.Fatalf("nur andere aus: %v", m)
	}
}
