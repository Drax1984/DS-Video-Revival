package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/stream"
	"dsvideorevival/internal/vs"
)

const mediaCookie = "dsvr_media"

// setMediaCookie: Bilder/Videos im Browser (img/video-Tags können keine
// Header senden) → HttpOnly-Cookie, nur für GET-Medienpfade gültig.
func setMediaCookie(w http.ResponseWriter, r *http.Request, sid string) {
	if c, err := r.Cookie(mediaCookie); err == nil && c.Value == sid {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: mediaCookie, Value: sid, Path: "/dsvr/media/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
}

// serveMedia: /dsvr/media/img?… (Cookie) und /dsvr/media/raw/<token> (Token).
func (h *Handler) serveMedia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "GET", http.StatusMethodNotAllowed)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/dsvr/media/raw/") {
		tok := strings.TrimPrefix(r.URL.Path, "/dsvr/media/raw/")
		if i := strings.Index(tok, "/"); i >= 0 {
			tok = tok[:i]
		}
		h.mu.Lock()
		p, ok := h.raw[tok]
		h.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		if key, blocked := h.S.Conns().Stream(tok); blocked {
			http.Error(w, "Konto ist auf einem anderen Gerät aktiv", http.StatusForbidden)
			return
		} else if key != "" {
			gone := h.S.Conns().Begin(key, true)
			defer h.S.Conns().End(key, true)
			w = vs.GuardWriter(w, gone)
		}
		stream.ServeRawProgram(w, r, p.path, p.program)
		return
	}
	c, err := r.Cookie(mediaCookie)
	if err != nil {
		http.Error(w, "Nicht angemeldet", http.StatusUnauthorized)
		return
	}
	sess, code := h.S.Auth.Validate(r.Context(), c.Value)
	if code != 0 {
		http.Error(w, "Nicht angemeldet", http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	id, _ := strconv.Atoi(q.Get("id"))
	backdrop := q.Get("type") == "backdrop"
	var path string
	switch q.Get("kind") {
	case "tvshow":
		if sh, ok := h.lib(sess).Show(id); ok {
			path = sh.PosterPath()
			if backdrop {
				path = sh.BackdropPath()
			}
		}
	default:
		if it, ok := h.lib(sess).Item(id); ok {
			path = map[bool]string{true: it.BackdropPath(), false: it.PosterPath()}[backdrop]
		}
	}
	if path == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, path)
}

type rawToken struct {
	path    string
	program int // Sender einer Senderliste: nur dieses Programm (tsfilter.go)
	account string
	key     string // Verbindung (Sitzung)
	created time.Time
}

// ---------- Mediathek (alle angemeldeten Benutzer) ----------

type libEntry struct {
	ID          int      `json:"id"`
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	Year        int      `json:"year,omitempty"`
	Genres      []string `json:"genres,omitempty"`
	Rating      float64  `json:"rating,omitempty"`
	IMDbRating  float64  `json:"imdb_rating,omitempty"`
	MyRating    float64  `json:"my_rating,omitempty"` // eigene Bewertung 1–10
	IMDbID      string   `json:"imdb_id,omitempty"`
	Certificate string   `json:"certificate,omitempty"`
	Runtime     int      `json:"runtime,omitempty"`
	Poster      string   `json:"poster,omitempty"`
	Added       int64    `json:"added"`
	HasMeta     bool     `json:"has_meta"`
	Episodes    int      `json:"episodes,omitempty"`
	Channel     string   `json:"channel,omitempty"`  // TV-Aufnahmen
	Recorded    string   `json:"recorded,omitempty"` // TV-Aufnahmen
	Paths       []string `json:"paths,omitempty"`    // nur für DSM-Administratoren: Datei- bzw. Serienpfade
	// für die Filter (libfilter.go)
	Type   string `json:"type,omitempty"`   // movie | series | single | live
	Orig   bool   `json:"orig,omitempty"`   // Originalton (nicht deutsch)
	Subs   bool   `json:"subs,omitempty"`   // mit Untertiteln
	Height int    `json:"height,omitempty"` // Bildhöhe (größte der Folgen)
}

func metaYear(m *library.Meta, fallback int) int {
	if m != nil && len(m.Released) >= 4 {
		if y, err := strconv.Atoi(m.Released[:4]); err == nil {
			return y
		}
	}
	return fallback
}

