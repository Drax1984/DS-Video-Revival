package mediathek

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dsvideorevival/internal/library"
)

func TestZDFCanonical(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.zdf.de/video/serien/die-bergretter-104/stimmen-der-vergangenheit-100": "stimmen-der-vergangenheit-100",
		"https://www.zdf.de/serien/die-bergretter/aus-angst-teil-1-100.html":               "aus-angst-teil-1-100",
		"https://zdf.de/video/serien/x-1/folge-2-100/":                                     "folge-2-100",
		"https://www.ardmediathek.de/video/x/y/z":                                          "",
		"https://www.zdf.de/":              "",
		"https://www.zdf.de/a/Großes Ding": "",
	} {
		if got := zdfCanonical(in); got != want {
			t.Errorf("%s: %q, erwartet %q", in, got, want)
		}
	}
}

// TestZDFEpisodeNumbers: Staffel/Folge vom ZDF (GraphQL wie die ZDF-Mediathek),
// gesammelt abgefragt, zwischengespeichert, bei Ablehnung einzeln; doppelt
// gelistete Sendungsseite nur einmal.
func TestZDFEpisodeNumbers(t *testing.T) {
	numbers := map[string][2]int{"stimmen-100": {18, 1}, "fehltritt-100": {18, 2}, "freier-wille-100": {17, 5}}
	var tokens, queries atomic.Int32
	var rejectBatch, expireOnce atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokens.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "Bearer", "token": "tok" + string(rune('0'+tokens.Load())), "expires": time.Now().Add(time.Hour).Unix()})
		case "/graphql":
			queries.Add(1)
			if r.Method != http.MethodPost || r.Header.Get("Apollo-Require-Preflight") != "true" || !strings.HasPrefix(r.Header.Get("Api-Auth"), "Bearer tok") {
				http.Error(w, "falsch", http.StatusBadRequest)
				return
			}
			if expireOnce.CompareAndSwap(true, false) {
				http.Error(w, "abgelaufen", http.StatusUnauthorized)
				return
			}
			var req struct {
				OperationName string            `json:"operationName"`
				Query         string            `json:"query"`
				Variables     map[string]string `json:"variables"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if rejectBatch.Load() && req.OperationName != "VideoByCanonical" {
				http.Error(w, `{"errors":[{"message":"nicht erlaubt"}]}`, http.StatusBadRequest)
				return
			}
			data := map[string]any{}
			answer := func(alias, c string) {
				if n, ok := numbers[c]; ok {
					data[alias] = map[string]any{"canonical": c, "episodeInfo": map[string]any{"seasonNumber": n[0], "episodeNumber": n[1]}}
				} else if c == "trailer-100" {
					data[alias] = map[string]any{"canonical": c, "episodeInfo": nil}
				} else {
					data[alias] = nil
				}
			}
			if c, ok := req.Variables["canonical"]; ok {
				answer("videoByCanonical", c)
			} else {
				for k, c := range req.Variables {
					answer("v"+k[1:], c)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "cache", "folgen.json")
	m := &Manager{Client: NewClient("test"), AllowPrivate: true, EpisodeFile: file,
		ZDFGraphQLURL: srv.URL + "/graphql", ZDFTokenURL: srv.URL + "/token"}
	page := func(c string) string { return "https://www.zdf.de/video/serien/die-bergretter-104/" + c }
	es := []library.MediathekEntry{
		{Title: "Stimmen", Website: page("stimmen-100"), Time: 3},
		{Title: "Stimmen - Neue Folge", Website: page("stimmen-100"), Time: 4},
		{Title: "Fehltritt", Website: page("fehltritt-100"), Time: 2},
		{Title: "Freier Wille", Website: page("freier-wille-100"), Time: 1},
		{Title: "Trailer", Website: page("trailer-100"), Time: 5},
		{Title: "ARD (S03/E04)", Season: 3, Episode: 4, Website: "https://www.ardmediathek.de/video/x"},
	}
	es = sameVideo(es)
	if len(es) != 5 || es[0].Title != "Stimmen" {
		t.Fatalf("sameVideo: %+v", es)
	}
	m.officialNumbers(context.Background(), es)
	got := ""
	for _, e := range es {
		got += e.Title + "=" + itoa(e.Season) + "/" + itoa(e.Episode) + "|"
	}
	if got != "Stimmen=18/1|Fehltritt=18/2|Freier Wille=17/5|Trailer=0/0|ARD (S03/E04)=3/4|" {
		t.Fatalf("Nummern: %s", got)
	}
	if tokens.Load() != 1 || queries.Load() != 1 {
		t.Fatalf("Anfragen: %d Schlüssel, %d Abfragen (eine gesammelte erwartet)", tokens.Load(), queries.Load())
	}
	m.saveEpisodeCache()
	// neuer Start: aus dem Zwischenspeicher, ohne Anfrage
	m2 := &Manager{Client: NewClient("test"), AllowPrivate: true, EpisodeFile: file,
		ZDFGraphQLURL: srv.URL + "/graphql", ZDFTokenURL: srv.URL + "/token"}
	es2 := []library.MediathekEntry{{Title: "Fehltritt", Website: page("fehltritt-100")}, {Title: "Trailer", Website: page("trailer-100")}}
	m2.officialNumbers(context.Background(), es2)
	if es2[0].Season != 18 || es2[0].Episode != 2 || queries.Load() != 1 {
		t.Fatalf("Zwischenspeicher: %+v, %d Abfragen", es2, queries.Load())
	}
	// gesammelte Abfrage abgelehnt → einzeln; abgelaufener Schlüssel → neu
	rejectBatch.Store(true)
	expireOnce.Store(true)
	m3 := &Manager{Client: NewClient("test"), AllowPrivate: true,
		ZDFGraphQLURL: srv.URL + "/graphql", ZDFTokenURL: srv.URL + "/token"}
	es3 := []library.MediathekEntry{{Title: "A", Website: page("stimmen-100")}, {Title: "B", Website: page("freier-wille-100")}}
	m3.officialNumbers(context.Background(), es3)
	if es3[0].Season != 18 || es3[0].Episode != 1 || es3[1].Season != 17 || es3[1].Episode != 5 {
		t.Fatalf("einzeln: %+v", es3)
	}
	if tokens.Load() < 3 {
		t.Fatalf("Schlüssel nicht erneuert: %d", tokens.Load())
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
