package library

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Netzwerkordner: von DSM eingehängte SMB/NFS-Freigaben (File Station →
// „Remote-Ordner einhängen“ oder der Assistent unter „Medienordner“). Ist das
// andere Gerät aus, ist der Einhängepunkt nur ein leerer Ordner – ohne Schutz
// würde der nächste Scan alle Titel daraus entfernen, samt
// Wiedergabepositionen, Angaben und eigenen Bildern. Deshalb merkt sich die
// Bibliothek jeden Einhängepunkt unter einem Medienordner. Fehlt er später in
// /proc/mounts oder antwortet das Gerät nicht (ein CIFS-/NFS-Mount bleibt oft
// eingehängt, wenn das Gerät ausgeht – Zugriffe hängen dann), wird er nicht
// durchsucht und sein Inhalt bleibt unangetastet („nicht erreichbar“).

// NetMount: bekannter Einhängepunkt.
type NetMount struct {
	Type   string `json:"type"`           // cifs | nfs
	Source string `json:"source"`         // //192.168.178.30/Filme bzw. 192.168.178.30:/export
	Addr   string `json:"addr,omitempty"` // IP-Adresse (Mount-Option addr=)
	Seen   int64  `json:"seen"`           // zuletzt erreichbar gesehen (Unix)
}

// NetFolder: Zustand eines Netzwerkordners für die Weboberfläche.
type NetFolder struct {
	Path    string `json:"path"`
	Type    string `json:"type"`
	Source  string `json:"source"`
	Online  bool   `json:"online"`  // eingehängt und Gerät antwortet
	Mounted bool   `json:"mounted"` // in /proc/mounts
	Seen    int64  `json:"seen,omitempty"`
}

// MountsFile: Liste der Einhängepunkte (Tests: eigene Datei).
var MountsFile = "/proc/mounts"

// NetMounts: aktuell eingehängte Netzwerkfreigaben (Einhängepunkt → Angaben).
func NetMounts() map[string]NetMount {
	out := map[string]NetMount{}
	f, err := os.Open(MountsFile)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		fl := strings.Fields(sc.Text())
		if len(fl) < 3 {
			continue
		}
		typ := ""
		switch fl[2] {
		case "cifs", "smb3", "smbfs":
			typ = "cifs"
		case "nfs", "nfs4":
			typ = "nfs"
		default:
			continue
		}
		m := NetMount{Type: typ, Source: unescapeMount(fl[0])}
		if len(fl) > 3 {
			for _, o := range strings.Split(fl[3], ",") {
				if v, ok := strings.CutPrefix(o, "addr="); ok {
					m.Addr = v
				}
			}
		}
		out[filepath.Clean(unescapeMount(fl[1]))] = m
	}
	return out
}