func imgURL(kind string, id int, typ string, path string) string {
	if path == "" {
		return ""
	}
	v := ""
	if st, err := os.Stat(path); err == nil {
		v = "&v=" + strconv.FormatInt(st.ModTime().Unix(), 10)
	}
	return "/dsvr/media/img?kind=" + kind + "&id=" + strconv.Itoa(id) + "&type=" + typ + v
}

func entryFromMeta(e *libEntry, m *library.Meta) {
	if m == nil || m.NotFound {
		return
	}
	e.HasMeta = true
	if m.Title != "" {
		e.Title = m.Title
	}
	e.Genres, e.Rating, e.IMDbRating, e.IMDbID, e.Certificate, e.Runtime = m.Genres, m.Rating, m.IMDbRating, m.IMDbID, m.Certificate, m.Runtime
}

func (h *Handler) library(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	mine := h.S.Lib.Ratings(sess.Account)
	kind := q.Get("kind")
	// library: Bibliothek (0 = Standardbibliothek des Typs); fehlt = alle.
	var libID *int
	if v := q.Get("library"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			libID = &n
		}
	}
	var out []libEntry
	dsmAdmin := h.S.Auth.IsAdmin(sess)
	switch kind {
	case "tvshow":
		shows, _ := h.lib(sess).Shows(libID, 0, 0)
		eps, _ := h.lib(sess).Items(library.Query{Kind: "episode", LibraryID: libID})
		count := map[int]int{}
		epPaths := map[int][]string{}
		info, remote := map[int]*filterInfo{}, map[int]bool{}
		dirs := subDirs{}
		for _, e := range eps {
			count[e.ShowID]++
			fi := info[e.ShowID]
			if fi == nil {
				fi = &filterInfo{}
				info[e.ShowID] = fi
			}
			for _, f := range h.S.Lib.Files(e) {
				if dsmAdmin {
					epPaths[e.ShowID] = append(epPaths[e.ShowID], f.Path)
				}
				fi.add(f, e.Title, dirs)
				remote[e.ShowID] = remote[e.ShowID] || f.IsRemote()
			}
		}
		for _, sh := range shows {
			e := libEntry{ID: sh.ID, Kind: "tvshow", Title: sh.Title, Added: sh.AddedAt, Episodes: count[sh.ID], Year: metaYear(sh.Info(), 0)}
			entryFromMeta(&e, sh.Info())
			e.Title = sh.DisplayTitle()
			e.Poster = imgURL("tvshow", sh.ID, "poster", sh.PosterPath())
			e.MyRating = mine[ratingKey("tvshow", sh.ID)]
			e.Paths = showDirs(epPaths[sh.ID])
			fi := info[sh.ID]
			if fi == nil {
				fi = &filterInfo{}
			}
			fi.apply(&e)
			e.Type = showType(*fi, sh, remote[sh.ID])
			out = append(out, e)
		}
	default:
		if kind == "" {
			kind = "movie"
		}
		items, _ := h.lib(sess).Items(library.Query{Kind: kind, LibraryID: libID})
		dirs := subDirs{}
		for _, it := range items {
			e := libEntry{ID: it.ID, Kind: it.Kind, Title: it.Title, Year: metaYear(it.Info(), it.Year), Added: it.AddedAt,
				Channel: it.Channel, Recorded: it.Recorded}
			entryFromMeta(&e, it.Info())
			e.Title = it.DisplayTitle()
			e.Poster = imgURL(it.Kind, it.ID, "poster", it.PosterPath())
			e.MyRating = mine[ratingKey(it.Kind, it.ID)]
			var fi filterInfo
			for _, f := range h.S.Lib.Files(it) {
				if dsmAdmin && !f.IsRemote() {
					e.Paths = append(e.Paths, f.Path)
				}
				fi.add(f, it.Title, dirs)
			}
			fi.apply(&e)
			if it.Kind == "movie" {
				e.Type = "movie"
			}
			out = append(out, e)
		}
	}
	if needle := strings.ToLower(strings.TrimSpace(q.Get("q"))); needle != "" {
		f := out[:0]
		for _, e := range out {
			if strings.Contains(strings.ToLower(e.Title+" "+strings.Join(e.Genres, " ")), needle) {
				f = append(f, e)
			}
		}
		out = f
	}
	switch q.Get("sort") {
	case "added":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Added > out[j].Added })
	case "year":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Year > out[j].Year })
	case "rating":
		sort.SliceStable(out, func(i, j int) bool { return bestRating(out[i]) > bestRating(out[j]) })
	case "my_rating":
		sort.SliceStable(out, func(i, j int) bool { return out[i].MyRating > out[j].MyRating })
	default:
		sort.SliceStable(out, func(i, j int) bool {
			return strings.ToLower(library.SortTitle(out[i].Title)) < strings.ToLower(library.SortTitle(out[j].Title))
		})
	}
	if out == nil {
		out = []libEntry{}
	}
	writeJSON(w, out)
}

