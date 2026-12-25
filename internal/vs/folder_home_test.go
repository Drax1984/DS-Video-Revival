package vs

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsvideorevival/internal/config"
)

// Privatvideos: Ordneransicht mit echter Ordnerstruktur (Unterordner zum
// Öffnen, Videos direkt im Ordner); andere Bibliotheken bleiben flach.
func TestFolderListHomeVideoTree(t *testing.T) {
	ts, _, dir := newTestServer(t, "local")
	s := ts.Config.Handler.(*Server)
	privat := filepath.Join(dir, "privat")
	for _, p := range []string{"Clip.mp4", "Urlaub 2023/Strand.mp4", "Urlaub 2023/Tag 2/Berg.mp4", "Geburtstag/Torte.mp4", "Leer/notiz.txt"} {
		full := filepath.Join(privat, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, []byte("x"), 0o644)
	}
	cfg := *s.Cfg()
	cfg.Folders = append(cfg.Folders, config.Folder{Path: privat, Type: "home_video", LibraryID: 0})
	s.SetCfg(cfg)
	if _, err := s.Lib.Scan(cfg.Folders); err != nil {
		t.Fatal(err)
	}
	sid := login(t, ts.URL)
	list := func(api, ver, typ, id string) []map[string]any {
		v := url.Values{"api": {api}, "version": {ver}, "method": {"list"}, "_sid": {sid},
			"library_id": {"0"}, "id": {`"` + id + `"`}, "sort_by": {`"title"`}, "sort_direction": {`"asc"`}}
		if typ != "" {
			v.Set("type", `"`+typ+`"`)
		}
		m := call(t, ts.URL, v)
		d := m["data"].(map[string]any)
		key := "object"
		if api == "SYNO.VideoStation.Folder" {
			key = "objects"
		}
		var out []map[string]any
		for _, o := range d[key].([]any) {
			out = append(out, o.(map[string]any))
		}
		return out
	}
	desc := func(objs []map[string]any) string {
		var p []string
		for _, o := range objs {
			p = append(p, o["type"].(string)+":"+o["title"].(string)+":"+itoa(int(num(o["file_count"]))))
		}
		return strings.Join(p, "|")
	}
	for _, api := range [][2]string{{"SYNO.VideoStation2.Folder", "1"}, {"SYNO.VideoStation.Folder", "2"}} {
		root := list(api[0], api[1], "home_video", "")
		if len(root) != 1 || root[0]["title"] != "privat" || num(root[0]["file_count"]) != 4 {
			t.Fatalf("%s Wurzel: %s", api[0], desc(root))
		}
		top := list(api[0], api[1], "home_video", root[0]["id"].(string))
		if got := desc(top); got != "folder:Geburtstag:1|folder:Urlaub 2023:2|home_video:Clip:0" {
			t.Fatalf("%s privat: %s", api[0], got)
		}
		urlaub := list(api[0], api[1], "home_video", top[1]["id"].(string))
		if got := desc(urlaub); got != "folder:Tag 2:1|home_video:Strand:0" {
			t.Fatalf("%s Urlaub: %s", api[0], got)
		}
		tag2 := list(api[0], api[1], "home_video", urlaub[0]["id"].(string))
		if got := desc(tag2); got != "home_video:Berg:0" {
			t.Fatalf("%s Tag 2: %s", api[0], got)
		}
	}
	// ohne Typ in der Anfrage: Bibliothek 0 hat auch Filme → flach wie bisher
	if got := list("SYNO.VideoStation2.Folder", "1", "movie", ""); len(got) == 0 || got[0]["type"] != "folder" {
		t.Fatalf("Filme Wurzel: %v", desc(got))
	}
	movies := list("SYNO.VideoStation2.Folder", "1", "movie", list("SYNO.VideoStation2.Folder", "1", "movie", "")[0]["id"].(string))
	for _, o := range movies {
		if o["type"] == "folder" {
			t.Fatalf("Filme nicht flach: %s", desc(movies))
		}
	}
}
