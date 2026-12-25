package admin

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dsvideorevival/internal/library"
	"dsvideorevival/internal/stream"
)

// FFmpeg 7 nachinstallieren – nach Zustimmung in der Weboberfläche, mit der
// DSM-Anmeldung des Administrators. Ablauf wie im Paket-Zentrum: Katalog von
// SynoCommunity für Plattform und DSM-Version dieser NAS abfragen, DSM das
// Paket selbst laden lassen, prüfen und installieren. Eine Paketquelle wird
// dabei nicht angelegt. Klappt etwas nicht, zeigt die Oberfläche den Weg von
// Hand (Paketquelle SynoCommunity, Paket „FFmpeg 7“).

const ffPackage = "ffmpeg7"

var (
	ffCatalogURL = "https://packages.synocommunity.com/"
	ffPoll       = time.Second
	ffSysInfo    = synoSystem
	ffFind       = func() string { return stream.FindFFmpeg("") }
	ffVolume     = installVolume
)

// ffView: Fortschritt der Installation (für die Anzeige).
type ffView struct {
	Running  bool    `json:"running"`
	Done     bool    `json:"done"`
	Step     string  `json:"step,omitempty"`
	Progress float64 `json:"progress,omitempty"`
	Error    string  `json:"error,omitempty"`
}

type ffState struct {
	mu sync.Mutex
	ffView
}

func (s *ffState) set(step string, progress float64) {
	s.mu.Lock()
	s.Step, s.Progress = step, progress
	s.mu.Unlock()
}

func (s *ffState) view() ffView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ffView
}

// synoSystem: Plattform (aus „unique“, z.B. synology_apollolake_718+) und
// DSM-Version dieser NAS – dieselben Angaben, mit denen DSM die Paketquellen
// abfragt.
func synoSystem() (platform, build, major, minor string, err error) {
	kv := func(path string) map[string]string {
		out := map[string]string{}
		f, err := os.Open(path)
		if err != nil {
			return out
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), "=")
			if ok {
				out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
			}
		}
		return out
	}
	info, ver := kv("/etc.defaults/synoinfo.conf"), kv("/etc.defaults/VERSION")
	if p := strings.Split(info["unique"], "_"); len(p) >= 3 && p[0] == "synology" {
		platform = p[1]
	}
	build, major, minor = ver["buildnumber"], ver["majorversion"], ver["minorversion"]
	if platform == "" || build == "" {
		return "", "", "", "", errors.New("Plattform bzw. DSM-Version der NAS nicht lesbar")
	}
	return platform, build, major, minor, nil
}

// installVolume: Volume, auf dem DS Video Revival liegt (dorthin auch FFmpeg).
func installVolume() string {
	if exe, err := os.Executable(); err == nil {
		if p, err := filepath.EvalSymlinks(exe); err == nil {
			if parts := strings.Split(p, "/"); len(parts) > 1 && strings.HasPrefix(parts[1], "volume") {
				return "/" + parts[1]
			}
		}
	}
	return "/volume1"
}

// ffCatalogEntry: Eintrag im Katalog von SynoCommunity.
type ffCatalogEntry struct {
	Package string          `json:"package"`
	Version string          `json:"version"`
	Link    string          `json:"link"`
	MD5     string          `json:"md5"`
	Size    json.RawMessage `json:"size"`
	DepPkgs json.RawMessage `json:"deppkgs"`
}

