package jellyfin

import (
	"net/http"
	"path/filepath"
	"testing"

	"dsvideorevival/internal/stream"
)

// Einstellungen „Umwandlung“ für Jellyfin-Apps: aus bzw. Datei unter der
// Mindestgröße → keine Umwandlungsadresse, Direktwiedergabe, HLS abgelehnt.
func TestTranscodeSettingJellyfin(t *testing.T) {
	e := newEnv(t)
	e.s.HLS = stream.NewHLSManager("/nicht/vorhanden/ffmpeg", filepath.Join(e.dir, "hls"), 1)
	tok := e.login("anna")
	it := items(e.json("GET", "/Items?IncludeItemTypes=Movie&Recursive=true&SearchTerm=Film%20B", tok, nil))
	if len(it) != 1 {
		t.Fatalf("Film: %v", names(it))
	}
	id := it[0]["Id"].(string)
	prof := map[string]any{"DeviceProfile": map[string]any{
		"DirectPlayProfiles":  []any{map[string]any{"Container": "mp4", "Type": "Video", "VideoCodec": "h264", "AudioCodec": "aac"}},
		"TranscodingProfiles": []any{map[string]any{"Container": "ts", "Type": "Video", "VideoCodec": "h264", "AudioCodec": "aac", "Protocol": "hls"}},
	}}
	src := func() map[string]any {
		return e.json("POST", "/Items/"+id+"/PlaybackInfo", tok, prof)["MediaSources"].([]any)[0].(map[string]any)
	}
	if s0 := src(); s0["SupportsDirectPlay"] != false || s0["TranscodingUrl"] == nil || s0["SupportsTranscoding"] != true {
		t.Fatalf("an: Umwandlung erwartet: %v", s0)
	}
	set := func(off bool, minMB int) {
		c := *e.s.Cfg()
		c.Transcode.OffJellyfin, c.Transcode.MinMB = off, minMB
		e.s.SetCfg(c)
	}
	for _, tc := range []struct {
		off   bool
		minMB int
	}{{true, 0}, {false, 1}} {
		set(tc.off, tc.minMB)
		if s0 := src(); s0["SupportsDirectPlay"] != true || s0["TranscodingUrl"] != nil || s0["SupportsTranscoding"] != false {
			t.Fatalf("%+v: nur direkt erwartet: %v", tc, s0)
		}
		req, _ := http.NewRequest("GET", e.ts.URL+"/Videos/"+id+"/master.m3u8?MediaSourceId="+id, nil)
		req.Header.Set("X-Emby-Token", tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%+v: HLS %d statt 403", tc, resp.StatusCode)
		}
	}
}
