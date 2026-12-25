package stream

import (
	"io"
	"log"
)

// MPEG-TS eines Programms durchreichen: Manche Receiver senden mehrere
// Programme (Dienste) in einem Strom und nennen das gewünschte in der
// Senderliste (#EXTVLCOPT:program=…, z.B. PCTV Broadway). Geht der Strom
// unverändert an einen Player (VLC über die DS-video-App), nimmt der womöglich
// das erste Programm. tsFilter lässt nur Bild, Ton und Untertitel des
// gewünschten Programms durch (laut PMT), dazu eine neu geschriebene PAT mit
// nur diesem Programm (SDT/EIT nennen alle Programme – Player legen daraus
// leere Programme an, daher weg). Nichts wird umgewandelt oder gepuffert.
// Fehlt das Programm in der PAT, geht der Strom unverändert weiter.

const tsPacket = 188

type tsFilter struct {
	r       io.Reader
	program int
	pmtPID  int             // -1 = noch unbekannt
	keep    map[uint16]bool // Bild, Ton, Untertitel, PCR des Programms
	tsid    [2]byte         // transport_stream_id aus der PAT
	ver     byte            // Version der PAT
	patCC   byte            // Zähler der neu geschriebenen PAT
	pats    int             // PATs ohne das Programm
	passAll bool
	in      []byte // gelesen, noch nicht verarbeitet
	out     []byte // verarbeitet, noch nicht abgeholt
	src     string // fürs Protokoll (ohne Zugangsdaten)
}

// NewTSProgramFilter: nur Programm program aus dem Transportstrom r.
func NewTSProgramFilter(r io.Reader, program int, src string) io.Reader {
	return &tsFilter{r: r, program: program, pmtPID: -1, keep: map[uint16]bool{}, src: HideCredentials(src)}
}

func (f *tsFilter) Read(p []byte) (int, error) {
	for len(f.out) == 0 {
		buf := make([]byte, 64*tsPacket)
		n, err := f.r.Read(buf)
		if n > 0 {
			f.in = append(f.in, buf[:n]...)
			f.process()
		}
		if err != nil {
			if len(f.out) == 0 {
				return 0, err
			}
			break
		}
	}
	n := copy(p, f.out)
	f.out = f.out[n:]
	return n, nil
}

// process: vollständige Pakete aus f.in verarbeiten (Sync-Byte 0x47).
func (f *tsFilter) process() {
	in := f.in
	for len(in) >= tsPacket {
		if in[0] != 0x47 { // Gleichlauf verloren: nächstes 0x47 mit Folgepaket
			i := 1
			for ; i < len(in); i++ {
				if in[i] == 0x47 && (i+tsPacket >= len(in) || in[i+tsPacket] == 0x47) {
					break
				}
			}
			in = in[i:]
			continue
		}
		f.packet(in[:tsPacket])
		in = in[tsPacket:]
	}
	f.in = append(f.in[:0], in...)
}

func (f *tsFilter) packet(pk []byte) {
	if f.passAll {
		f.out = append(f.out, pk...)
		return
	}
	pid := uint16(pk[1]&0x1f)<<8 | uint16(pk[2])
	switch {
	case pid == 0:
		f.pat(pk)
	case f.pmtPID >= 0 && pid == uint16(f.pmtPID):
		f.pmt(pk)
	case f.keep[pid], pid == 0x14: // Programm, Uhrzeit (TDT/TOT)
		f.out = append(f.out, pk...)
	}
}

// section: Beginn der Tabelle in einem Paket mit payload_unit_start.
func tsSection(pk []byte) []byte {
	if pk[1]&0x40 == 0 {
		return nil
	}
	off := 4
	if pk[3]&0x20 != 0 { // Anpassungsfeld
		off += 1 + int(pk[4])
	}
	if pk[3]&0x10 == 0 || off >= tsPacket {
		return nil
	}
	off += 1 + int(pk[off]) // pointer_field
	if off+3 > tsPacket {
		return nil
	}
	s := pk[off:]
	l := int(s[1]&0x0f)<<8 | int(s[2])
	if 3+l > len(s) || l < 9 {
		return nil // Tabelle über mehrere Pakete – hier nicht unterstützt
	}
	return s[:3+l]
}

func (f *tsFilter) pat(pk []byte) {
	s := tsSection(pk)
	if s == nil || s[0] != 0x00 {
		return
	}
	found := -1
	for i := 8; i+4 <= len(s)-4; i += 4 {
		if prog := int(s[i])<<8 | int(s[i+1]); prog == f.program {
			found = int(s[i+2]&0x1f)<<8 | int(s[i+3])
		}
	}
	if found < 0 {
		if f.pats++; f.pats >= 3 {
			log.Printf("streaming: Programm %d nicht im Strom von %s – unverändert weitergereicht", f.program, f.src)
			f.passAll = true
			f.out = append(f.out, pk...)
		}
		return
	}
	if found != f.pmtPID {
		f.pmtPID, f.keep = found, map[uint16]bool{}
	}
	f.tsid, f.ver = [2]byte{s[3], s[4]}, s[5]
	f.out = append(f.out, f.ownPAT()...)
}

// ownPAT: PAT mit nur dem gewünschten Programm.
func (f *tsFilter) ownPAT() []byte {
	sec := []byte{0x00, 0xb0, 13, f.tsid[0], f.tsid[1], f.ver | 0xc1, 0, 0,
		byte(f.program >> 8), byte(f.program), 0xe0 | byte(f.pmtPID>>8), byte(f.pmtPID)}
	c := crc32MPEG(sec)
	sec = append(sec, byte(c>>24), byte(c>>16), byte(c>>8), byte(c))
	pk := make([]byte, tsPacket)
	pk[0], pk[1], pk[2], pk[3], pk[4] = 0x47, 0x40, 0x00, 0x10|f.patCC, 0
	f.patCC = (f.patCC + 1) & 0x0f
	n := copy(pk[5:], sec)
	for i := 5 + n; i < tsPacket; i++ {
		pk[i] = 0xff
	}
	return pk
}

func (f *tsFilter) pmt(pk []byte) {
	if pk[1]&0x40 == 0 { // Fortsetzung (lange PMT): weiterreichen
		if len(f.keep) > 0 {
			f.out = append(f.out, pk...)
		}
		return
	}
	s := tsSection(pk)
	if s == nil || s[0] != 0x02 {
		return
	}
	if int(s[3])<<8|int(s[4]) != f.program {
		return // PMT eines anderen Programms auf derselben PID
	}
	keep := map[uint16]bool{uint16(f.pmtPID): true, uint16(s[8]&0x1f)<<8 | uint16(s[9]): true}
	pil := int(s[10]&0x0f)<<8 | int(s[11])
	for i := 12 + pil; i+5 <= len(s)-4; {
		keep[uint16(s[i+1]&0x1f)<<8|uint16(s[i+2])] = true
		i += 5 + (int(s[i+3]&0x0f)<<8 | int(s[i+4]))
	}
	f.keep = keep
	f.out = append(f.out, pk...)
}

// crc32MPEG: CRC-32/MPEG-2 der PSI-Tabellen.
func crc32MPEG(b []byte) uint32 {
	c := uint32(0xffffffff)
	for _, x := range b {
		c ^= uint32(x) << 24
		for i := 0; i < 8; i++ {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
	}
	return c
}
