package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
	"dsvideorevival/internal/mediathek"
)

// Mediathek (öffentlich-rechtliche Mediatheken über MediathekViewWeb):
// Einstellungen, Abos, Suche nach Sendungen, Abgleich.

// userLibraries: Bibliotheken für die Weboberfläche (mit Mediathek, wenn erlaubt).
func (h *Handler) userLibraries(sess auth.Session) []config.Library {
	libs := append([]config.Library{}, libsOrEmpty(h.S.Cfg().Libraries)...)
	if h.S.MediathekAllowed(sess) {
		libs = append(libs, config.Library{ID: config.MediathekLibraryID, Title: h.S.Cfg().Mediathek.LibTitle(), Type: "tvshow", IsPublic: true})
	}
	return libs
}

// mediathek: GET Einstellungen, Abos und Stand; POST speichert (ohne „allow“,
// das steht unter Benutzerrechte).
func (h *Handler) mediathek(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in struct {
			Enabled      bool                  `json:"enabled"`
			Title        string                `json:"title"`
			Quality      string                `json:"quality"`
			KeepVersions bool                  `json:"keep_versions"`
			Abos         []config.MediathekAbo `json:"abos"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
			jsonErr(w, http.StatusBadRequest, "ungültige Anfrage")
			return
		}
		c := *h.S.Cfg()
		mt := config.Mediathek{Enabled: in.Enabled, Title: strings.TrimSpace(in.Title), Quality: in.Quality,
			KeepVersions: in.KeepVersions, Allow: c.Mediathek.Allow}
		if mt.Quality == "hd" {
			mt.Quality = ""
		}
		used := map[string]bool{}
		for _, a := range in.Abos {
			a.Topic, a.Name, a.Channel, a.Title = strings.TrimSpace(a.Topic), strings.TrimSpace(a.Name), strings.TrimSpace(a.Channel), strings.TrimSpace(a.Title)
			a.Receiver = ""
			a.ReceiverHost, a.ReceiverUser = strings.TrimSpace(a.ReceiverHost), strings.TrimSpace(a.ReceiverUser)
			if strings.HasPrefix(a.ReceiverPass, "••••") { // unverändert (in der Anzeige verdeckt)
				a.ReceiverPass = oldReceiverPass(c.Mediathek.Abos, a.ID)
			}
			if a.Playlist = strings.TrimSpace(a.Playlist); a.Playlist != "" {
				a.Channel, a.MinMinutes, a.MaxDays = "", 0, 0
				if a.Topic == "" {
					a.Topic = "Senderliste"
				}
			} else {
				a.ReceiverHost, a.ReceiverPort, a.ReceiverUser, a.ReceiverPass = "", 0, "", ""
			}
			if a.ReceiverUser == "" {
				a.ReceiverPass = ""
			}
			if a.Topic == "" {
				continue
			}
			if a.ID == "" || used[a.ID] {
				for n := 1; ; n++ {
					if id := fmt.Sprintf("a%d", n); !used[id] && !aboIDTaken(in.Abos, id) {
						a.ID = id
						break
					}
				}
			}
			used[a.ID] = true
			mt.Abos = append(mt.Abos, a)
		}
		c.Mediathek = mt
		if err := config.Save(h.CfgPath, c); err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
		h.S.SetCfg(c)
		log.Printf("admin: Mediathek %s (%d Abos)", map[bool]string{true: "eingeschaltet", false: "ausgeschaltet"}[mt.Enabled], len(mt.Abos))
		if h.S.Mediathek != nil {
			cleanPlaylists(h.S.Mediathek.ListDir, mt.Abos)
		}
		h.S.Mediathek.Refresh()
	}
	mt := h.S.Cfg().Mediathek
	abos := append([]config.MediathekAbo{}, mt.Abos...)
	for i := range abos { // Passwort nur verdeckt anzeigen
		if abos[i].ReceiverPass != "" {
			abos[i].ReceiverPass = "••••••"
		}
	}
	q := mt.Quality
	if q == "" {
		q = "hd"
	}
	var st any
	if h.S.Mediathek != nil {
		st = h.S.Mediathek.Status()
	}
	writeJSON(w, map[string]any{"enabled": mt.Enabled, "title": mt.LibTitle(), "quality": q, "keep_versions": mt.KeepVersions,
		"abos": abos, "status": st, "available": h.S.Mediathek != nil, "ffmpeg": h.S.HLS != nil && h.S.HLS.FFmpeg != ""})
}

// mediathekReceiverTest: Verbindung zu OpenWebif mit den (noch nicht
// gespeicherten) Angaben eines Abos prüfen. Verdecktes Passwort = das
// gespeicherte.
func (h *Handler) mediathekReceiverTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST")
		return
	}
	if h.S.Mediathek == nil {
		jsonErr(w, http.StatusServiceUnavailable, "Mediathek nicht verfügbar")
		return
	}
	var a config.MediathekAbo
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&a) != nil {
		jsonErr(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	a.ReceiverHost, a.ReceiverUser, a.Receiver = strings.TrimSpace(a.ReceiverHost), strings.TrimSpace(a.ReceiverUser), ""
	if strings.HasPrefix(a.ReceiverPass, "••••") {
		a.ReceiverPass = oldReceiverPass(h.S.Cfg().Mediathek.Abos, a.ID)
	}
	if a.ReceiverUser == "" {
		a.ReceiverPass = ""
	}
	if a.ReceiverPort < 0 || a.ReceiverPort > 65535 || strings.ContainsAny(a.ReceiverHost, "/@? ") {
		writeJSON(w, map[string]any{"ok": false, "error": "Rechner z.B. 192.168.178.20 (ohne http://), Port 1–65535"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	msg, err := h.S.Mediathek.TestReceiver(ctx, a)
	if err != nil {
		log.Printf("admin: Receiver-Test: %v", err)
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": msg})
}

// oldReceiverPass: gespeichertes Passwort des Receivers eines Abos.
func oldReceiverPass(abos []config.MediathekAbo, id string) string {
	for _, a := range abos {
		if a.ID == id && id != "" {
			return a.ReceiverPass
		}
	}
	return ""
}

func aboIDTaken(abos []config.MediathekAbo, id string) bool {
	for _, a := range abos {
		if a.ID == id {
			return true
		}
	}
	return false
}

// mediathekPlaylist: Senderliste (M3U/M3U8) hochladen. Die Datei kommt roh im
// Rumpf; die Antwort nennt den Dateinamen für das Abo und die Zahl der Sender.
// Wirksam wird sie erst, wenn das Abo gespeichert ist.
func (h *Handler) mediathekPlaylist(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, http.StatusMethodNotAllowed, "POST")
		return
	}
	if h.S.Mediathek == nil || h.S.Mediathek.ListDir == "" {
		jsonErr(w, http.StatusServiceUnavailable, "Mediathek nicht verfügbar")
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, mediathek.MaxListBytes+1))
	if err != nil {
		jsonErr(w, http.StatusBadRequest, "Hochladen fehlgeschlagen")
		return
	}
	if len(b) > mediathek.MaxListBytes {
		jsonErr(w, http.StatusRequestEntityTooLarge, "Datei zu groß (höchstens 16 MB)")
		return
	}
	l, err := mediathek.ParseList(b)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	dir := h.S.Mediathek.ListDir
	name := fmt.Sprintf("liste-%d.m3u8", time.Now().UnixNano())
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.MkdirAll(dir, 0o750); err == nil {
		err = os.WriteFile(tmp, b, 0o640)
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp)
		log.Printf("admin: Senderliste speichern: %v", err)
		jsonErr(w, http.StatusInternalServerError, "Senderliste konnte nicht gespeichert werden")
		return
	}
	log.Printf("admin: Senderliste hochgeladen (%d Sender, %d übersprungen, %d über der Grenze)", len(l.Entries), l.Skipped, l.Cut)
	writeJSON(w, map[string]any{"playlist": name, "count": len(l.Entries), "skipped": l.Skipped, "cut": l.Cut, "max": mediathek.MaxListEntries})
}

// cleanPlaylists löscht hochgeladene Senderlisten, die kein Abo mehr nutzt
// (Abo entfernt, Liste ersetzt). Frische Dateien bleiben – sie gehören zu
// einem Abo, das gleich gespeichert wird.
func cleanPlaylists(dir string, abos []config.MediathekAbo) {
	if dir == "" {
		return
	}
	used := map[string]bool{}
	for _, a := range abos {
		used[a.Playlist] = true
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if used[e.Name()] || !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), "liste-") {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// mediathekSearch: Sendungen (Themen) zum Suchbegriff, je Sender.
func (h *Handler) mediathekSearch(w http.ResponseWriter, r *http.Request) {
	if h.S.Mediathek == nil {
		jsonErr(w, http.StatusServiceUnavailable, "Mediathek nicht verfügbar")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	hits, err := h.S.Mediathek.Search(ctx, r.URL.Query().Get("q"))
	if err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"hits": hits})
}

// mediathekRefresh: Abgleich jetzt starten.
func (h *Handler) mediathekRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || h.S.Mediathek == nil {
		jsonErr(w, http.StatusBadRequest, "POST")
		return
	}
	h.S.Mediathek.Refresh()
	writeJSON(w, map[string]any{"ok": true})
}

// mediathekStatus: Kurzstand für die Statusseite (nil = aus).
func (h *Handler) mediathekStatus() any {
	if h.S.Mediathek == nil || !h.S.Cfg().Mediathek.Enabled {
		return nil
	}
	return h.S.Mediathek.Status()
}
