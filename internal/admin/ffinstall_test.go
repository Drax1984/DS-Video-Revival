package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/stream"
	"dsvideorevival/internal/upstream"
	"dsvideorevival/internal/vs"
)

// TestFFmpegInstall: FFmpeg 7 nachinstallieren – Katalog von SynoCommunity
// (Plattform und DSM-Version der NAS), DSM lädt das Paket, prüft und
// installiert es; danach wird FFmpeg ohne Neustart eingebunden.
func TestFFmpegInstall(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	var catalogForm, dlForm, compound string
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		catalogForm = r.Form.Encode()
		mu.Unlock()
		w.Write([]byte(`{"packages":[{"package":"ffmpeg6","link":"https://x.example/ffmpeg6.spk"},
			{"package":"ffmpeg7","version":"7.1.1-4","link":"https://x.example/ffmpeg7.v4.spk","md5":"abc123","size":31457280,"deppkgs":null}]}`))
	}))
	defer catalog.Close()
	installed := false
	polls := 0
	dsm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		defer mu.Unlock()
		api, method := r.Form.Get("api"), r.Form.Get("method")
		calls = append(calls, api+"/"+method)
		if r.Form.Get("_sid") != "SID" {
			w.Write([]byte(`{"success":false,"error":{"code":119}}`))
			return
		}
		switch api + "/" + method {
		case "SYNO.API.Info/query":
			w.Write([]byte(`{"success":true,"data":{"SYNO.Core.Package.Installation":{"minVersion":1,"maxVersion":2},
				"SYNO.Core.Package.Installation.Download":{"minVersion":1,"maxVersion":1},"SYNO.Entry.Request":{"minVersion":1,"maxVersion":2}}}`))
		case "SYNO.Core.Package.Installation/install":
			dlForm = r.Form.Encode()
			w.Write([]byte(`{"success":true,"data":{"taskid":"@SYNOPKG_DOWNLOAD_ffmpeg7","progress":0}}`))
		case "SYNO.Core.Package.Installation/status":
			polls++
			fin := polls >= 2
			w.Write([]byte(`{"success":true,"data":{"finished":` + map[bool]string{true: "true", false: "false"}[fin] + `,"progress":0.5}}`))
		case "SYNO.Core.Package.Installation.Download/check":
			w.Write([]byte(`{"success":true,"data":{"filename":"/volume1/@tmp/synopkg/download.x/ffmpeg7.spk","status":"non_installed"}}`))
		case "SYNO.Entry.Request/request":
			compound = r.Form.Get("compound")
			installed = true
			w.Write([]byte(`{"success":true,"data":{"has_fail":false,"result":[{"success":true},{"success":true}]}}`))
		default:
			w.Write([]byte(`{"success":false,"error":{"code":103}}`))
		}
	}))
	defer dsm.Close()
	oldURL, oldPoll, oldSys, oldFind, oldVol := ffCatalogURL, ffPoll, ffSysInfo, ffFind, ffVolume
	ffCatalogURL, ffPoll = catalog.URL, time.Millisecond
	ffSysInfo = func() (string, string, string, string, error) { return "apollolake", "72806", "7", "2", nil }
	ffFind = func() string {
		mu.Lock()
		defer mu.Unlock()
		if installed {
			return "/var/packages/ffmpeg7/target/bin/ffmpeg"
		}
		return ""
	}
	ffVolume = func() string { return "/volume2" }
	defer func() { ffCatalogURL, ffPoll, ffSysInfo, ffFind, ffVolume = oldURL, oldPoll, oldSys, oldFind, oldVol }()

	up, _ := upstream.New(dsm.URL)
	lib, _ := library.Open(filepath.Join(t.TempDir(), "lib.json"))
	s := &vs.Server{Up: up, Lib: lib, HLS: stream.NewHLSManager("", t.TempDir(), 1)}
	cfg := config.Defaults()
	s.SetCfg(cfg)
	h := &Handler{S: s}
	get := func(method, sid string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		h.ffmpegInstall(rec, httptest.NewRequest(method, "/dsvr/api/ffmpeg/install", nil), sid)
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	if code, _ := get("POST", ""); code != http.StatusConflict { // ohne DSM-Anmeldung nicht möglich
		t.Fatalf("ohne Sitzung: %d", code)
	}
	if code, m := get("POST", "SID"); code != 200 || m["possible"] != true {
		t.Fatalf("Start: %d %v", code, m)
	}
	var last map[string]any
	for i := 0; i < 200; i++ {
		_, last = get("GET", "SID")
		if inst, _ := last["install"].(map[string]any); inst["running"] == false {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	inst, _ := last["install"].(map[string]any)
	if inst["done"] != true || inst["error"] != nil || last["ffmpeg"] != true || s.HLS.FFmpeg != "/var/packages/ffmpeg7/target/bin/ffmpeg" {
		t.Fatalf("Ergebnis: %v (FFmpeg %q)", last, s.HLS.FFmpeg)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{"arch=apollolake", "build=72806", "language=enu"} {
		if !strings.Contains(catalogForm, want) {
			t.Errorf("Katalog ohne %s: %s", want, catalogForm)
		}
	}
	for _, want := range []string{"name=ffmpeg7", "checksum=abc123", "filesize=31457280", "operation=install", "blqinst=false", "url=https%3A%2F%2Fx.example%2Fffmpeg7.v4.spk"} {
		if !strings.Contains(dlForm, want) {
			t.Errorf("Download ohne %s: %s", want, dlForm)
		}
	}
	var cmp []map[string]any
	if err := json.Unmarshal([]byte(compound), &cmp); err != nil || len(cmp) != 2 || cmp[0]["method"] != "check" || cmp[0]["id"] != "ffmpeg7" ||
		cmp[1]["method"] != "install" || cmp[1]["volume_path"] != "/volume2" || cmp[1]["path"] != "/volume1/@tmp/synopkg/download.x/ffmpeg7.spk" ||
		cmp[1]["check_codesign"] != false || cmp[1]["installrunpackage"] != true {
		t.Fatalf("Installieren: %v %s", err, compound)
	}
	if code, _ := get("POST", "SID"); code != http.StatusConflict { // jetzt vorhanden
		t.Fatalf("zweiter Start: %d", code)
	}
}

// TestFFmpegInstallNotOffered: gibt es FFmpeg 7 für die Plattform nicht,
// endet der Versuch mit einer verständlichen Meldung (die Oberfläche zeigt
// dann den Weg von Hand).
func TestFFmpegInstallNotOffered(t *testing.T) {
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"packages":[{"package":"git","link":"https://x.example/git.spk"}]}`))
	}))
	defer catalog.Close()
	oldURL, oldSys := ffCatalogURL, ffSysInfo
	ffCatalogURL = catalog.URL
	ffSysInfo = func() (string, string, string, string, error) { return "armada370", "72806", "7", "2", nil }
	defer func() { ffCatalogURL, ffSysInfo = oldURL, oldSys }()
	h := &Handler{S: &vs.Server{}}
	err := h.ffInstall(t.Context(), "SID")
	if err == nil || !strings.Contains(err.Error(), "armada370") {
		t.Fatalf("Meldung: %v", err)
	}
}
