// Package vsimport übernimmt Wiedergabepositionen aus einer Datenbank der
// früheren Video Station (PostgreSQL-Datenbank „video_metadata“ in DSM).
// Grundlage ist ein Export mit pg_dump (Textformat, COPY-Blöcke) samt den
// DSM-Benutzern (Name:UID aus /etc/passwd) als Kommentarzeilen.
//
// Belegt (öffentliche Beispiele): Tabelle video_file mit id, path,
// mapper_id; mapper mit id, type; watch_status mit uid (Linux-UID des
// DSM-Benutzers) und video_file_id. Die Spalte der Position ist nicht
// belegt – sie wird über ihren Namen gesucht und vor der Übernahme angezeigt.
package vsimport

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Table: Spalten und Zeilen eines COPY-Blocks (nil = NULL).
type Table struct {
	Cols []string
	Rows [][]*string
}

// Col: Index einer Spalte (−1 = fehlt).
func (t *Table) Col(name string) int {
	for i, c := range t.Cols {
		if strings.EqualFold(c, name) {
			return i
		}
	}
	return -1
}

// Dump: gelesene Tabellen und Benutzer.
type Dump struct {
	Tables map[string]*Table
	Users  map[int]string // UID → DSM-Benutzername
}

var (
	copyRe = regexp.MustCompile(`^COPY\s+(?:"?[A-Za-z0-9_]+"?\.)?"?([A-Za-z0-9_]+)"?\s*\(([^)]*)\)\s+FROM\s+stdin;`)
	userRe = regexp.MustCompile(`^--\s*dsvr-user\s+(.+):(\d+)\s*$`)
)

// maxRows: Schutz vor riesigen Dateien (je Tabelle).
const maxRows = 2_000_000

// Parse liest einen pg_dump-Export (nur die benötigten Tabellen werden behalten).
func Parse(r io.Reader, want map[string]bool) (*Dump, error) {
	d := &Dump{Tables: map[string]*Table{}, Users: map[int]string{}}
	br := bufio.NewReaderSize(r, 1<<20)
	var cur *Table
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case cur != nil:
				if line == `\.` {
					cur = nil
					break
				}
				if len(cur.Rows) >= maxRows {
					return nil, errors.New("Exportdatei zu groß")
				}
				cur.Rows = append(cur.Rows, splitCopy(line, len(cur.Cols)))
			case strings.HasPrefix(line, "--"):
				if m := userRe.FindStringSubmatch(line); m != nil {
					if uid, err := strconv.Atoi(m[2]); err == nil {
						d.Users[uid] = strings.TrimSpace(m[1])
					}
				}
			case strings.HasPrefix(line, "COPY "):
				if m := copyRe.FindStringSubmatch(line); m != nil {
					name := strings.ToLower(m[1])
					t := &Table{}
					for _, c := range strings.Split(m[2], ",") {
						t.Cols = append(t.Cols, strings.Trim(strings.TrimSpace(c), `"`))
					}
					if want == nil || want[name] {
						d.Tables[name] = t
						cur = t
					} else {
						cur = &Table{Cols: t.Cols} // überspringen
					}
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return d, nil
}

// splitCopy: eine Zeile im COPY-Textformat (Tabulator-getrennt, \N = NULL,
// Rückstrich-Escapes wie \t \n \\ und oktale Bytes).
func splitCopy(line string, n int) []*string {
	parts := strings.Split(line, "\t")
	out := make([]*string, 0, n)
	for _, p := range parts {
		if p == `\N` {
			out = append(out, nil)
			continue
		}
		v := unescape(p)
		out = append(out, &v)
	}
	for len(out) < n {
		out = append(out, nil)
	}
	return out
}

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b = append(b, c)
			continue
		}
		i++
		switch e := s[i]; e {
		case 'b':
			b = append(b, '\b')
		case 'f':
			b = append(b, '\f')
		case 'n':
			b = append(b, '\n')
		case 'r':
			b = append(b, '\r')
		case 't':
			b = append(b, '\t')
		case 'v':
			b = append(b, '\v')
		case 'x':
			j := i + 1
			for j < len(s) && j < i+3 && isHex(s[j]) {
				j++
			}
			if v, err := strconv.ParseUint(s[i+1:j], 16, 8); err == nil && j > i+1 {
				b = append(b, byte(v))
				i = j - 1
			} else {
				b = append(b, 'x')
			}
		default:
			if e >= '0' && e <= '7' {
				j := i
				for j < len(s) && j < i+3 && s[j] >= '0' && s[j] <= '7' {
					j++
				}
				v, _ := strconv.ParseUint(s[i:j], 8, 8)
				b = append(b, byte(v))
				i = j - 1
			} else {
				b = append(b, e)
			}
		}
	}
	return string(b)
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
