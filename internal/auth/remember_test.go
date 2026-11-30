package auth

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"dsvideorevival/internal/upstream"
	"dsvideorevival/internal/webapi"
)

// TestStayLoggedIn: „Angemeldet bleiben“ der Weboberfläche – der eigene
// Parameter geht nicht an DSM, die Sitzung gilt 30 statt 7 Tage seit der
// letzten Nutzung und wird bei DSM wach gehalten, bis DSM sie beendet.
func TestStayLoggedIn(t *testing.T) {
	var mu sync.Mutex
	var sawRemember bool
	used := map[string]int{}
	ended := map[string]bool{}
	dsm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		q, _ := url.ParseQuery(string(b))
		for k, v := range r.URL.Query() {
			q[k] = v
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if q.Has("dsvr_remember") {
			sawRemember = true
		}
		switch {
		case q.Get("method") == "login":
			io.WriteString(w, `{"data":{"sid":"SID-`+q.Get("account")+`"},"success":true}`)
		case ended[q.Get("_sid")]:
			io.WriteString(w, `{"error":{"code":119},"success":false}`)
		case q.Get("api") == "SYNO.Core.Desktop.Initdata":
			used[q.Get("_sid")]++
			io.WriteString(w, `{"data":{"Session":{"user":"anna","is_admin":false}},"success":true}`)
		default:
			io.WriteString(w, `{"success":true,"data":{}}`)
		}
	}))
	defer dsm.Close()
	up, _ := upstream.New(dsm.URL)
	a := NewAdapter("dsm", up, nil, NewStore(""), nil)
	login := func(account, extra string) {
		t.Helper()
		body := "api=SYNO.API.Auth&version=6&method=login&account=" + account + "&passwd=x&session=DSVideoRevival&format=sid" + extra
		r := httptest.NewRequest("POST", "/webapi/entry.cgi", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		raw := []byte(body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		req, _ := webapi.Parse(r)
		rec := httptest.NewRecorder()
		a.HandleAuth(rec, req, raw)
		if !strings.Contains(rec.Body.String(), "SID-"+account) {
			t.Fatalf("Anmeldung %s: %s", account, rec.Body.String())
		}
	}
	login("anna", "&dsvr_remember=1")
	login("bert", "")
	if sawRemember {
		t.Fatal("dsvr_remember an DSM weitergereicht")
	}
	anna, _ := a.Sessions.Peek("SID-anna")
	bert, _ := a.Sessions.Peek("SID-bert")
	if !anna.Remember || bert.Remember {
		t.Fatalf("Kennzeichen: anna %v, bert %v", anna.Remember, bert.Remember)
	}
	// 10 Tage nicht benutzt: ohne Haken abgelaufen, mit Haken noch gültig
	a.Sessions.mu.Lock()
	for _, s := range a.Sessions.m {
		s.LastSeen = time.Now().Add(-10 * 24 * time.Hour)
	}
	a.Sessions.mu.Unlock()
	if _, ok := a.Sessions.Peek("SID-anna"); !ok {
		t.Fatal("angemeldet bleiben: nach 10 Tagen abgelaufen")
	}
	if _, ok := a.Sessions.Peek("SID-bert"); ok {
		t.Fatal("ohne Haken nach 10 Tagen noch gültig")
	}
	// Wachhalten: nur die gemerkte Sitzung wird bei DSM genutzt
	mu.Lock()
	annaBefore, bertBefore := used["SID-anna"], used["SID-bert"]
	mu.Unlock()
	a.keepTick()
	mu.Lock()
	annaN, bertN := used["SID-anna"]-annaBefore, used["SID-bert"]-bertBefore
	mu.Unlock()
	if annaN != 1 || bertN != 0 {
		t.Fatalf("wach gehalten: anna %d, bert %d", annaN, bertN)
	}
	if s, _ := a.Sessions.Peek("SID-anna"); time.Since(s.LastSeen) < 9*24*time.Hour {
		t.Fatal("Wachhalten zählt als Nutzung")
	}
	// DSM beendet die Sitzung → angemeldet bleiben endet
	mu.Lock()
	ended["SID-anna"] = true
	mu.Unlock()
	a.keepTick()
	if _, ok := a.Sessions.Peek("SID-anna"); ok {
		t.Fatal("von DSM beendete Sitzung noch gültig")
	}
	a.keepMu.Lock()
	left := len(a.keep)
	a.keepMu.Unlock()
	if left != 0 {
		t.Fatalf("noch %d Sitzungen im Wachhalten", left)
	}
}
