package admin

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/upstream"
	"dsvideorevival/internal/vs"
)

// Netzwerkordner einhängen, Zugang ändern, trennen – gegen ein nachgebautes
// DSM. Geprüft: Parameterformat (JSON-kodiert wie dsm_helper), Medienordner-
// Eintrag, Passwort nie im Protokoll oder in der Konfiguration.
func TestNetMountFlow(t *testing.T) {
	dir := t.TempDir()
	mounts := filepath.Join(dir, "mounts")
	_ = os.WriteFile(mounts, []byte("/dev/md0 / ext4 rw 0 0\n"), 0o644)
	oldM, oldD := library.MountsFile, library.NetDial
	library.MountsFile = mounts
	library.NetDial = func(string) bool { return true }
	defer func() { library.MountsFile, library.NetDial = oldM, oldD }()
	var logBuf bytes.Buffer
	log.SetOutput(&logBuf)
	defer log.SetOutput(os.Stderr)

	const entry = `//192.168.178.30/Filme /volume1/video/NAS2 cifs rw,addr=127.0.0.1 0 0` + "\n"
	var mu sync.Mutex
	var calls []string
	var lastMount map[string]string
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
		case "SYNO.FileStation.List/list":
			w.Write([]byte(`{"success":false,"error":{"code":408}}`))
		case "SYNO.FileStation.CreateFolder/create":
			if r.Form.Get("folder_path") != `["/video"]` || r.Form.Get("name") != `["NAS2"]` {
				w.Write([]byte(`{"success":false,"error":{"code":400}}`))
				return
			}
			w.Write([]byte(`{"success":true,"data":{"folders":[]}}`))
		case "SYNO.FileStation.Mount/mount_remote":
			lastMount = map[string]string{}
			for k := range r.Form {
				lastMount[k] = r.Form.Get(k)
			}
			if lastMount["passwd"] == `"falsch"` {
				w.Write([]byte(`{"success":false,"error":{"code":410}}`))
				return
			}
			_ = os.WriteFile(mounts, []byte("/dev/md0 / ext4 rw 0 0\n"+entry), 0o644)
			w.Write([]byte(`{"success":true}`))
		case "SYNO.FileStation.Mount/unmount":
			if r.Form.Get("mount_point") != `"/video/NAS2"` || r.Form.Get("mount_type") != `"remote"` {
				w.Write([]byte(`{"success":false,"error":{"code":400}}`))
				return
			}
			_ = os.WriteFile(mounts, []byte("/dev/md0 / ext4 rw 0 0\n"), 0o644)
			w.Write([]byte(`{"success":true}`))
		default:
			w.Write([]byte(`{"success":false,"error":{"code":103}}`))
		}
	}))
	defer dsm.Close()
	up, _ := upstream.New(dsm.URL)
	ix, err := library.Open(filepath.Join(dir, "lib.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &vs.Server{Up: up, Lib: ix}
	c := config.Defaults()
	s.SetCfg(c)
	cfgPath := filepath.Join(dir, "config.json")
	scan := make(chan struct{}, 1)
	h := &Handler{S: s, CfgPath: cfgPath, scanCh: scan}

	post := func(fn func(http.ResponseWriter, *http.Request, string), body any) netResult {
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(b)), "SID")
		var res netResult
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return res
	}
	pw := `geh"eim\1`
	res := post(h.netMount, map[string]any{"proto": "cifs", "host": "192.168.178.30", "share": "Filme", "user": "gast", "password": pw,
		"target": "/volume1/video", "name": "NAS2", "library": "tvshow:0"})
	if !res.OK || res.Path != "/volume1/video/NAS2" {
		t.Fatalf("mount: %+v", res)
	}
	want := map[string]string{"mount_type": `"CIFS"`, "server_ip": `"\\\\192.168.178.30\\Filme"`, "mount_point": `"/video/NAS2"`,
		"auto_mount": "true", "account": `"gast"`, "passwd": `"geh\"eim\\1"`, "adv_opt": `""`, "version": "1"}
	for k, v := range want {
		if lastMount[k] != v {
			t.Errorf("mount_remote %s = %s, erwartet %s", k, lastMount[k], v)
		}
	}
	cf := h.S.Cfg().Folders
	if len(cf) != 1 || cf[0].Path != "/volume1/video/NAS2" || cf[0].Type != "tvshow" {
		t.Fatalf("Ordner: %+v", cf)
	}
	select {
	case <-scan:
	default:
		t.Fatal("kein Scan angestoßen")
	}
	saved, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(saved), "eim") || strings.Contains(logBuf.String(), "eim") {
		t.Fatal("Passwort gespeichert oder protokolliert")
	}
	// schon eingetragen
	if res = post(h.netMount, map[string]any{"proto": "cifs", "host": "192.168.178.30", "share": "Filme", "target": "/volume1/video", "name": "NAS2", "library": "movie:0"}); res.OK {
		t.Fatal("doppelt eingetragen")
	}
	// Zugang ändern: falsches Passwort → Fehler 410, Titel bleiben (Ordner bleibt eingetragen)
	res = post(h.netRemount, map[string]any{"path": "/volume1/video/NAS2", "user": "gast", "password": "falsch"})
	if res.OK || !strings.Contains(res.Steps[len(res.Steps)-1].Text, "410") {
		t.Fatalf("remount falsch: %+v", res)
	}
	if len(h.S.Cfg().Folders) != 1 {
		t.Fatal("Ordner bei Fehlschlag entfernt")
	}
	// bekannt, obwohl nicht mehr eingehängt (beim Einhängen gemerkt)
	res = post(h.netRemount, map[string]any{"path": "/volume1/video/NAS2", "user": "gast", "password": "neu"})
	if !res.OK || lastMount["passwd"] != `"neu"` || lastMount["server_ip"] != `"\\\\192.168.178.30\\Filme"` {
		t.Fatalf("remount: %+v %v", res, lastMount)
	}
	// trennen
	res = post(h.netUnmount, map[string]any{"path": "/volume1/video/NAS2"})
	if !res.OK || len(h.S.Cfg().Folders) != 0 || len(ix.NetFolders("/volume1/video")) != 0 {
		t.Fatalf("unmount: %+v", res)
	}
	// ungültige Eingaben
	for _, bad := range []map[string]any{
		{"proto": "ftp", "host": "a", "share": "b", "target": "/volume1/video", "name": "x"},
		{"proto": "cifs", "host": "a b", "share": "b", "target": "/volume1/video", "name": "x"},
		{"proto": "cifs", "host": "a", "share": "b", "target": "/volume1/video", "name": "../x"},
		{"proto": "cifs", "host": "a", "share": "b", "target": "/volume1/video", "name": "@eaDir"},
		{"proto": "nfs", "host": "a", "share": "export", "target": "/volume1/video", "name": "x"},
		{"proto": "cifs", "host": "a", "share": "b", "target": "/tmp", "name": "x"},
	} {
		if res = post(h.netMount, bad); res.OK || res.Message == "" {
			t.Errorf("%v angenommen: %+v", bad, res)
		}
	}
}