// NetDial: Gerät erreichbar? (Tests: ersetzbar)
var NetDial = func(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// netReachable: antwortet das Gerät auf dem Dienst-Port (SMB 445/139, NFS
// 2049)? Ohne Adresse und mit unauflösbarem Namen: keine Aussage (true).
func netReachable(m NetMount) bool {
	host := m.Addr
	if host == "" {
		if m.Type == "nfs" {
			host, _, _ = strings.Cut(m.Source, ":")
		} else {
			host, _, _ = strings.Cut(strings.TrimLeft(strings.ReplaceAll(m.Source, `\`, "/"), "/"), "/")
		}
		if host == "" {
			return true
		}
		if net.ParseIP(host) == nil {
			if _, err := net.LookupHost(host); err != nil {
				return true
			}
		}
	}
	ports := []string{"445", "139"}
	if m.Type == "nfs" {
		ports = []string{"2049"}
	}
	key := m.Type + " " + host
	reachMu.Lock()
	if r, ok := reachCache[key]; ok && time.Since(r.at) < reachTTL {
		reachMu.Unlock()
		return r.ok
	}
	reachMu.Unlock()
	ok := false
	for _, p := range ports {
		if NetDial(net.JoinHostPort(host, p)) {
			ok = true
			break
		}
	}
	reachMu.Lock()
	reachCache[key] = reachState{ok, time.Now()}
	reachMu.Unlock()
	return ok
}

// Erreichbarkeit kurz merken: die Statusseite fragt oft, ein ausgeschaltetes
// Gerät kostet je Prüfung bis zu 1,5 s.
type reachState struct {
	ok bool
	at time.Time
}

var (
	reachMu    sync.Mutex
	reachCache = map[string]reachState{}
	reachTTL   = 15 * time.Second
)

// unescapeMount: /proc/mounts schreibt Leerzeichen usw. oktal (\040).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// under: p ist root oder liegt darunter.
func under(p, root string) bool {
	return p == root || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/")
}

// netMountState: bekannte sowie eingehängte und erreichbare Einhängepunkte
// unter den Medienordnern.
func (ix *Index) netMountState(roots []string) (known map[string]NetMount, cur map[string]NetMount) {
	all := NetMounts()
	cur = map[string]NetMount{}
	for p, m := range all {
		for _, r := range roots {
			if under(p, r) {
				if netReachable(m) {
					cur[p] = m
				}
				break
			}
		}
	}
	ix.mu.RLock()
	known = map[string]NetMount{}
	for p, m := range ix.data.NetMounts {
		known[p] = m
	}
	ix.mu.RUnlock()
	for p, m := range all {
		for _, r := range roots {
			if under(p, r) {
				if k, ok := known[p]; !ok || k.Source != m.Source {
					known[p] = m
				}
				break
			}
		}
	}
	return known, cur
}

// rememberNetMountsLocked: eingehängte Netzwerkfreigaben unter den
// Medienordnern merken; Einträge außerhalb der Medienordner vergessen.
func (ix *Index) rememberNetMountsLocked(roots []string, cur map[string]NetMount, now int64) {
	if ix.data.NetMounts == nil {
		ix.data.NetMounts = map[string]NetMount{}
	}
	inRoots := func(p string) bool {
		for _, r := range roots {
			if under(p, r) {
				return true
			}
		}
		return false
	}
	for p, m := range cur {
		if inRoots(p) {
			m.Seen = now
			ix.data.NetMounts[p] = m
		}
	}
	for p := range ix.data.NetMounts {
		if !inRoots(p) {
			delete(ix.data.NetMounts, p)
		}
	}
}

// NetFolders: Netzwerkordner in oder an root (Medienordner), mit Zustand.
func (ix *Index) NetFolders(root string) []NetFolder {
	root = filepath.Clean(root)
	cur := NetMounts()
	seen := map[string]bool{}
	var out []NetFolder
	for p, m := range cur {
		if under(p, root) {
			out = append(out, NetFolder{Path: p, Type: m.Type, Source: m.Source, Online: netReachable(m), Mounted: true})
			seen[p] = true
		}
	}
	ix.mu.RLock()
	for p, m := range ix.data.NetMounts {
		if under(p, root) && !seen[p] {
			out = append(out, NetFolder{Path: p, Type: m.Type, Source: m.Source, Seen: m.Seen})
		}
	}
	ix.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// NoteNetMount: gerade eingehängten Netzwerkordner sofort merken (nicht erst
// beim nächsten Scan).
func (ix *Index) NoteNetMount(p string) {
	p = filepath.Clean(p)
	m, ok := NetMounts()[p]
	if !ok {
		return
	}
	m.Seen = time.Now().Unix()
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.data.NetMounts == nil {
		ix.data.NetMounts = map[string]NetMount{}
	}
	ix.data.NetMounts[p] = m
	ix.dirty = true
	_ = ix.saveLocked()
}

// ForgetNetMount: Einhängepunkt bewusst getrennt (Weboberfläche) – kein
// Schutz mehr; sein Inhalt verschwindet beim nächsten Scan, sofern der
// Ordner noch eingetragen ist.
func (ix *Index) ForgetNetMount(p string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if _, ok := ix.data.NetMounts[filepath.Clean(p)]; ok {
		delete(ix.data.NetMounts, filepath.Clean(p))
		ix.dirty = true
		_ = ix.saveLocked()
	}
}

func netSince(seen int64) string {
	if seen == 0 {
		return ""
	}
	return time.Unix(seen, 0).Format("02.01.2006 15:04")
}
