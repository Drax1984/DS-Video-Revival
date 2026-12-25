package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/upstream"
	"dsvideorevival/internal/vs"
)

func TestMoveToRecycle(t *testing.T) {
	root := t.TempDir()
	rc := filepath.Join(root, "#recycle")
	_ = os.MkdirAll(rc, 0o755)
	for i := 0; i < 2; i++ {
		p := filepath.Join(root, "Filme", "Film (2020).mkv")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("x"), 0o644)
		if err := moveToRecycle(p, rc, root); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"Film (2020).mkv", "Film (2020) (1).mkv"} {
		if _, err := os.Stat(filepath.Join(rc, "Filme", n)); err != nil {
			t.Fatalf("%s fehlt im Papierkorb: %v", n, err)
		}
	}
}

func TestDeleteAndTitle(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "Film B (2001).mkv")
	_ = os.WriteFile(p, []byte("x"), 0o644)
	lib, _ := library.Open(filepath.Join(t.TempDir(), "lib.json"))
	if _, err := lib.Scan([]config.Folder{{Path: root, Type: "movie"}}); err != nil {
		t.Fatal(err)
	}
	items, _ := lib.Items(library.Query{Kind: "movie"})
	id := items[0].ID
	h := &Handler{S: &vs.Server{Lib: lib}}
	sess := auth.Session{Account: "admin"}
	post := func(fn func(*Handler, *httptest.ResponseRecorder, string), body string) map[string]any {
		rec := httptest.NewRecorder()
		fn(h, rec, body)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return m
	}
	title := func(h *Handler, w *httptest.ResponseRecorder, b string) {
		h.setTitle(w, httptest.NewRequest("POST", "/dsvr/api/title", strings.NewReader(b)), sess)
	}
	del := func(h *Handler, w *httptest.ResponseRecorder, b string) {
		h.deleteItem(w, httptest.NewRequest("POST", "/dsvr/api/delete", strings.NewReader(b)), sess, "")
	}
	if m := post(title, `{"kind":"movie","id":`+itoa(id)+`,"title":"  Neuer   Titel "}`); m["title"] != "Neuer Titel" {
		t.Fatalf("Titel: %v", m)
	}
	if m := post(del, `{"kind":"movie","id":`+itoa(id)+`}`); m["ok"] != true {
		t.Fatalf("Löschen: %v", m)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("Datei noch vorhanden")
	}
	if _, ok := lib.Item(id); ok {
		t.Fatal("Objekt noch im Index")
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

// TestDSMDelete: Löschen über die File Station API von DSM (Rückfall, wenn
// der Paketbenutzer im Ordner nicht schreiben darf).
func TestDSMDelete(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = r.Form
		if r.Form.Get("_sid") != "SID1" {
			_, _ = w.Write([]byte(`{"success":false,"error":{"code":119}}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer srv.Close()
	up, err := upstream.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{S: &vs.Server{Up: up}}
	if err := h.dsmDelete(context.Background(), "SID1", "/volume1/Downloads/Film/Sample/film.sample.mkv"); err != nil {
		t.Fatal(err)
	}
	if got.Get("api") != "SYNO.FileStation.Delete" || got.Get("method") != "delete" || got.Get("version") != "2" ||
		got.Get("path") != `"/Downloads/Film/Sample/film.sample.mkv"` || got.Get("recursive") != "false" {
		t.Fatalf("Anfrage: %v", got)
	}
	if err := h.dsmDelete(context.Background(), "falsch", "/volume1/Downloads/x.mkv"); err == nil {
		t.Fatal("Fehler von DSM nicht gemeldet")
	}
	if err := h.dsmDelete(context.Background(), "SID1", "/tmp/x.mkv"); err == nil {
		t.Fatal("Pfad außerhalb einer Freigabe angenommen")
	}
}

// TestEditEndpoint: Angaben von Hand (Titel, Jahr, Beschreibung, Darsteller)
// für einen Film; Prüfung der Eingaben, Rücksetzen auf automatisch.
func TestEditEndpoint(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "Film B (2001).mkv"), []byte("x"), 0o644)
	lib, _ := library.Open(filepath.Join(t.TempDir(), "lib.json"))
	if _, err := lib.Scan([]config.Folder{{Path: root, Type: "movie"}}); err != nil {
		t.Fatal(err)
	}
	items, _ := lib.Items(library.Query{Kind: "movie"})
	id := items[0].ID
	h := &Handler{S: &vs.Server{Lib: lib}}
	sess := auth.Session{Account: "admin"}
	post := func(body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		h.setEdit(rec, httptest.NewRequest("POST", "/dsvr/api/edit", strings.NewReader(body)), sess)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	code, m := post(`{"kind":"movie","id":` + itoa(id) + `,"title":"Film B","year":1999,"summary":"Eine Geschichte.","actors":["Anna A"," Ben B "]}`)
	if code != 200 || m["custom_title"] != "" || m["meta"].(map[string]any)["summary"] != "Eine Geschichte." || m["meta"].(map[string]any)["released"] != "1999-01-01" {
		t.Fatalf("Speichern: %d %v", code, m)
	}
	it, _ := lib.Item(id)
	if it.Edit == nil || it.Edit.Year != 1999 || len(it.Edit.Actors) != 2 || it.Edit.Actors[1] != "Ben B" {
		t.Fatalf("gespeichert: %+v", it.Edit)
	}
	// Regie und Drehbuch von Hand
	code, m = post(`{"kind":"movie","id":` + itoa(id) + `,"title":"Film B","directors":["Clara C"],"writers":["Dora D","Emil E"," dora d"]}`)
	meta := m["meta"].(map[string]any)
	if code != 200 || fmt.Sprint(meta["directors"]) != "[Clara C]" || fmt.Sprint(meta["writers"]) != "[Dora D Emil E]" {
		t.Fatalf("Regie/Drehbuch: %d %v", code, m)
	}
	if it, _ := lib.Item(id); len(it.Edit.Directors) != 1 || len(it.Edit.Writers) != 2 || it.Info().Directors[0] != "Clara C" {
		t.Fatalf("Regie/Drehbuch gespeichert: %+v", it.Edit)
	}
	if code, _ := post(`{"kind":"movie","id":` + itoa(id) + `,"year":1500}`); code != 400 {
		t.Fatalf("Jahr 1500 angenommen: %d", code)
	}
	if code, _ := post(`{"kind":"movie","id":99999,"title":"x"}`); code != 404 {
		t.Fatalf("unbekannt: %d", code)
	}
	if code, m := post(`{"kind":"movie","id":` + itoa(id) + `,"title":"","year":0,"summary":"","actors":[]}`); code != 200 || m["edit"] != nil {
		t.Fatalf("zurücksetzen: %d %v", code, m)
	}
}

// TestOrderEndpoint: Reihenfolge der TV-Mediathek von Hand über die
// Weboberfläche (Platz setzen, verschieben, zurücksetzen; Filme abgelehnt).
func TestOrderEndpoint(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "Film B (2001).mkv"), []byte("x"), 0o644)
	lib, _ := library.Open(filepath.Join(t.TempDir(), "lib.json"))
	if _, err := lib.Scan([]config.Folder{{Path: root, Type: "movie"}}); err != nil {
		t.Fatal(err)
	}
	lib.SyncMediathek(config.MediathekLibraryID, []library.MediathekEntry{
		{Abo: "a", Show: "Alpenwacht", Key: "1", Title: "Eins", Season: 18, Episode: 1, Time: 1767000000, URL: "https://x.example/1.mp4"},
		{Abo: "a", Show: "Alpenwacht", Key: "2", Title: "Zwei", Season: 18, Episode: 2, Time: 1767600000, URL: "https://x.example/2.mp4"},
	}, map[string]bool{"a": true}, map[string]bool{"a": true})
	h := &Handler{S: &vs.Server{Lib: lib}}
	sess := auth.Session{Account: "admin"}
	post := func(body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		h.setOrder(rec, httptest.NewRequest("POST", "/dsvr/api/order", strings.NewReader(body)), sess)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	eps, _ := lib.Items(library.Query{Kind: "episode", SortBy: "season_desc"})
	if len(eps) != 2 || eps[1].Title != "Zwei" {
		t.Fatalf("Folgen: %+v", eps)
	}
	zwei, show := eps[1].ID, eps[1].ShowID
	if code, m := post(`{"id":` + itoa(zwei) + `,"move":-1}`); code != 200 || m["episode"] != 1.0 || m["changed"] != true {
		t.Fatalf("hoch: %d %v", code, m)
	}
	if code, m := post(`{"id":` + itoa(zwei) + `,"move":-1}`); code != 200 || m["changed"] != false {
		t.Fatalf("ganz oben: %d %v", code, m)
	}
	if code, m := post(`{"id":` + itoa(zwei) + `,"season":17,"episode":3}`); code != 200 || m["season"] != 17.0 || m["episode"] != 3.0 {
		t.Fatalf("Platz: %d %v", code, m)
	}
	if code, _ := post(`{"id":` + itoa(zwei) + `,"season":17,"episode":0}`); code != 400 {
		t.Fatalf("Folge 0: %d", code)
	}
	movies, _ := lib.Items(library.Query{Kind: "movie"})
	if code, _ := post(`{"id":` + itoa(movies[0].ID) + `,"move":1}`); code != 400 {
		t.Fatalf("Film verschoben: %d", code)
	}
	if code, m := post(`{"show_id":` + itoa(show) + `,"reset":true}`); code != 200 || m["changed"] != true {
		t.Fatalf("zurücksetzen: %d %v", code, m)
	}
	if it, _ := lib.Item(zwei); it.Season != 18 || it.Episode != 2 || it.Pin != nil {
		t.Fatalf("automatisch: %+v", it)
	}
}
