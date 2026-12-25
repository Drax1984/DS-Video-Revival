package admin

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"sort"
	"strings"
	"time"
)

// Gerätesuche für „Netzwerkordner hinzufügen“: Bonjour/mDNS (RFC 6762/6763).
// Eine Anfrage nach _smb._tcp.local und _nfs._tcp.local geht per Multicast an
// 224.0.0.251:5353, von einem gewöhnlichen UDP-Port aus („legacy unicast“,
// RFC 6762 §6.7): die Geräte antworten direkt an diesen Port. So braucht es
// weder Port 5353 (belegt durch DSMs eigenen Bonjour-Dienst) noch Rechte.

type netDevice struct {
	Name  string   `json:"name"`            // angezeigter Name, z.B. „DS218“
	Host  string   `json:"host,omitempty"`  // z.B. ds218.local
	IP    string   `json:"ip"`              // IPv4
	Proto []string `json:"proto"`           // cifs, nfs
	Model string   `json:"model,omitempty"` // TXT „model“ (falls angegeben)
}

var mdnsServices = []struct{ name, proto string }{
	{"_smb._tcp.local", "cifs"},
	{"_nfs._tcp.local", "nfs"},
}

// mdnsQuery: DNS-Anfrage (PTR, Klasse IN mit „unicast response“-Bit).
func mdnsQuery(id uint16, names []string) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint16(b[0:], id)
	binary.BigEndian.PutUint16(b[4:], uint16(len(names)))
	for _, n := range names {
		for _, l := range strings.Split(strings.Trim(n, "."), ".") {
			b = append(b, byte(len(l)))
			b = append(b, l...)
		}
		b = append(b, 0, 0, 12, 0x80, 1) // Ende, Typ PTR, Klasse IN | QU
	}
	return b
}

type dnsRR struct {
	name, target string // PTR/SRV: Ziel; A: leer
	typ          uint16
	ip           net.IP
	txt          []string
}

var errDNS = errors.New("ungültige DNS-Antwort")

// readName: Name ab off lesen (mit Komprimierung); liefert Name und Ende.
func readName(m []byte, off int) (string, int, error) {
	var labels []string
	end, jumps := -1, 0
	for {
		if off >= len(m) {
			return "", 0, errDNS
		}
		l := int(m[off])
		switch {
		case l == 0:
			if end < 0 {
				end = off + 1
			}
			return strings.Join(labels, "."), end, nil
		case l&0xC0 == 0xC0:
			if off+1 >= len(m) || jumps > 20 {
				return "", 0, errDNS
			}
			if end < 0 {
				end = off + 2
			}
			off = int(binary.BigEndian.Uint16(m[off:]) & 0x3FFF)
			jumps++
		default:
			if off+1+l > len(m) {
				return "", 0, errDNS
			}
			labels = append(labels, string(m[off+1:off+1+l]))
			off += 1 + l
		}
	}
}

// parseDNS: alle Einträge (Antworten, Zusatzangaben) einer Antwort.
func parseDNS(m []byte) ([]dnsRR, error) {
	if len(m) < 12 || m[2]&0x80 == 0 { // nur Antworten
		return nil, errDNS
	}
	qd := int(binary.BigEndian.Uint16(m[4:]))
	rrs := int(binary.BigEndian.Uint16(m[6:])) + int(binary.BigEndian.Uint16(m[8:])) + int(binary.BigEndian.Uint16(m[10:]))
	off := 12
	for i := 0; i < qd; i++ {
		_, e, err := readName(m, off)
		if err != nil || e+4 > len(m) {
			return nil, errDNS
		}
		off = e + 4
	}
	var out []dnsRR
	for i := 0; i < rrs; i++ {
		name, e, err := readName(m, off)
		if err != nil || e+10 > len(m) {
			return out, errDNS
		}
		typ := binary.BigEndian.Uint16(m[e:])
		rdl := int(binary.BigEndian.Uint16(m[e+8:]))
		rd := e + 10
		if rd+rdl > len(m) {
			return out, errDNS
		}
		rr := dnsRR{name: strings.ToLower(name), typ: typ}
		switch typ {
		case 12: // PTR
			rr.target, _, _ = readName(m, rd)
		case 33: // SRV: Priorität, Gewicht, Port, Ziel
			if rdl > 6 {
				rr.target, _, _ = readName(m, rd+6)
			}
		case 1: // A
			if rdl == 4 {
				rr.ip = net.IPv4(m[rd], m[rd+1], m[rd+2], m[rd+3])
			}
		case 16: // TXT
			for p := rd; p < rd+rdl; {
				l := int(m[p])
				if p+1+l > rd+rdl {
					break
				}
				rr.txt = append(rr.txt, string(m[p+1:p+1+l]))
				p += 1 + l
			}
		}
		out = append(out, rr)
		off = rd + rdl
	}
	return out, nil
}

