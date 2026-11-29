package library

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDropTestLiveTV: Sender aus den Live-TV-Testpaketen verschwinden beim
// Öffnen des Index; andere Dateien bleiben.
func TestDropTestLiveTV(t *testing.T) {
	p := filepath.Join(t.TempDir(), "library.json")
	js := `{"next_id":5,"version":1,
 "items":{"1":{"id":1,"kind":"home_video","library_id":9001,"title":"ZDF HD","file_ids":[2]},
          "3":{"id":3,"kind":"movie","library_id":1,"title":"Film","file_ids":[4]}},
 "files":{"2":{"id":2,"item_id":1,"path":"/livetv/box1/0123456789abcdef"},
          "4":{"id":4,"item_id":3,"path":"/volume1/video/Film.mkv","folder":"/volume1/video"}},
 "shows":{},"watch":{}}`
	if err := os.WriteFile(p, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	ix, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ix.Item(1); ok {
		t.Fatal("Sender noch da")
	}
	if _, ok := ix.Item(3); !ok {
		t.Fatal("Film verschwunden")
	}
}