func TestNetSpecs(t *testing.T) {
	if s := serverSpec("cifs", "nas2", "Filme/Serien"); s != `\\nas2\Filme\Serien` {
		t.Fatal(s)
	}
	if s := serverSpec("nfs", "192.168.178.30", "/volume1/Filme"); s != "192.168.178.30:/volume1/Filme" {
		t.Fatal(s)
	}
	if h, s, ok := sourceSpec("cifs", "//nas2/Filme/Serien"); !ok || h != "nas2" || s != "Filme/Serien" {
		t.Fatal(h, s)
	}
	if h, s, ok := sourceSpec("nfs", "192.168.178.30:/volume1/Filme"); !ok || h != "192.168.178.30" || s != "/volume1/Filme" {
		t.Fatal(h, s)
	}
	if real, dp, sh, ok := netMountPoint("/volume1/video", "Wohnzimmer PC"); !ok || real != "/volume1/video/Wohnzimmer PC" || dp != "/video/Wohnzimmer PC" || sh != "video" {
		t.Fatal(real, dp, sh)
	}
	if _, _, _, ok := netMountPoint("/volume1", "x"); ok {
		t.Fatal("Volume als Ziel")
	}
}

// mdnsAnswer: Antwort eines Geräts (PTR, SRV, TXT, A) mit Namenskomprimierung.
func mdnsAnswer(inst, svc, host string, ip net.IP) []byte {
	b := []byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 3}
	name := func(n string) []byte {
		var o []byte
		for _, l := range strings.Split(n, ".") {
			o = append(o, byte(len(l)))
			o = append(o, l...)
		}
		return append(o, 0)
	}
	rr := func(nm []byte, typ uint16, rd []byte) {
		b = append(b, nm...)
		b = binary.BigEndian.AppendUint16(b, typ)
		b = append(b, 0x80, 1, 0, 0, 0x11, 0x94)
		b = binary.BigEndian.AppendUint16(b, uint16(len(rd)))
		b = append(b, rd...)
	}
	svcOff := len(b)
	rr(name(svc), 12, append([]byte{byte(len(inst))}, append([]byte(inst), 0xC0, byte(svcOff))...))
	instName := append([]byte{byte(len(inst))}, append([]byte(inst), 0xC0, byte(svcOff))...)
	rr(instName, 33, append([]byte{0, 0, 0, 0, 1, 0xBD}, name(host)...))
	rr(instName, 16, append([]byte{11}, "model=DS218"...))
	rr(name(host), 1, ip.To4())
	return b
}

