package library

import (
	"path/filepath"
	"testing"
	"time"
)

// TestLiveNoWatch: Livestreams der Mediathek (HLS ohne Laufzeit) speichern
// und melden keine Wiedergabeposition – die DS-video-Apps sprangen sonst beim
// Öffnen der Serie zur „zuletzt gesehenen“ Folge. Sendungen auf Abruf
// (auch als HLS-Liste mit Laufzeit) behalten ihre Position.
func TestLiveNoWatch(t *testing.T) {
	ix, err := Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	ix.SyncMediathek(9000, []MediathekEntry{
		{Abo: "a1", Show: "HR", Key: "live", Channel: "HR", Title: "HR Livestream", Time: 0, URL: "https://example.org/hls/live/hr/master.m3u8"},
		{Abo: "a1", Show: "HR", Key: "vod", Channel: "HR", Title: "Sendung", Time: now - 3600, Duration: 1800, URL: "https://example.org/vod/sendung/master.m3u8"},
	}, map[string]bool{"a1": true}, map[string]bool{"a1": true})
	fileOf := func(title string) (Item, File) {
		t.Helper()
		items, _ := ix.Items(Query{Kind: "episode", Title: title})
		if len(items) != 1 {
			t.Fatalf("%s: %d Folgen", title, len(items))
		}
		f, _ := ix.File(items[0].FileIDs[0])
		return items[0], f
	}
	liveIt, live := fileOf("HR Livestream")
	vodIt, vod := fileOf("Sendung")
	if !live.IsLive() || vod.IsLive() {
		t.Fatalf("IsLive: Livestream %v, Abruf %v", live.IsLive(), vod.IsLive())
	}
	_ = ix.SetWatch("anna", live.ID, 7208)
	_ = ix.SetWatch("anna", vod.ID, 600)
	if _, ok := ix.Watch("anna", live.ID); ok {
		t.Fatal("Position eines Livestreams gespeichert")
	}
	if w, ok := ix.Watch("anna", vod.ID); !ok || w.Position != 600 {
		t.Fatalf("Abruf: %+v %v", w, ok)
	}
	ix.mu.RLock()
	lastLive, lastVod := ix.lastWatchLocked("anna", &liveIt), ix.lastWatchLocked("anna", &vodIt)
	ix.mu.RUnlock()
	if lastLive != 0 || lastVod == 0 {
		t.Fatalf("zuletzt gesehen: Livestream %d, Abruf %d", lastLive, lastVod)
	}
}
