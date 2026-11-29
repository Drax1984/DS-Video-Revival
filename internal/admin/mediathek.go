package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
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
		h.S.Mediathek.Refresh()
	}
	mt := h.S.Cfg().Mediathek
	abos := mt.Abos
	if abos == nil {
		abos = []config.MediathekAbo{}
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

func aboIDTaken(abos []config.MediathekAbo, id string) bool {
	for _, a := range abos {
		if a.ID == id {
			return true
		}
	}
	return false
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