func ffCatalog(ctx context.Context, platform, build, major, minor string) (ffCatalogEntry, error) {
	form := url.Values{"arch": {platform}, "build": {build}, "major": {major}, "minor": {minor}, "language": {"enu"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ffCatalogURL, strings.NewReader(form.Encode()))
	if err != nil {
		return ffCatalogEntry{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return ffCatalogEntry{}, fmt.Errorf("SynoCommunity nicht erreichbar: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != http.StatusOK {
		return ffCatalogEntry{}, fmt.Errorf("Katalog von SynoCommunity: HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Packages []ffCatalogEntry `json:"packages"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		var list []ffCatalogEntry // ältere Antwortform: nur die Liste
		if json.Unmarshal(raw, &list) != nil {
			return ffCatalogEntry{}, fmt.Errorf("Katalog von SynoCommunity nicht lesbar")
		}
		doc.Packages = list
	}
	for _, p := range doc.Packages {
		if p.Package == ffPackage && p.Link != "" {
			return p, nil
		}
	}
	return ffCatalogEntry{}, fmt.Errorf("SynoCommunity bietet „FFmpeg 7“ für diese NAS (Plattform %s, DSM %s.%s-%s) nicht an", platform, major, minor, build)
}

// dsmAPI ruft eine DSM-API auf: Texte, Zahlen und Wahrheitswerte unverändert,
// Listen und Objekte als JSON (so wie die Bibliothek synology-api, die diese
// Abläufe des Paket-Zentrums nachbildet).
func (h *Handler) dsmAPI(ctx context.Context, sid, cgi, api string, version int, method string, params map[string]any, timeout time.Duration) (map[string]any, error) {
	v := url.Values{"api": {api}, "version": {fmt.Sprint(version)}, "method": {method}, "_sid": {sid}}
	for k, p := range params {
		switch x := p.(type) {
		case string:
			v.Set(k, x)
		case bool, int, int64, float64:
			v.Set(k, fmt.Sprint(x))
		default:
			v.Set(k, jsonParam(p))
		}
	}
	m, err := h.S.Up.CallLong(ctx, cgi, v, timeout)
	if err != nil {
		return nil, err
	}
	if ok, _ := m["success"].(bool); !ok {
		return m, fmt.Errorf("%s/%s: DSM meldet Fehler %v", api, method, m["error"])
	}
	d, _ := m["data"].(map[string]any)
	return d, nil
}

// apiVersions: kleinste bzw. größte Version der benötigten DSM-APIs.
func (h *Handler) apiVersions(ctx context.Context, sid string, apis ...string) (map[string][2]int, error) {
	d, err := h.dsmAPI(ctx, sid, "query.cgi", "SYNO.API.Info", 1, "query", map[string]any{"query": strings.Join(apis, ",")}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errors.New("DSM nennt die Versionen seiner Schnittstellen nicht")
	}
	out := map[string][2]int{}
	for _, a := range apis {
		e, _ := d[a].(map[string]any)
		lo, _ := e["minVersion"].(float64)
		hi, _ := e["maxVersion"].(float64)
		if lo == 0 {
			return nil, fmt.Errorf("DSM kennt %s nicht", a)
		}
		out[a] = [2]int{int(lo), int(hi)}
	}
	return out, nil
}

// ffInstall: der eigentliche Ablauf (läuft im Hintergrund).
func (h *Handler) ffInstall(ctx context.Context, sid string) error {
	st := &h.ff
	st.set("FFmpeg 7 im Katalog von SynoCommunity suchen", 0)
	platform, build, major, minor, err := ffSysInfo()
	if err != nil {
		return err
	}
	pkg, err := ffCatalog(ctx, platform, build, major, minor)
	if err != nil {
		return err
	}
	if s := strings.TrimSpace(string(pkg.DepPkgs)); s != "" && s != "null" && s != `""` && s != "[]" {
		return fmt.Errorf("FFmpeg 7 braucht weitere Pakete (%s)", s)
	}
	const inst, dl, entry = "SYNO.Core.Package.Installation", "SYNO.Core.Package.Installation.Download", "SYNO.Entry.Request"
	vers, err := h.apiVersions(ctx, sid, inst, dl, entry)
	if err != nil {
		return err
	}
	// 1. DSM lädt das Paket selbst herunter
	st.set("FFmpeg 7 "+pkg.Version+" herunterladen", 0.05)
	var size string // Zahl oder Text im Katalog
	if json.Unmarshal(pkg.Size, &size) != nil {
		size = strings.TrimSpace(string(pkg.Size))
	}
	d, err := h.dsmAPI(ctx, sid, "entry.cgi", inst, vers[inst][0], "install", map[string]any{
		"operation": "install", "type": 0, "blqinst": false, "url": pkg.Link, "name": ffPackage, "checksum": pkg.MD5, "filesize": size,
	}, time.Minute)
	if err != nil {
		return err
	}
	task, _ := d["taskid"].(string)
	if task == "" {
		return errors.New("DSM hat den Download nicht angenommen")
	}
	for deadline := time.Now().Add(15 * time.Minute); ; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d, err = h.dsmAPI(ctx, sid, "entry.cgi", inst, vers[inst][0], "status", map[string]any{"task_id": task}, 30*time.Second)
		if err != nil {
			return err
		}
		p, _ := d["progress"].(float64)
		st.set("FFmpeg 7 "+pkg.Version+" herunterladen", 0.05+0.6*min(p, 1))
		if fin, _ := d["finished"].(bool); fin {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("Download dauert zu lange")
		}
		time.Sleep(ffPoll)
	}
	d, err = h.dsmAPI(ctx, sid, "entry.cgi", dl, vers[dl][0], "check", map[string]any{"taskid": task}, time.Minute)
	if err != nil {
		return err
	}
	file, _ := d["filename"].(string)
	if file == "" {
		return errors.New("DSM nennt die geladene Paketdatei nicht")
	}
	// 2. prüfen und installieren (eine Anfrage, wie im Paket-Zentrum)
	st.set("FFmpeg 7 installieren", 0.7)
	compound := []map[string]any{
		{"api": inst, "method": "check", "version": vers[inst][0], "id": ffPackage, "install_type": "", "install_on_cold_storage": false,
			"breakpkgs": nil, "blCheckDep": false, "replacepkgs": nil},
		{"api": inst, "method": "install", "version": vers[inst][0], "type": 0, "volume_path": ffVolume(), "path": file,
			"check_codesign": false, "force": false, "installrunpackage": true, "extra_values": "{}"},
	}
	d, err = h.dsmAPI(ctx, sid, "entry.cgi", entry, vers[entry][1], "request", map[string]any{
		"mode": "sequential", "stop_when_error": true, "compound": compound,
	}, 10*time.Minute)
	if err != nil {
		return err
	}
	if fail, _ := d["has_fail"].(bool); fail {
		res, _ := d["result"].([]any)
		for _, r := range res {
			if m, _ := r.(map[string]any); m != nil {
				if ok, _ := m["success"].(bool); !ok {
					return fmt.Errorf("%v/%v: DSM meldet Fehler %v", m["api"], m["method"], m["error"])
				}
			}
		}
		return errors.New("Installation abgelehnt")
	}
	// 3. FFmpeg einbinden
	st.set("FFmpeg 7 einbinden", 0.95)
	for deadline := time.Now().Add(2 * time.Minute); ; {
		if ff := ffFind(); ff != "" {
			h.useFFmpeg(ff)
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("FFmpeg 7 ist installiert, wird aber nicht gefunden – bitte DS Video Revival neu starten")
		}
		time.Sleep(ffPoll)
	}
}

// useFFmpeg schaltet auf das neu installierte FFmpeg um (wie Einstellungen).
func (h *Handler) useFFmpeg(ff string) {
	if h.S.HLS == nil {
		return
	}
	h.S.HLS.SetFFmpeg(ff)
	if library.IsFFmpegTool(h.S.FFprobe) || h.S.FFprobe == "" {
		if fp := library.FindFFprobe(ff); fp != "" {
			h.S.FFprobe = fp
		} else {
			h.S.FFprobe = ff
		}
	}
	log.Printf("ffmpeg: %s (eben installiert)", ff)
}

// redetectFFmpeg: fehlt FFmpeg (und ist kein Pfad eingetragen), erneut suchen.
func (h *Handler) redetectFFmpeg() {
	if h.S.HLS == nil || h.S.HLS.FFmpeg != "" || h.S.Cfg() == nil || h.S.Cfg().FFmpeg != "" {
		return
	}
	if ff := ffFind(); ff != "" {
		h.useFFmpeg(ff)
	}
}

// ffmpegInstall: GET Stand, POST startet die Installation.
func (h *Handler) ffmpegInstall(w http.ResponseWriter, r *http.Request, sid string) {
	h.redetectFFmpeg()
	have := h.S.HLS != nil && h.S.HLS.FFmpeg != ""
	if r.Method == http.MethodPost {
		switch {
		case have:
			jsonErr(w, http.StatusConflict, "FFmpeg ist bereits vorhanden.")
			return
		case sid == "" || h.S.Cfg().AuthMode == "local" || h.S.Up == nil:
			jsonErr(w, http.StatusConflict, "Das geht nur mit DSM-Anmeldung (Anmeldemodus „DSM“).")
			return
		}
		h.ff.mu.Lock()
		if h.ff.Running {
			h.ff.mu.Unlock()
			jsonErr(w, http.StatusConflict, "Die Installation läuft bereits.")
			return
		}
		h.ff.Running, h.ff.Done, h.ff.Error, h.ff.Step, h.ff.Progress = true, false, "", "", 0
		h.ff.mu.Unlock()
		log.Printf("admin: FFmpeg 7 wird installiert (SynoCommunity)")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			err := h.ffInstall(ctx, sid)
			h.ff.mu.Lock()
			h.ff.Running, h.ff.Done = false, err == nil
			if err != nil {
				h.ff.Error = err.Error()
				log.Printf("admin: FFmpeg 7 nicht installiert: %v", err)
			} else {
				h.ff.Step, h.ff.Progress = "", 1
				log.Printf("admin: FFmpeg 7 installiert")
			}
			h.ff.mu.Unlock()
		}()
	}
	v := h.ff.view()
	writeJSON(w, map[string]any{"ffmpeg": h.S.HLS != nil && h.S.HLS.FFmpeg != "", "install": v,
		"possible": sid != "" && h.S.Cfg().AuthMode != "local" && h.S.Up != nil})
}