// lib: Sicht des Benutzers (Freigaben, Jugendschutz).
func (h *Handler) lib(sess auth.Session) *library.View { return h.S.Lib.For(h.S.AccessFor(sess)) }

func ratingKey(kind string, id int) string { return kind + ":" + strconv.Itoa(id) }

// rate: eigene Bewertung (1–10, halbe Punkte; 0 = entfernen) pro Benutzer.
func (h *Handler) rate(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Kind   string  `json:"kind"`
		ID     int     `json:"id"`
		Rating float64 `json:"rating"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch req.Kind {
	case "tvshow":
		if _, ok := h.lib(sess).Show(req.ID); !ok {
			http.NotFound(w, r)
			return
		}
	case "movie", "episode", "home_video":
		if _, ok := h.lib(sess).Item(req.ID); !ok {
			http.NotFound(w, r)
			return
		}
	default:
		http.Error(w, "kind", http.StatusBadRequest)
		return
	}
	v := math.Round(req.Rating*2) / 2
	if v < 0 || v > 10 {
		http.Error(w, "Bewertung 0–10", http.StatusBadRequest)
		return
	}
	if err := h.S.Lib.SetRating(sess.Account, ratingKey(req.Kind, req.ID), v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "my_rating": v})
}

func bestRating(e libEntry) float64 {
	if e.IMDbRating > 0 {
		return e.IMDbRating
	}
	return e.Rating
}

type fileInfo struct {
	ID       int             `json:"id"`
	Name     string          `json:"name"`
	Size     int64           `json:"size"`
	Probe    *library.Probe  `json:"probe,omitempty"`
	Position int             `json:"position"`
	Plan     stream.Decision `json:"plan"`
	// Mediathek-Sendung: Sender und Seite in der Mediathek
	Channel string `json:"channel,omitempty"`
	Website string `json:"website,omitempty"`
}

// remoteItem: Folge aus der Mediathek (keine Datei auf der NAS)?
func (h *Handler) remoteItem(it library.Item) bool {
	fs := h.S.Lib.Files(it)
	return len(fs) > 0 && fs[0].IsRemote()
}

func (h *Handler) fileInfos(it library.Item, account string, caps stream.Caps) []fileInfo {
	var out []fileInfo
	for _, f := range h.S.Lib.Files(it) {
		// Mediathek: erst beim Abspielen analysieren (Netz, viele Folgen)
		if f.Probe.NeedsProbe(h.S.FFprobe) && h.S.FFprobe != "" && !f.IsRemote() {
			f.Probe = library.ProbeFile(h.S.FFprobe, f)
			h.S.Lib.SetProbe(f.ID, f.Probe)
		}
		ws, _ := h.S.Lib.Watch(account, f.ID)
		fi := fileInfo{ID: f.ID, Name: library.FileName(it, f), Size: f.Size, Probe: f.Probe, Position: ws.Position,
			Plan: h.webPlan(f, caps)}
		if f.Remote != nil {
			fi.Channel, fi.Website = f.Remote.Channel, f.Remote.Website
		}
		out = append(out, fi)
	}
	return out
}

// webPlan: Wiedergabeplan für die Weboberfläche – mit den Einstellungen
// „Umwandlung“ (aus bzw. Datei kleiner als die Mindestgröße: Original).
func (h *Handler) webPlan(f library.File, caps stream.Caps) stream.Decision {
	d := stream.Decide(f.Probe, f.Source(), caps)
	c := h.S.Cfg()
	if d.Mode != stream.ModeDirect && !f.IsRemote() && !vs.LiveListEntry(f) && !c.TranscodeFile(config.ClientWeb, f.Size) {
		d = stream.Decision{Mode: stream.ModeDirect, CopyVideo: true, CopyAudio: true, Client: caps.Name, Reason: c.TranscodeWhy(config.ClientWeb)}
	}
	return d
}

// liveView: laufende Sendung eines Livesenders für die Weboberfläche.
type liveView struct {
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"`
	Text      string `json:"text,omitempty"`
	Start     int64  `json:"start"`
	End       int64  `json:"end"`
	NextTitle string `json:"next_title,omitempty"`
	NextStart int64  `json:"next_start,omitempty"`
	Source    string `json:"source,omitempty"`
}

