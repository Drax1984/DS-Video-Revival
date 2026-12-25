package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// Netzwerkordner („Medienordner“ → „Netzwerkordner hinzufügen“): DSM hängt
// eine SMB/CIFS- oder NFS-Freigabe eines anderen Geräts in einen Unterordner
// eines freigegebenen Ordners ein – wie File Station → „Remote-Ordner
// einhängen“, mit der DSM-Sitzung des angemeldeten Administrators. DSM
// speichert Zugangsdaten und hängt den Ordner nach jedem Neustart wieder ein;
// DS Video Revival speichert und protokolliert sie nicht.
//
// API: SYNO.FileStation.Mount (mount_remote / unmount) ist nicht offiziell
// dokumentiert. Parameter wie in 0ps/dsm_helper (lib/util/api.dart, Funktion
// „mountFolder“/„unMount“); Werte JSON-kodiert, wie DSMs eigene Oberfläche
// sie sendet. NFS: Format „Server:/Pfad“ wie im DSM-Dialog – noch ungeprüft.

var (
	reNetHost  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,252})$`)
	reNetShare = regexp.MustCompile(`^[^\\:*?"<>|\x00-\x1f]{1,255}$`)
	reNetName  = regexp.MustCompile(`^[^/\\:*?"<>|\x00-\x1f]{1,128}$`)
)

// Meldungen: Vorlage mit {0}, {1} … (Übersetzung in der Weboberfläche) und
// fertiger deutscher Text.
type netStep struct {
	OK   bool     `json:"ok"`
	Text string   `json:"text"`
	Key  string   `json:"key"`
	Args []string `json:"args,omitempty"`
}

type netResult struct {
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
	Args    []string  `json:"args,omitempty"` // zu message (Vorlage)
	Steps   []netStep `json:"steps"`
	Path    string    `json:"path,omitempty"`
}

func fillKey(key string, args []string) string {
	for i, a := range args {
		key = strings.ReplaceAll(key, "{"+strconv.Itoa(i)+"}", a)
	}
	return key
}

func (r *netResult) step(ok bool, key string, a ...any) {
	args := make([]string, len(a))
	for i, x := range a {
		args[i] = fmt.Sprint(x)
	}
	r.Steps = append(r.Steps, netStep{OK: ok, Text: fillKey(key, args), Key: key, Args: args})
}

func (r *netResult) msg(key string, a ...string) {
	r.Message, r.Args = key, a
}

// jsonParam: Wert JSON-kodiert (ohne HTML-Ersatz), wie DSMs Oberfläche.
func jsonParam(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}

// dsmError: Fehlercode einer DSM-Antwort (0 = keiner erkennbar).
func dsmError(m map[string]any) int {
	e, _ := m["error"].(map[string]any)
	switch c := e["code"].(type) {
	case float64:
		return int(c)
	case json.Number:
		n, _ := c.Int64()
		return int(n)
	}
	return 0
}

// File Station API Guide, „Common error codes“ (dokumentiert); weitere
// Codes nennt die Meldung nur als Zahl.
func dsmErrorText(code int) string {
	switch code {
	case 105:
		return "keine Berechtigung (nur für Administratoren)"
	case 106, 107, 119:
		return "DSM-Sitzung abgelaufen – bitte neu anmelden"
	case 400:
		return "ungültige Angaben"
	case 402:
		return "DSM ist gerade ausgelastet"
	case 407:
		return "Vorgang nicht erlaubt"
	case 408:
		return "Ordner nicht gefunden"
	case 409:
		return "Dateisystem nicht unterstützt"
	case 410:
		return "Verbindung zum Gerät fehlgeschlagen – Adresse, Freigabe, Benutzer und Passwort prüfen"
	case 414:
		return "existiert bereits"
	case 418, 419:
		return "ungültiger Name oder Pfad"
	case 421:
		return "Ordner ist belegt"
	case 1100:
		return "Ordner konnte nicht angelegt werden"
	}
	return ""
}

func dsmErr(err error, m map[string]any) string {
	code := dsmError(m)
	if code == 0 {
		return err.Error()
	}
	if t := dsmErrorText(code); t != "" {
		return t + " (DSM-Fehler " + strconv.Itoa(code) + ")"
	}
	return "DSM-Fehler " + strconv.Itoa(code)
}

