package config

import "testing"

func TestTranscodeFile(t *testing.T) {
	c := Defaults()
	if !c.TranscodeFile(ClientWeb, 10) || !c.TranscodeFile(ClientDSVideo, 0) || !c.TranscodeFile(ClientJellyfin, 1<<40) {
		t.Fatal("Standard: alles an")
	}
	c.Transcode = Transcode{OffWeb: true, MinMB: 1024}
	if c.TranscodeFile(ClientWeb, 5<<30) || c.TranscodeOn(ClientWeb) {
		t.Fatal("Web aus")
	}
	if c.TranscodeFile(ClientDSVideo, 1<<30-1) || !c.TranscodeFile(ClientDSVideo, 1<<30) || !c.TranscodeFile(ClientJellyfin, 0) {
		t.Fatal("Mindestgröße 1 GB")
	}
	for mb, want := range map[int]string{256: "256 MB", 1024: "1 GB", 1536: "1,5 GB", 51200: "50 GB"} {
		if got := SizeLabel(mb); got != want {
			t.Errorf("%d: %s", mb, got)
		}
	}
}