func (h *Handler) liveView(itemID int) *liveView {
	n, ok := h.S.Lib.LiveNow(itemID)
	if !ok || n.Title == "" {
		return nil
	}
	return &liveView{Title: n.Title, Subtitle: n.Subtitle, Text: n.Text, Start: n.Start, End: n.End, NextTitle: n.NextTitle, NextStart: n.NextStart, Source: n.Source}
}

func clientCaps(r *http.Request) stream.Caps {
	if r.URL.Query().Get("client") == "apple" {
		return stream.CapsApple
	}
	return stream.CapsBrowser
}

func (h *Handler) item(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	id, _ := strconv.Atoi(q.Get("id"))
	caps := clientCaps(r)
	if q.Get("kind") == "tvshow" {
		sh, ok := h.lib(sess).Show(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		newest := sh.LibraryID == config.MediathekLibraryID // Mediathek: neueste Staffel oben, Folgen ab 1
		q := library.Query{Kind: "episode", ShowID: id}
		if newest {
			q.SortBy = "season_desc"
		}
		eps, _ := h.lib(sess).Items(q)
		isList := len(eps) > 0 && h.S.Lib.NoNumber(eps[0]) // Senderliste, Livestream: Sender statt Folgen
		type ep struct {
			ID       int        `json:"id"`
			Season   int        `json:"season"`
			Episode  int        `json:"episode"`
			Title    string     `json:"title"`
			Summary  string     `json:"summary,omitempty"`
			Released string     `json:"released,omitempty"`
			Still    string     `json:"still,omitempty"`
			Files    []fileInfo `json:"files"`
			// Reihenfolge von Hand (TV-Mediathek): verschiebbar, Platz festgelegt
			Orderable bool `json:"orderable,omitempty"`
			Pinned    bool `json:"pinned,omitempty"`
			// Livesender: laufende Sendung (Programm von ARD/ZDF bzw. Receiver)
			Live *liveView `json:"live,omitempty"`
		}
		var list []ep
		orderable := false
		for _, e := range eps {
			x := ep{ID: e.ID, Season: e.Season, Episode: e.Episode, Title: e.EpisodeTitle(), Files: h.fileInfos(e, sess.Account, caps),
				Orderable: newest && !isList && h.S.Lib.Orderable(e.ID), Pinned: e.Pin != nil, Live: h.liveView(e.ID)}
			orderable = orderable || x.Orderable
			if m := e.Info(); m != nil && !m.NotFound { // mit Angaben von Hand
				x.Summary, x.Released = m.Summary, m.Released
				x.Still = imgURL("episode", e.ID, "backdrop", m.Backdrop)
			}
			list = append(list, x)
		}
		p, bd := sh.PosterPath(), sh.BackdropPath()
		fsk, fskManual := h.S.Lib.EffectiveFSK("tvshow", sh.ID)
		writeJSON(w, map[string]any{"id": sh.ID, "kind": "tvshow", "title": sh.DisplayTitle(), "custom_title": sh.CustomTitle, "custom_poster": sh.CustomPoster != "", "custom_backdrop": sh.CustomBackdrop != "", "meta": sh.Info(), "fsk": fsk, "fsk_manual": fskManual,
			"auto": sh.AutoInfo(), "edit": sh.Edit,
			"my_rating": h.S.Lib.Ratings(sess.Account)[ratingKey("tvshow", sh.ID)],
			"poster":    imgURL("tvshow", sh.ID, "poster", p), "backdrop": imgURL("tvshow", sh.ID, "backdrop", bd), "episodes": list, "newest_first": newest, "list": isList,
			"orderable": orderable, "pinned": orderable && h.S.Lib.HasPins(sh.ID)})
		return
	}
	it, ok := h.lib(sess).Item(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	fsk, fskManual := h.S.Lib.EffectiveFSK(it.Kind, it.ID)
	title, show := it.DisplayTitle(), ""
	if it.Kind == "episode" {
		title = it.EpisodeTitle()
		if sh, ok := h.S.Lib.Show(it.ShowID); ok {
			show = sh.DisplayTitle()
		}
	}
	writeJSON(w, map[string]any{"id": it.ID, "kind": it.Kind, "title": title, "show": show, "season": it.Season, "episode": it.Episode, "custom_title": it.CustomTitle, "custom_poster": it.CustomPoster != "", "custom_backdrop": it.CustomBackdrop != "", "year": metaYear(it.Info(), it.Year),
		"channel": it.Channel, "recorded": it.Recorded, "meta": it.Info(), "fsk": fsk, "fsk_manual": fskManual, "auto": it.AutoInfo(), "edit": it.Edit,
		"show_id": it.ShowID, "orderable": it.Kind == "episode" && h.S.Lib.Orderable(it.ID), "pinned": it.Pin != nil, "live": h.liveView(it.ID),
		"deletable": h.S.IsAppAdmin(sess) && it.Kind != "tvshow" && len(it.FileIDs) > 0 && !h.remoteItem(it), "recycle": recycleAvailable(h.firstFilePath(it)),
		"my_rating": h.S.Lib.Ratings(sess.Account)[ratingKey(it.Kind, it.ID)],
		"poster":    imgURL(it.Kind, it.ID, "poster", it.PosterPath()), "backdrop": imgURL(it.Kind, it.ID, "backdrop", it.BackdropPath()),
		"files": h.fileInfos(it, sess.Account, caps)})
}

// play startet die Wiedergabe im Browser: direkt (Range) oder HLS (FFmpeg).
func (h *Handler) play(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if r.Method == http.MethodDelete {
		tok := r.URL.Query().Get("token")
		h.mu.Lock()
		delete(h.raw, tok)
		h.mu.Unlock()
		if h.S.HLS != nil {
			if j, ok := h.S.HLS.Get(tok); ok && j.Account == sess.Account {
				h.S.HLS.Stop(tok)
			}
		}
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	var req struct {
		FileID int     `json:"file_id"`
		Client string  `json:"client"`
		Start  float64 `json:"start"`
		// "transcode" erzwingt H.264 (Knopf „Umwandeln“), "direct" die
		// Originaldatei (anderer Player: VLC, Infuse, IINA …)
		Force string `json:"force"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f, ok := h.lib(sess).File(req.FileID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	caps := stream.CapsBrowser
	if req.Client == "apple" {
		caps = stream.CapsApple
	}
	if vs.LiveListEntry(f) && req.Force == "direct" { // anderer Player (VLC …): Original-Strom direkt
		tok := stream.NewStreamID()
		h.mu.Lock()
		h.raw[tok] = rawToken{path: f.Source(), program: f.LiveProgram(), account: sess.Account, key: sess.Key, created: time.Now()}
		h.mu.Unlock()
		h.S.Conns().Play(sess.Key, tok, h.playTitle(sess, f))
		writeJSON(w, map[string]any{"mode": stream.ModeDirect, "reason": "Senderliste, unverändert durchgereicht", "token": tok,
			"url": "/dsvr/media/raw/" + tok + "/live.ts"})
		return
	}
	if vs.LiveListEntry(f) { // Senderliste ohne HLS (z.B. Sat-Receiver): Live-HLS
		if h.S.HLS == nil {
			http.Error(w, stream.ErrNoFFmpeg.Error(), http.StatusServiceUnavailable)
			return
		}
		p := f.Probe
		d := stream.LiveDecision(p, caps)
		d.Program = f.LiveProgram()
		j, err := h.S.HLS.StartLive(sess.Account, f.Source(), d, stream.LiveAudio(p, -1))
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		h.S.Conns().Play(sess.Key, j.ID, h.playTitle(sess, f))
		writeJSON(w, map[string]any{"mode": d.Mode, "reason": d.Reason, "token": j.ID, "url": vs.HLSPrefix(r, j.ID) + "index.m3u8", "offset": 0})
		return
	}
	if f.Probe.NeedsProbe(h.S.FFprobe) {
		f.Probe = library.ProbeFile(h.S.FFprobe, f)
		h.S.Lib.SetProbe(f.ID, f.Probe)
	}
	d := h.webPlan(f, caps)
	canTC := h.S.Cfg().TranscodeOn(config.ClientWeb) && h.S.HLS != nil && h.S.HLS.FFmpeg != ""
	switch req.Force {
	case "transcode":
		if !h.S.Cfg().TranscodeOn(config.ClientWeb) {
			jsonErr(w, http.StatusConflict, "Umwandlung für die Weboberfläche ist ausgeschaltet (Einstellungen).")
			return
		}
		d = stream.Decision{Mode: stream.ModeTranscode, Reason: "manuell erzwungen"}
	case "direct":
		d = stream.Decision{Mode: stream.ModeDirect, Reason: "anderer Player – Originaldatei"}
	}
	name := filepath.Base(f.Path)
	if stream.IsRemoteHLS(f.Source()) { // Livestream: HLS des Senders (hls.js/nativ)
		d, name = stream.Decision{Mode: stream.ModeDirect, Reason: "HLS des Senders"}, "sender.m3u8"
	}
	if d.Mode == stream.ModeDirect {
		tok := stream.NewStreamID()
		h.mu.Lock()
		h.raw[tok] = rawToken{path: f.Source(), account: sess.Account, key: sess.Key, created: time.Now()}
		h.mu.Unlock()
		h.S.Conns().Play(sess.Key, tok, h.playTitle(sess, f))
		writeJSON(w, map[string]any{"mode": d.Mode, "reason": d.Reason, "token": tok,
			"url": "/dsvr/media/raw/" + tok + "/" + name, "start": req.Start, "can_transcode": canTC && !f.IsRemote()})
		return
	}
	if h.S.HLS == nil {
		http.Error(w, stream.ErrNoFFmpeg.Error(), http.StatusServiceUnavailable)
		return
	}
	if f.Probe != nil && f.Probe.Duration > 0 {
		d.Duration = f.Probe.Duration
	}
	j, err := h.S.HLS.Start(sess.Account, f.Source(), d, req.Start, 0)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	h.S.Conns().Play(sess.Key, j.ID, h.playTitle(sess, f))
	// Über die DSM-Adresse (…/dsvr/) kommen nur /webapi/_dsvr/… und /dsvr/…
	// beim Paket an – die Liste dann unter /webapi/_dsvr/hls/.
	u := vs.HLSPrefix(r, j.ID) + "index.m3u8"
	if j.VOD { // ganze Laufzeit in der Liste: Player springt selbst zur Startstelle
		writeJSON(w, map[string]any{"mode": d.Mode, "reason": d.Reason, "token": j.ID, "url": u, "offset": 0, "seek": req.Start})
		return
	}
	writeJSON(w, map[string]any{"mode": d.Mode, "reason": d.Reason, "token": j.ID, "url": u, "offset": req.Start})
}

// playTitle: Anzeigename für die Verbindungsliste.
func (h *Handler) playTitle(sess auth.Session, f library.File) string {
	if it, ok := h.lib(sess).Item(f.ItemID); ok {
		if f.IsRemote() {
			return library.RemoteTitle(it)
		}
		if it.Kind == "episode" {
			return fmt.Sprintf("%s S%02dE%02d", it.Show, it.Season, it.Episode)
		}
		return it.DisplayTitle()
	}
	return filepath.Base(f.Path)
}

func (h *Handler) progress(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var req struct {
		FileID   int `json:"file_id"`
		Position int `json:"position"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	_ = h.S.Lib.SetWatch(sess.Account, req.FileID, req.Position)
	writeJSON(w, map[string]any{"ok": true})
}

func (h *Handler) gcRaw() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, v := range h.raw {
		if time.Since(v.created) > 12*time.Hour {
			delete(h.raw, k)
		}
	}
}

// ---------- Metadaten (Admin) ----------

func (h *Handler) metaAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // refresh | assign
		Kind   string `json:"kind"`
		ID     int    `json:"id"`
		Ref    string `json:"ref"`     // tt…, Q… oder TMDb-Nummer
		TMDbID int    `json:"tmdb_id"` // ältere Oberfläche
	}
	if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	switch req.Action {
	case "refresh":
		h.S.Lib.ClearMeta(req.ID)
		h.S.Meta.Trigger()
		writeJSON(w, map[string]any{"ok": true, "message": "Metadaten werden neu geladen"})
	case "assign":
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		ref := strings.TrimSpace(req.Ref)
		if ref == "" && req.TMDbID > 0 {
			ref = strconv.Itoa(req.TMDbID)
		}
		m, err := h.S.Meta.Assign(ctx, req.Kind, req.ID, ref)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "title": m.Title})
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
	}
}