// dsmCallLong wie dsmCall, mit längerer Wartezeit.
func (h *Handler) dsmCallLong(ctx context.Context, sid string, v url.Values, timeout time.Duration) (map[string]any, error) {
	v.Set("_sid", sid)
	m, err := h.S.Up.CallLong(ctx, "entry.cgi", v, timeout)
	if err != nil {
		return nil, err
	}
	if ok, _ := m["success"].(bool); !ok {
		return m, fmt.Errorf("DSM meldet Fehler %v", m["error"])
	}
	return m, nil
}

func (h *Handler) netAllowed(w http.ResponseWriter, sid string) bool {
	if sid == "" || h.S.Cfg().AuthMode == "local" || h.S.Up == nil {
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, netResult{Message: "Netzwerkordner gehen nur mit DSM-Anmeldung (Anmeldemodus „DSM“)."})
		return false
	}
	return true
}

// netDiscover: GET /dsvr/api/net/discover
func (h *Handler) netDiscover(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	devs, err := discover(ctx, 2500*time.Millisecond)
	if err != nil {
		writeJSON(w, map[string]any{"devices": []netDevice{}, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"devices": devs})
}

type netMountReq struct {
	Proto    string `json:"proto"` // cifs | nfs
	Host     string `json:"host"`
	Share    string `json:"share"` // SMB: Filme oder Filme/Serien; NFS: /volume1/Filme
	User     string `json:"user"`
	Password string `json:"password"`
	Target   string `json:"target"` // freigegebener Ordner, z.B. /volume1/video
	Name     string `json:"name"`   // Unterordner (Einhängepunkt)
	Library  string `json:"library"`
}

// serverSpec: Angabe des anderen Geräts im Format des DSM-Dialogs.
func serverSpec(proto, host, share string) string {
	if proto == "nfs" {
		return host + ":" + share
	}
	return `\\` + host + `\` + strings.ReplaceAll(strings.Trim(share, `/\`), "/", `\`)
}

// sourceSpec: /proc/mounts-Quelle → Angabe für DSM (für „Zugang ändern“).
func sourceSpec(typ, src string) (host, share string, ok bool) {
	if typ == "nfs" {
		i := strings.Index(src, ":/")
		if i <= 0 {
			return "", "", false
		}
		return src[:i], src[i+1:], true
	}
	s := strings.TrimLeft(strings.ReplaceAll(src, `\`, "/"), "/")
	i := strings.Index(s, "/")
	if i <= 0 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

func (q *netMountReq) validate() string {
	q.Host = strings.TrimSpace(strings.Trim(strings.TrimSpace(q.Host), `/\`))
	q.Share = strings.TrimSpace(q.Share)
	q.Name = strings.TrimSpace(q.Name)
	switch q.Proto {
	case "cifs":
		q.Share = strings.Trim(strings.ReplaceAll(q.Share, `\`, "/"), "/")
	case "nfs":
		if !strings.HasPrefix(q.Share, "/") {
			return "NFS: Pfad der Freigabe muss mit „/“ beginnen (z.B. /volume1/Filme)."
		}
		q.User, q.Password = "", ""
	default:
		return "Bitte SMB/CIFS oder NFS wählen."
	}
	if !reNetHost.MatchString(q.Host) {
		return "Bitte Name oder IP-Adresse des Geräts angeben (z.B. 192.168.178.30)."
	}
	if !reNetShare.MatchString(q.Share) {
		return "Bitte den Namen der Freigabe angeben."
	}
	if !reNetName.MatchString(q.Name) || q.Name == "." || q.Name == ".." || library.SkipDir(q.Name) {
		return "Bitte einen gültigen Ordnernamen angeben (ohne / \\ : * ? \" < > | und nicht mit . @ # beginnend)."
	}
	if len(q.User) > 256 || len(q.Password) > 256 {
		return "Benutzer oder Passwort zu lang."
	}
	return ""
}

// netMountPoint: Einhängepunkt (echter Pfad + DSM-Pfad) aus Ziel und Name.
func netMountPoint(target, name string) (real, dsmPath, share string, ok bool) {
	real = filepath.Join(filepath.Clean(target), name)
	_, share, dsmPath, ok = splitShare(real)
	if !ok || strings.Count(strings.Trim(dsmPath, "/"), "/") < 1 {
		return "", "", "", false
	}
	return real, dsmPath, share, true
}

func waitMounted(p string, want bool, d time.Duration) bool {
	for end := time.Now().Add(d); ; {
		_, on := library.NetMounts()[p]
		if on == want || time.Now().After(end) {
			return on == want
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ensureEmptyDir: Einhängepunkt anlegen bzw. prüfen, dass er leer ist.
func (h *Handler) ensureEmptyDir(ctx context.Context, sid, dsmPath string, res *netResult) bool {
	m, err := h.dsmCall(ctx, sid, url.Values{"api": {"SYNO.FileStation.List"}, "version": {"2"}, "method": {"list"},
		"folder_path": {dsmPath}, "limit": {"1"}})
	if err == nil {
		d, _ := m["data"].(map[string]any)
		if n, _ := d["total"].(float64); n > 0 {
			res.step(false, "Ordner {0} ist nicht leer – bitte einen neuen oder leeren Ordner wählen.", dsmPath)
			return false
		}
		res.step(true, "Leerer Ordner {0} vorhanden.", dsmPath)
		return true
	}
	if code := dsmError(m); code != 408 {
		res.step(false, "Ordner {0} nicht prüfbar: {1}", dsmPath, dsmErr(err, m))
		return false
	}
	parent, name := filepath.Dir(dsmPath), filepath.Base(dsmPath)
	m, err = h.dsmCall(ctx, sid, url.Values{"api": {"SYNO.FileStation.CreateFolder"}, "version": {"2"}, "method": {"create"},
		"folder_path": {jsonParam([]string{parent})}, "name": {jsonParam([]string{name})}, "force_parent": {"false"}})
	if err != nil {
		res.step(false, "Ordner {0} nicht angelegt: {1}", dsmPath, dsmErr(err, m))
		return false
	}
	res.step(true, "Ordner {0} angelegt.", dsmPath)
	return true
}

// mountRemote: SYNO.FileStation.Mount mount_remote (siehe oben).
func (h *Handler) mountRemote(ctx context.Context, sid string, q netMountReq, dsmPath string) (map[string]any, error) {
	v := url.Values{"api": {"SYNO.FileStation.Mount"}, "version": {"1"}, "method": {"mount_remote"},
		"mount_type": {jsonParam(strings.ToUpper(q.Proto))}, "server_ip": {jsonParam(serverSpec(q.Proto, q.Host, q.Share))},
		"mount_point": {jsonParam(dsmPath)}, "user_set": {"false"}, "auto_mount": {"true"}, "adv_opt": {jsonParam("")}}
	if q.Proto == "cifs" {
		v.Set("account", jsonParam(q.User))
		v.Set("passwd", jsonParam(q.Password))
	}
	return h.dsmCallLong(ctx, sid, v, 90*time.Second)
}

func (h *Handler) unmountRemote(ctx context.Context, sid, dsmPath string) (map[string]any, error) {
	return h.dsmCallLong(ctx, sid, url.Values{"api": {"SYNO.FileStation.Mount"}, "version": {"1"}, "method": {"unmount"},
		"mount_point": {jsonParam(dsmPath)}, "is_mount_point": {"true"}, "mount_type": {jsonParam("remote")}}, 60*time.Second)
}

func (h *Handler) triggerScan() {
	select {
	case h.scanCh <- struct{}{}:
	default:
	}
}

// netMount: POST /dsvr/api/net/mount – einhängen, Leserecht, Medienordner.
func (h *Handler) netMount(w http.ResponseWriter, r *http.Request, sid string) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !h.netAllowed(w, sid) {
		return
	}
	var q netMountReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&q); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res := netResult{}
	if msg := q.validate(); msg != "" {
		res.msg(msg)
		writeJSON(w, res)
		return
	}
	real, dsmPath, share, ok := netMountPoint(q.Target, q.Name)
	if !ok {
		res.msg("Bitte einen freigegebenen Ordner als Ziel wählen.")
		writeJSON(w, res)
		return
	}
	ty, lid := "movie", 0
	if parts := strings.SplitN(q.Library, ":", 2); len(parts) == 2 && config.ValidType(parts[0]) {
		ty = parts[0]
		lid, _ = strconv.Atoi(parts[1])
	}
	c := *h.S.Cfg()
	for _, f := range c.Folders {
		if filepath.Clean(f.Path) == real {
			res.msg("Dieser Ordner ist bereits eingetragen.")
			writeJSON(w, res)
			return
		}
	}
	src := serverSpec(q.Proto, q.Host, q.Share)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()

	// 1. Einhängepunkt
	if !h.ensureEmptyDir(ctx, sid, dsmPath, &res) {
		res.msg("Abgebrochen.")
		writeJSON(w, res)
		return
	}
	// 2. Einhängen (DSM speichert die Zugangsdaten, „automatisch einhängen“)
	m, err := h.mountRemote(ctx, sid, q, dsmPath)
	if err != nil {
		e := dsmErr(err, m)
		log.Printf("admin: Netzwerkordner %s → %s nicht eingehängt: %s", src, dsmPath, e)
		res.step(false, "{0} nicht eingehängt: {1}", src, e)
		res.msg("Einhängen fehlgeschlagen. Der leere Ordner {0} bleibt bestehen (in File Station löschbar).", dsmPath)
		writeJSON(w, res)
		return
	}
	if waitMounted(real, true, 15*time.Second) {
		h.S.Lib.NoteNetMount(real)
		res.step(true, "{0} eingehängt in {1} (automatisch nach Neustart).", src, dsmPath)
	} else {
		res.step(false, "DSM meldet Erfolg, der Ordner {0} erscheint aber (noch) nicht als eingehängt.", dsmPath)
	}
	log.Printf("admin: Netzwerkordner %s in %s eingehängt", src, dsmPath)
	// 3. Leserecht für den Paketbenutzer
	if !canRead(real) {
		pu := packageUser()
		if err := h.grantPerm(ctx, sid, share, pu, false); err != nil {
			res.step(false, "Leserecht für {0} auf „{1}“ nicht gesetzt: {2}", pu, share, err)
		} else {
			for i := 0; i < 20 && !canRead(real); i++ {
				time.Sleep(500 * time.Millisecond)
			}
			res.step(canRead(real), "Leserecht für {0} auf „{1}“ gesetzt.", pu, share)
		}
	} else {
		res.step(true, "Lesbar für DS Video Revival.")
	}
	// 4. Medienordner
	covered := ""
	for _, f := range c.Folders {
		if strings.HasPrefix(real, filepath.Clean(f.Path)+"/") {
			covered = f.Path
		}
	}
	if covered != "" {
		res.step(true, "Liegt im Medienordner {0} und wird mit ihm eingelesen.", covered)
	} else {
		c.Folders = append(c.Folders, config.Folder{Path: real, Type: ty, LibraryID: lid})
		if err := config.Save(h.CfgPath, c); err != nil {
			res.step(false, "Medienordner nicht gespeichert: {0}", err)
			res.msg("Eingehängt, aber nicht als Medienordner eingetragen.")
			writeJSON(w, res)
			return
		}
		h.S.SetCfg(c)
		res.step(true, "Als Medienordner {0} eingetragen.", real)
	}
	h.triggerScan()
	res.OK, res.Path = true, real
	res.msg("Fertig – die Bibliothek wird eingelesen.")
	writeJSON(w, res)
}

// netTarget: Netzwerkordner zum Pfad (eingehängt oder bekannt).
func (h *Handler) netTarget(p string) (library.NetFolder, bool) {
	p = filepath.Clean(p)
	for _, f := range h.S.Lib.NetFolders(p) {
		if f.Path == p {
			return f, true
		}
	}
	return library.NetFolder{}, false
}

// netUnmount: POST /dsvr/api/net/unmount – trennen, Medienordner entfernen.
func (h *Handler) netUnmount(w http.ResponseWriter, r *http.Request, sid string) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !h.netAllowed(w, sid) {
		return
	}
	var q struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res := netResult{}
	nf, ok := h.netTarget(q.Path)
	_, _, dsmPath, okp := splitShare(q.Path)
	if !ok || !okp {
		res.msg("Kein Netzwerkordner.")
		writeJSON(w, res)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	m, err := h.unmountRemote(ctx, sid, dsmPath)
	if err != nil && nf.Mounted {
		res.step(false, "Nicht getrennt: {0}", dsmErr(err, m))
		res.msg("Trennen fehlgeschlagen.")
		writeJSON(w, res)
		return
	}
	if nf.Mounted && !waitMounted(nf.Path, false, 10*time.Second) {
		res.step(false, "DSM meldet Erfolg, {0} ist aber noch eingehängt.", dsmPath)
		writeJSON(w, res)
		return
	}
	res.step(true, "{0} getrennt.", nf.Source)
	log.Printf("admin: Netzwerkordner %s in %s getrennt", nf.Source, dsmPath)
	h.S.Lib.ForgetNetMount(nf.Path)
	c := *h.S.Cfg()
	kept := c.Folders[:0:0]
	for _, f := range c.Folders {
		if filepath.Clean(f.Path) != nf.Path {
			kept = append(kept, f)
		}
	}
	if len(kept) != len(c.Folders) {
		c.Folders = kept
		if err := config.Save(h.CfgPath, c); err == nil {
			h.S.SetCfg(c)
			res.step(true, "Aus den Medienordnern entfernt.")
		} else {
			res.step(false, "Medienordner nicht gespeichert: {0}", err)
		}
	}
	h.triggerScan()
	res.OK = true
	res.msg("Getrennt. Der leere Ordner {0} bleibt bestehen (in File Station löschbar).", dsmPath)
	writeJSON(w, res)
}

// netRemount: POST /dsvr/api/net/remount – „Zugang ändern“ (SMB): trennen
// und mit neuen Zugangsdaten wieder einhängen. Die Titel bleiben erhalten.
func (h *Handler) netRemount(w http.ResponseWriter, r *http.Request, sid string) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	if !h.netAllowed(w, sid) {
		return
	}
	var q struct {
		Path     string `json:"path"`
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<13)).Decode(&q); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res := netResult{}
	nf, ok := h.netTarget(q.Path)
	_, _, dsmPath, okp := splitShare(q.Path)
	host, share, oks := sourceSpec(nf.Type, nf.Source)
	if !ok || !okp || !oks {
		res.msg("Kein Netzwerkordner.")
		writeJSON(w, res)
		return
	}
	mq := netMountReq{Proto: nf.Type, Host: host, Share: share, User: q.User, Password: q.Password}
	if nf.Type == "nfs" {
		mq.User, mq.Password = "", ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	if m, err := h.unmountRemote(ctx, sid, dsmPath); err == nil {
		waitMounted(nf.Path, false, 10*time.Second)
		res.step(true, "Alte Verbindung getrennt.")
	} else if nf.Mounted {
		res.step(false, "Alte Verbindung nicht getrennt: {0}", dsmErr(err, m))
		res.msg("Abgebrochen.")
		writeJSON(w, res)
		return
	}
	m, err := h.mountRemote(ctx, sid, mq, dsmPath)
	if err != nil {
		e := dsmErr(err, m)
		log.Printf("admin: Netzwerkordner %s → %s nicht wieder eingehängt: %s", nf.Source, dsmPath, e)
		res.step(false, "Nicht eingehängt: {0}", e)
		res.msg("Einhängen fehlgeschlagen – die Titel bleiben erhalten. Bitte Zugangsdaten prüfen und erneut versuchen.")
		writeJSON(w, res)
		return
	}
	on := waitMounted(nf.Path, true, 15*time.Second)
	if on {
		h.S.Lib.NoteNetMount(nf.Path)
	}
	res.step(on, "{0} wieder eingehängt.", nf.Source)
	log.Printf("admin: Netzwerkordner %s in %s mit neuen Zugangsdaten eingehängt", nf.Source, dsmPath)
	h.triggerScan()
	res.OK = on
	res.msg("Fertig.")
	if !on {
		res.msg("DSM meldet Erfolg, der Ordner erscheint aber (noch) nicht als eingehängt.")
	}
	writeJSON(w, res)
}
