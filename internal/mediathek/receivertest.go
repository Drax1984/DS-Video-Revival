package mediathek

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/stream"
)

// TestReceiver prüft die Verbindung zu OpenWebif mit den Angaben eines Abos
// (Weboberfläche: „Verbindung testen“) – /api/statusinfo, danach das
// Programm des ersten Receiver-Senders der Senderliste. Ohne Rechner gilt
// der Rechner aus den Stream-Adressen der Liste.
func (m *Manager) TestReceiver(ctx context.Context, a config.MediathekAbo) (string, error) {
	var name, ref, sample string
	if m.ListDir != "" && a.Playlist != "" {
		if b, err := os.ReadFile(filepath.Join(m.ListDir, filepath.Base(a.Playlist))); err == nil {
			if l, err := ParseList(b); err == nil {
				for _, e := range l.Entries {
					if _, r := epgReceiver(e.URL, "x"); r != "" {
						name, ref, sample = e.Name, r, e.URL
						break
					}
				}
			}
		}
	}
	var base string
	switch {
	case sample != "":
		base = receiverBase(a, sample)
	case strings.TrimSpace(a.ReceiverHost) != "":
		base = a.ReceiverBase("")
	default:
		return "", errors.New("Rechner angeben – die Senderliste enthält keine Sender vom Receiver (Adressen wie http://receiver:8001/1:0:19:…)")
	}
	shown := hostOf(base) // ohne Anmeldung
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, code, err := m.apiGet(ctx, base+"/api/statusinfo", nil, true)
	if err != nil {
		return "", receiverError(shown, code, b, err)
	}
	var st map[string]any
	if json.Unmarshal(b, &st) != nil || st["inStandby"] == nil && st["volume"] == nil {
		return "", fmt.Errorf("%s antwortet, aber nicht wie OpenWebif – Port prüfen", shown)
	}
	msg := fmt.Sprintf("Verbunden mit OpenWebif auf %s.", shown)
	if ref == "" {
		return msg, nil
	}
	switch r := m.receiverNow(ctx, base, ref); {
	case r.err != nil:
		msg += " Programm nicht abrufbar: " + stream.HideCredentials(r.err.Error())
	case r.now.Title == "":
		msg += fmt.Sprintf(" Für „%s“ hat der Receiver gerade kein Programm (EPG noch nicht geladen?).", name)
	default:
		msg += fmt.Sprintf(" Jetzt auf „%s“: %s", name, r.now.Title)
	}
	return msg, nil
}

// receiverError: verständliche Meldung zu einem Fehler beim Abruf (body:
// Antwort, falls vorhanden).
func receiverError(host string, code int, body []byte, err error) error {
	if code == http.StatusBadRequest && strings.Contains(strings.ToUpper(string(body)), "HTTPS") {
		code, err = 0, errors.New("malformed HTTP response") // „HTTP request to an HTTPS server“
	}
	switch code {
	case http.StatusUnauthorized:
		return fmt.Errorf("Anmeldung bei %s abgelehnt – Benutzer und Passwort prüfen (Anmeldung am Receiver, meist „root“)", host)
	case http.StatusForbidden:
		return fmt.Errorf("%s verweigert den Zugriff – Benutzer und Passwort angeben (OpenWebif lässt ohne Anmeldung nur Geräte aus dem eigenen Netz zu)", host)
	case http.StatusNotFound:
		return fmt.Errorf("%s antwortet, aber nicht wie OpenWebif – Port prüfen", host)
	}
	if code > 0 {
		return fmt.Errorf("%s: HTTP %d", host, code)
	}
	s := err.Error()
	var ue *url.Error
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%s: Verbindung abgelehnt – läuft OpenWebif auf diesem Port? (Standard 80)", host)
	case strings.Contains(s, "malformed HTTP response"):
		return fmt.Errorf("%s spricht HTTPS – bitte den HTTP-Port von OpenWebif angeben (Standard 80)", host)
	case strings.Contains(s, "no such host"):
		return fmt.Errorf("Rechner %s unbekannt – Adresse prüfen", host)
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ue) && ue.Timeout():
		return fmt.Errorf("%s antwortet nicht – Rechner und Port prüfen (Receiver an?)", host)
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		return fmt.Errorf("%s nicht erreichbar – Rechner prüfen (Receiver an?)", host)
	}
	if errors.As(err, &ue) {
		s = ue.Err.Error()
	}
	return fmt.Errorf("%s nicht erreichbar: %s", host, stream.HideCredentials(s))
}
