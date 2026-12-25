package stream

import (
	"bufio"
	"bytes"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// remoteClient: Abruf von Mediathek-Sendungen (ohne Gesamtzeitlimit – Videos
// laufen lange; nur die Antwort muss zügig kommen).
var remoteClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	ResponseHeaderTimeout: 20 * time.Second,
	IdleConnTimeout:       60 * time.Second,
}}

// ServeRemote reicht eine Sendung aus der Mediathek durch (Direktwiedergabe,
// Download) – mit Bereichsanfragen, damit Spulen funktioniert. name: Dateiname
// für den Download (leer = abspielen).
func ServeRemote(w http.ResponseWriter, r *http.Request, src, name string) {
	serveRemote(w, r, src, name, 0)
}

// ServeRemoteProgram wie ServeRemote für Sender einer Senderliste: Ist der
// Strom ein fortlaufender MPEG-TS, geht nur das Programm program weiter
// (#EXTVLCOPT:program=…, tsfilter.go) – sonst unverändert.
func ServeRemoteProgram(w http.ResponseWriter, r *http.Request, src string, program int) {
	serveRemote(w, r, src, "", program)
}

func serveRemote(w http.ResponseWriter, r *http.Request, src, name string, program int) {
	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(r.Context(), method, src, nil)
	if err != nil {
		http.Error(w, "Adresse der Sendung ungültig", http.StatusBadGateway)
		return
	}
	for _, h := range []string{"Range", "If-Range"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	req.Header.Set("User-Agent", "DS-Video-Revival")
	resp, err := remoteClient.Do(req)
	if err != nil {
		http.Error(w, "Mediathek nicht erreichbar", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body := bufio.NewReaderSize(resp.Body, 64<<10)
	var src2 io.Reader = body
	if method == http.MethodGet && name == "" && resp.StatusCode == http.StatusOK {
		// Senderlisten: Adressen ohne „.m3u8“ können trotzdem HLS-Listen sein
		// (dann mit absoluten Adressen weitergeben wie ServeRemoteHLS), oder
		// ein fortlaufender MPEG-TS-Strom ohne passenden Typ.
		head, _ := body.Peek(16)
		if isPlaylist(resp.Header.Get("Content-Type"), head) {
			b, err := io.ReadAll(io.LimitReader(body, 4<<20))
			if err != nil {
				http.Error(w, "Sendung nicht erreichbar", http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			_, _ = w.Write(RewritePlaylist(b, resp.Request.URL))
			return
		}
		if ct := strings.ToLower(resp.Header.Get("Content-Type")); len(head) > 0 && head[0] == 0x47 &&
			(ct == "" || strings.HasPrefix(ct, "application/octet-stream") || strings.HasPrefix(ct, "text/")) {
			resp.Header.Set("Content-Type", "video/mp2t") // MPEG-TS (Sync-Byte 0x47)
		}
		if program > 0 && len(head) > 0 && head[0] == 0x47 && resp.ContentLength <= 0 {
			src2 = NewTSProgramFilter(body, program, src) // fortlaufender Strom: nur dieses Programm
			resp.Header.Del("Accept-Ranges")
		}
	}
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	if name != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.WriteHeader(resp.StatusCode)
	if method != http.MethodGet {
		return
	}
	n, rerr, werr := copyBody(w, src2)
	if werr != nil || rerr == nil || resp.ContentLength <= 0 || n >= resp.ContentLength {
		return // fertig, Player weg oder Länge unbekannt
	}
	// Die Verbindung zum Sender brach ab (Server kappen stockende
	// Verbindungen, wenn der Player gerade nicht liest): ab der erreichten
	// Stelle neu anfragen und lückenlos weiterreichen – der Player merkt nichts.
	start := int64(0)
	if resp.StatusCode == http.StatusPartialContent {
		if s, ok := rangeStart(resp.Header.Get("Content-Range")); ok {
			start = s
		} else {
			return
		}
	} else if resp.StatusCode != http.StatusOK {
		return
	}
	end := start + resp.ContentLength - 1
	validator := resp.Header.Get("ETag")
	if validator == "" {
		validator = resp.Header.Get("Last-Modified")
	}
	for fails := 0; n < resp.ContentLength && fails < 8 && r.Context().Err() == nil; {
		pos := start + n
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, src, nil)
		req.Header.Set("Range", "bytes="+strconv.FormatInt(pos, 10)+"-"+strconv.FormatInt(end, 10))
		if validator != "" {
			req.Header.Set("If-Range", validator)
		}
		req.Header.Set("User-Agent", "DS-Video-Revival")
		resp2, err := remoteClient.Do(req)
		if err != nil {
			fails++
			time.Sleep(time.Duration(fails) * 500 * time.Millisecond)
			continue
		}
		if s, ok := rangeStart(resp2.Header.Get("Content-Range")); resp2.StatusCode != http.StatusPartialContent || !ok || s != pos {
			resp2.Body.Close()
			log.Printf("streaming: Mediathek-Verbindung abgebrochen, Fortsetzen nicht möglich (HTTP %d)", resp2.StatusCode)
			return // Datei geändert oder keine Bereichsanfragen
		}
		m, rerr, werr := copyBody(w, resp2.Body)
		resp2.Body.Close()
		n += m
		if werr != nil {
			return
		}
		if m > 0 {
			fails = 0
		} else if rerr != nil {
			fails++
		}
	}
}

// isPlaylist: Antwort ist eine HLS-Liste (Typ oder „#EXTM3U“ am Anfang)?
func isPlaylist(contentType string, head []byte) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "mpegurl") {
		return true
	}
	return bytes.HasPrefix(bytes.TrimLeft(head, "\ufeff \r\n\t"), []byte("#EXTM3U"))
}

// copyBody kopiert und unterscheidet Lese- (Sender) von Schreibfehlern (Player).
func copyBody(w io.Writer, r io.Reader) (n int64, readErr, writeErr error) {
	buf := make([]byte, 64<<10)
	for {
		k, err := r.Read(buf)
		if k > 0 {
			wk, werr := w.Write(buf[:k])
			n += int64(wk)
			if werr != nil {
				return n, nil, werr
			}
		}
		if err == io.EOF {
			return n, nil, nil
		}
		if err != nil {
			return n, err, nil
		}
	}
}

// rangeStart: Anfang aus „Content-Range: bytes a-b/total“.
func rangeStart(cr string) (int64, bool) {
	cr = strings.TrimSpace(strings.TrimPrefix(cr, "bytes "))
	i := strings.IndexByte(cr, '-')
	if i <= 0 {
		return 0, false
	}
	v, err := strconv.ParseInt(cr[:i], 10, 64)
	return v, err == nil
}
