package mediathek

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// TestReceiverTest: „Verbindung testen“ – Anmeldung, falscher Port, HTTPS.
func TestReceiverTest(t *testing.T) {
	now := time.Now()
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "root" || p != "geheim" {
			w.Header().Set("WWW-authenticate", `Basic realm="OpenWebif"`)
			http.Error(w, "401 Authentication required", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/statusinfo":
			fmt.Fprint(w, `{"volume":50,"muted":false,"inStandby":"false","currservice_station":"Das Erste HD"}`)
		case "/api/epgservicenow":
			fmt.Fprintf(w, `{"events":[{"title":"Tagesschau","begin_timestamp":%d,"duration_sec":900}],"result":true}`, now.Add(-time.Minute).Unix())
		case "/api/epgservicenext":
			fmt.Fprint(w, `{"events":[],"result":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer box.Close()
	host, ps, _ := net.SplitHostPort(strings.TrimPrefix(box.URL, "http://"))
	port, _ := strconv.Atoi(ps)
	dir := t.TempDir()
	list := "#EXTM3U\n#EXTINF:-1,Das Erste HD\nhttp://" + host + ":8001/1:0:19:283D:3FB:1:C00000:0:0:0:\n"
	_ = os.WriteFile(filepath.Join(dir, "liste-1.m3u8"), []byte(list), 0o640)
	lib, _ := library.Open(filepath.Join(dir, "library.json"))
	m := New(func() config.Config { return config.Config{} }, lib, "test")
	m.ListDir = dir
	ctx := context.Background()
	a := config.MediathekAbo{ID: "a1", Playlist: "liste-1.m3u8", ReceiverPort: port, ReceiverUser: "root", ReceiverPass: "geheim"}
	if msg, err := m.TestReceiver(ctx, a); err != nil || !strings.Contains(msg, "Verbunden") || !strings.Contains(msg, "„Das Erste HD“: Tagesschau") {
		t.Fatalf("richtig: %q %v", msg, err)
	}
	a.ReceiverPass = "falsch"
	if _, err := m.TestReceiver(ctx, a); err == nil || !strings.Contains(err.Error(), "Anmeldung") || strings.Contains(err.Error(), "falsch") {
		t.Fatalf("falsches Passwort: %v", err)
	}
	// freier Port: Verbindung abgelehnt
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	free := l.Addr().(*net.TCPAddr).Port
	l.Close()
	a.ReceiverPass, a.ReceiverPort = "geheim", free
	if _, err := m.TestReceiver(ctx, a); err == nil || !strings.Contains(err.Error(), "abgelehnt") {
		t.Fatalf("freier Port: %v", err)
	}
	// HTTPS auf dem Port
	tls := httptest.NewTLSServer(http.NotFoundHandler())
	defer tls.Close()
	_, tp, _ := net.SplitHostPort(strings.TrimPrefix(tls.URL, "https://"))
	a.ReceiverPort, _ = strconv.Atoi(tp)
	if _, err := m.TestReceiver(ctx, a); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("HTTPS: %v", err)
	}
	// ohne Receiver-Sender in der Liste und ohne Rechner
	if _, err := m.TestReceiver(ctx, config.MediathekAbo{ID: "a2"}); err == nil || !strings.Contains(err.Error(), "Rechner angeben") {
		t.Fatalf("ohne Rechner: %v", err)
	}
}