func TestMDNSParse(t *testing.T) {
	q := mdnsQuery(0, []string{"_smb._tcp.local"})
	if len(q) != 12+17+4 || q[5] != 1 || q[len(q)-2] != 0x80 {
		t.Fatalf("%x", q)
	}
	rrs, err := parseDNS(mdnsAnswer("Wohnzimmer NAS", "_smb._tcp.local", "nas2.local", net.IPv4(192, 168, 178, 30)))
	if err != nil || len(rrs) != 4 {
		t.Fatal(err, rrs)
	}
	devs := collectDevices(map[string][][]dnsRR{"192.168.178.30": {rrs}}, map[string]bool{})
	if len(devs) != 1 || devs[0].Name != "Wohnzimmer NAS" || devs[0].IP != "192.168.178.30" || devs[0].Host != "nas2.local" || devs[0].Model != "DS218" || devs[0].Proto[0] != "cifs" {
		t.Fatalf("%+v", devs)
	}
	if d := collectDevices(map[string][][]dnsRR{"192.168.178.30": {rrs}}, map[string]bool{"192.168.178.30": true}); len(d) != 0 {
		t.Fatal("eigenes Gerät nicht ausgeblendet")
	}
	if _, err := parseDNS([]byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0xC0, 12}); err == nil {
		t.Fatal("Schleife nicht erkannt")
	}
}

// Gerätesuche über einen Antwortenden auf 127.0.0.1 (statt Multicast).
func TestDiscoverLoopback(t *testing.T) {
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if n > 12 {
				_, _ = pc.WriteToUDP(mdnsAnswer("Keller-PC", "_smb._tcp.local", "keller.local", net.IPv4(192, 168, 178, 40)), from)
			}
		}
	}()
	old := mdnsAddr
	mdnsAddr = pc.LocalAddr().(*net.UDPAddr)
	defer func() { mdnsAddr = old }()
	devs, err := discover(context.Background(), 600*time.Millisecond)
	if err != nil || len(devs) != 1 || devs[0].Name != "Keller-PC" || devs[0].IP != "192.168.178.40" {
		t.Fatalf("%v %+v", err, devs)
	}
}