// collectDevices: Antworten (je Absender) zu Geräten zusammenfassen.
func collectDevices(answers map[string][][]dnsRR, own map[string]bool) []netDevice {
	byIP := map[string]*netDevice{}
	for src, msgs := range answers {
		var all []dnsRR
		for _, m := range msgs {
			all = append(all, m...)
		}
		hostIP := map[string]net.IP{}
		srv := map[string]string{} // Instanz → Host
		txt := map[string][]string{}
		for _, r := range all {
			switch r.typ {
			case 1:
				hostIP[strings.ToLower(r.name)] = r.ip
			case 33:
				srv[r.name] = strings.ToLower(r.target)
			case 16:
				txt[r.name] = r.txt
			}
		}
		for _, r := range all {
			if r.typ != 12 {
				continue
			}
			proto := ""
			for _, s := range mdnsServices {
				if r.name == s.name {
					proto = s.proto
				}
			}
			if proto == "" || r.target == "" {
				continue
			}
			inst := strings.ToLower(r.target)
			name := r.target
			if i := strings.Index(strings.ToLower(name), "."+strings.TrimSuffix(r.name, ".local")); i > 0 {
				name = name[:i]
			}
			host := srv[inst]
			ip := src
			if a := hostIP[host]; a != nil {
				ip = a.String()
			}
			if own[ip] {
				continue
			}
			d := byIP[ip]
			if d == nil {
				d = &netDevice{Name: name, Host: host, IP: ip}
				byIP[ip] = d
			}
			if !contains(d.Proto, proto) {
				d.Proto = append(d.Proto, proto)
			}
			for _, kv := range txt[inst] {
				if v, ok := strings.CutPrefix(kv, "model="); ok && d.Model == "" {
					d.Model = v
				}
			}
		}
	}
	out := make([]netDevice, 0, len(byIP))
	for _, d := range byIP {
		sort.Strings(d.Proto)
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func ownIPs() map[string]bool {
	own := map[string]bool{}
	if as, err := net.InterfaceAddrs(); err == nil {
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok {
				own[n.IP.String()] = true
			}
		}
	}
	return own
}

// mdnsAddr: Ziel der Anfrage (Tests: eigener Empfänger).
var mdnsAddr = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// discover: Geräte mit SMB-/NFS-Freigaben im Netzwerk suchen (~2,5 s).
func discover(ctx context.Context, wait time.Duration) ([]netDevice, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var names []string
	for _, s := range mdnsServices {
		names = append(names, s.name)
	}
	q := mdnsQuery(0, names)
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	if _, err := conn.WriteToUDP(q, mdnsAddr); err != nil {
		return nil, err
	}
	resend := time.Now().Add(wait / 3)
	answers := map[string][][]dnsRR{}
	buf := make([]byte, 9000)
	for {
		if time.Now().After(resend) {
			_, _ = conn.WriteToUDP(q, mdnsAddr) // zweite Anfrage gegen Paketverlust
			resend = deadline.Add(time.Hour)
		}
		_ = conn.SetReadDeadline(minTime(deadline, resend))
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() && time.Now().Before(deadline) {
				continue
			}
			break
		}
		if rrs, err := parseDNS(buf[:n]); err == nil && len(rrs) > 0 {
			ip := from.IP.String()
			answers[ip] = append(answers[ip], rrs)
		}
	}
	return collectDevices(answers, ownIPs()), nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
