package mediathek

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
	"dsvideorevival/internal/stream"
)

// Abgleich der Abos: alle 3 Stunden, nach dem Speichern und auf Knopfdruck.
const (
	syncEvery   = 3 * time.Hour
	imagesEvery = 30 * time.Minute
	maxPerAbo   = 500
)

// Manager hält die Abos mit der Bibliothek abgeglichen.
type Manager struct {
	Cfg    func() config.Config
	Lib    *library.Index
	Client *Client

	ImageDir string // Vorschaubilder der Folgen (leer = keine)
	ListDir  string // hochgeladene Senderlisten (M3U/M3U8)
	// Senderlogos nach Namen (iptv-org) für Senderlisten ohne tvg-logo
	LogoAPI       string            // leer = LogoAPIDefault
	TVLogosBase   string            // leer = TVLogosBase
	LogoIndexFile string            // Zwischenspeicher des Index (leer = nur im Speicher)
	logoErr       map[string]string // Abo → letzter Fehler beim Laden der Senderlogos
	logoIdxErr    string            // Senderdatenbank: letzter Fehler beim Laden (unter logoMu)
	logosTried    bool              // Senderlogos seit dem Start schon versucht
	logosNow      bool              // „Jetzt aktualisieren“: fehlende Logos gleich erneut
	logoMu        sync.Mutex
	logoIdx       *logoIndex
	logoTried     time.Time
	showLogoTried map[string]time.Time // Logo zum Namen einer Live-Serie: letzter Fehlversuch
	FFmpeg        func() string        // zum Verkleinern der Bilder (optional)
	// Programm der Livesender (epg.go)
	epgMu     sync.Mutex
	epgNext   map[int]time.Time // Folge → frühester nächster Versuch
	epgErr    map[string]string // Abo → letzter Fehler
	epgDead   map[string]time.Time
	pctvChans map[string]pctvChanList // Broadway: Senderliste je Gerät (epg.go)
	zdfTok    string
	OnChange  func() // neue Folgen/Serien (Plakate suchen)
	// Offizielle Staffel/Folge (zdfinfo.go)
	EpisodeFile   string // Zwischenspeicher (leer = nur im Speicher)
	ZDFGraphQLURL string // leer = zdfGraphQLURL (Tests)
	ZDFTokenURL   string // leer = zdfAppTokenURL (Tests)
	epMu          sync.Mutex
	epCache       map[string]epInfo
	epDirty       bool
	zdfAppTok     string
	zdfAppExp     int64

	mu           sync.Mutex
	status       Status
	trigger      chan struct{}
	imaging      sync.Mutex
	imagePause   time.Duration // zwischen zwei Sendungsseiten
	AllowPrivate bool          // Tests/Labor: Seiten im Heimnetz erlauben
}

// Status für Weboberfläche und Statusseite.
type Status struct {
	Enabled  bool                 `json:"enabled"`
	Running  bool                 `json:"running"`
	Updated  time.Time            `json:"updated"`
	Episodes int                  `json:"episodes"`
	Abos     map[string]AboStatus `json:"abos"`
	Errors   []string             `json:"errors,omitempty"`
}

// AboStatus: Ergebnis des letzten Abgleichs eines Abos.
type AboStatus struct {
	Count int `json:"count"`
	Logos int `json:"logos,omitempty"` // Senderliste: Sender mit Bild
	// LogoError: Senderliste – warum Logos fehlen (letzter Fehler)
	LogoError string `json:"logo_error,omitempty"`
	// Live: Livesender; EPG: davon mit laufendem Programm; EPGError: warum
	// Programm fehlt (letzter Fehler)
	Live     int    `json:"live,omitempty"`
	EPG      int    `json:"epg,omitempty"`
	EPGError string `json:"epg_error,omitempty"`
	Error    string `json:"error,omitempty"`
}

// New legt den Manager an (userAgent: Kennung gegenüber MediathekViewWeb).
func New(cfg func() config.Config, lib *library.Index, userAgent string) *Manager {
	return &Manager{Cfg: cfg, Lib: lib, Client: NewClient(userAgent), trigger: make(chan struct{}, 1), imagePause: 500 * time.Millisecond}
}

// Run gleicht regelmäßig ab (erster Lauf kurz nach dem Start). Fehlende
// Bilder (z.B. Senderlogos, als der Receiver aus war) werden zwischendurch
// alle imagesEvery erneut versucht.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTimer(20 * time.Second)
	defer t.Stop()
	img := time.NewTicker(imagesEvery)
	defer img.Stop()
	go func() { // Programm der Livesender, nach dem ersten Abgleich
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
		m.epgLoop(ctx)
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-img.C:
			go m.Images(ctx)
			continue
		case <-t.C:
		case <-m.trigger:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
		}
		m.Sync(ctx)
		go m.Images(ctx)
		t.Reset(syncEvery)
	}
}

// Refresh: Abgleich bald starten (nach dem Speichern, „Aktualisieren“).
func (m *Manager) Refresh() {
	if m == nil {
		return
	}
	m.logoMu.Lock()
	if m.logoIdx == nil || len(m.logoIdx.TV) == 0 {
		m.logoTried = time.Time{} // Senderdatenbank gleich erneut laden
	}
	m.showLogoTried = nil
	m.logoMu.Unlock()
	m.mu.Lock()
	m.logosNow = true
	m.mu.Unlock()
	m.epgMu.Lock()
	m.epgNext = nil // Programm mit den neuen Angaben gleich neu laden (Wartezeiten nach Fehlern verfallen)
	m.epgMu.Unlock()
	select {
	case m.trigger <- struct{}{}:
	default:
	}
}

// Status: letzter Abgleich.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.status
	s.Enabled = m.Cfg().Mediathek.Enabled
	s.Abos = map[string]AboStatus{}
	for k, v := range m.status.Abos {
		s.Abos[k] = v
	}
	counts, images := m.Lib.MediathekCount(), m.Lib.MediathekImageCount()
	live := map[string]int{}
	for _, t := range m.Lib.LiveTargets() {
		live[t.Abo]++
	}
	epg, epgErr := m.epgStatus()
	s.Episodes = 0
	for id, n := range counts {
		a := s.Abos[id]
		a.Count, a.Logos, a.LogoError = n, images[id], m.logoErr[id]
		a.Live, a.EPG, a.EPGError = live[id], epg[id], epgErr[id]
		s.Abos[id] = a
		s.Episodes += n
	}
	return s
}

// Search: Sendungen (Themen) zum Suchbegriff, für „Abonnieren“.
func (m *Manager) Search(ctx context.Context, term string) ([]TopicHit, error) {
	return m.Client.Topics(ctx, term)
}

// Sync gleicht alle Abos einmal ab.
func (m *Manager) Sync(ctx context.Context) {
	m.mu.Lock()
	if m.status.Running {
		m.mu.Unlock()
		return
	}
	m.status.Running = true
	m.mu.Unlock()
	cfg := m.Cfg().Mediathek
	configured, loaded := map[string]bool{}, map[string]bool{}
	var entries []library.MediathekEntry
	abos := map[string]AboStatus{}
	var errs []string
	if cfg.Enabled {
		asked := 0
		for _, a := range cfg.Abos {
			configured[a.ID] = true
			var es []library.MediathekEntry
			var err error
			if a.Playlist != "" { // Senderliste: liegt auf der NAS
				es, err = m.listAbo(ctx, a)
			} else {
				if asked > 0 {
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
				}
				asked++
				actx, cancel := context.WithTimeout(ctx, 90*time.Second)
				es, err = m.fetchAbo(actx, cfg, a)
				cancel()
				if err == nil {
					if !cfg.KeepVersions {
						es = sameVideo(es)
					}
					nctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
					m.officialNumbers(nctx, es)
					cancel()
				}
			}
			if err != nil {
				abos[a.ID] = AboStatus{Error: err.Error()}
				errs = append(errs, a.ShowName()+": "+err.Error())
				log.Printf("mediathek: %q: %v", a.ShowName(), err)
				continue
			}
			loaded[a.ID] = true
			abos[a.ID] = AboStatus{Count: len(es)}
			entries = append(entries, es...)
		}
	}
	m.saveEpisodeCache()
	added, removed := m.Lib.SyncMediathek(config.MediathekLibraryID, entries, configured, loaded)
	if cfg.Enabled || added > 0 || removed > 0 {
		log.Printf("mediathek: %d Sendungen in %d Abos (%d neu, %d entfernt)", len(entries), len(loaded), added, removed)
	}
	m.mu.Lock()
	m.status = Status{Updated: time.Now(), Abos: abos, Errors: errs}
	m.mu.Unlock()
	if added > 0 && m.OnChange != nil {
		m.OnChange() // neue Serien: Plakat und Beschreibung gleich suchen
	}
	m.liveResolutions(ctx)
}

// liveResolutions: Auflösung der Livestreams (HLS) der Mediathek aus der
// Übersichtsliste des Senders – die Variante, die die Player bekommen (bis
// Full HD, stream.BestVariants). Angezeigt wurde sonst eine alte Analyse der
// ersten Variante (z.B. 640×360).
func (m *Manager) liveResolutions(ctx context.Context) {
	for _, t := range m.Lib.LiveTargets() {
		if t.List || !stream.IsRemoteHLS(t.URL) {
			continue
		}
		w, h, err := stream.MasterResolution(ctx, t.URL)
		if err != nil || h == 0 {
			continue
		}
		m.Lib.SetRemoteResolution(t.ItemID, w, h)
	}
}

// Fassungen, die normalerweise niemand als eigene Folge sehen will.
var (
	versionRe = regexp.MustCompile(`(?i)audiodeskription|hörfassung|gebärdensprache|\(dgs\)|\(ad\)|\bmit ad\b`)
	seRe      = regexp.MustCompile(`(?i)\(\s*S\s*(\d{1,4})\s*/\s*E\s*(\d{1,4})\s*\)`)
	spaceRe   = regexp.MustCompile(`\s+`)
	partRe    = regexp.MustCompile(`\s*\((\d{1,3})\)$`)
)

// fetchAbo lädt die Sendungen eines Abos und bereitet sie als Folgen auf.
func (m *Manager) fetchAbo(ctx context.Context, cfg config.Mediathek, a config.MediathekAbo) ([]library.MediathekEntry, error) {
	var since int64
	if a.MaxDays > 0 {
		since = time.Now().AddDate(0, 0, -a.MaxDays).Unix()
	}
	raw, err := m.Client.Fetch(ctx, a.Topic, a.Channel, a.Title, a.MinMinutes*60, since, maxPerAbo)
	if err != nil {
		return nil, err
	}
	return Select(raw, cfg, a, since), nil
}

// Select filtert und entdoppelt die Einträge eines Abos (exportiert für Tests).
func Select(raw []Entry, cfg config.Mediathek, a config.MediathekAbo, since int64) []library.MediathekEntry {
	type cand struct {
		e     Entry
		url   string
		clean string // Schlüssel (mit Teilnummer)
		title string // Anzeige: ohne „(2)“ am Ende
		s, ep int
		part  int // Teilnummer („(2)“)
	}
	groups := map[string][]cand{}
	var order []string
	for _, e := range raw {
		if !strings.EqualFold(strings.TrimSpace(e.Topic), strings.TrimSpace(a.Topic)) {
			continue
		}
		if a.Channel != "" && !strings.EqualFold(e.Channel, a.Channel) {
			continue
		}
		if a.Title != "" && !strings.Contains(strings.ToLower(e.Title), strings.ToLower(a.Title)) {
			continue
		}
		if a.MinMinutes > 0 && int64(e.Duration) < int64(a.MinMinutes)*60 {
			continue
		}
		if since > 0 && e.Timestamp < since {
			continue
		}
		if !cfg.KeepVersions && versionRe.MatchString(e.Title) {
			continue
		}
		u := pickURL(e, cfg.Quality)
		if u == "" {
			continue
		}
		c := cand{e: e, url: u, clean: e.Title}
		if mm := seRe.FindStringSubmatch(e.Title); mm != nil {
			c.s, _ = strconv.Atoi(mm[1])
			c.ep, _ = strconv.Atoi(mm[2])
			c.clean = seRe.ReplaceAllString(c.clean, "")
		}
		c.clean = strings.Trim(spaceRe.ReplaceAllString(c.clean, " "), " -–:")
		// „Tatort: Der Fall“ → „Der Fall“ (die Serie heißt schon so)
		if t := strings.TrimSpace(a.Topic); len(c.clean) > len(t)+2 && strings.EqualFold(c.clean[:len(t)], t) {
			if rest := strings.TrimLeft(c.clean[len(t):], " "); rest != "" && strings.ContainsRune(":-–|", []rune(rest)[0]) {
				if r := strings.TrimSpace(strings.TrimLeft(rest, ":-–| ")); r != "" {
					c.clean = r
				}
			}
		}
		if c.clean == "" {
			c.clean = e.Title
		}
		// „Goldrausch (1)“ → „Goldrausch“: Teilnummer nur für die Anzeige
		// entfernt – der Schlüssel behält sie, sonst gälte Teil 2 als
		// Wiederholung von Teil 1.
		if c.title = strings.TrimSpace(partRe.ReplaceAllString(c.clean, "")); c.title == "" {
			c.title = c.clean
		} else if mm := partRe.FindStringSubmatch(c.clean); mm != nil {
			c.part, _ = strconv.Atoi(mm[1])
		}
		k := strings.ToLower(c.clean)
		if c.s > 0 {
			k += "|" + strconv.Itoa(c.s) + "/" + strconv.Itoa(c.ep)
		}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], c)
	}
	var out []library.MediathekEntry
	for _, k := range order {
		cs := groups[k]
		// Gleicher Titel innerhalb von zwei Tagen = dieselbe Sendung (mehrere
		// Sender/Wiederholung); bevorzugt mit HD, dann die neueste.
		sort.SliceStable(cs, func(i, j int) bool {
			hi, hj := cs[i].e.URLHD != "", cs[j].e.URLHD != ""
			if hi != hj {
				return hi
			}
			return cs[i].e.Timestamp > cs[j].e.Timestamp
		})
		var kept []cand
		for _, c := range cs {
			dup := false
			for _, k2 := range kept {
				if d := c.e.Timestamp - k2.e.Timestamp; d < 2*86400 && d > -2*86400 {
					dup = true
					break
				}
			}
			if !dup {
				kept = append(kept, c)
			}
		}
		for _, c := range kept {
			day := time.Unix(c.e.Timestamp, 0).Format("2006-01-02")
			if c.e.Duration <= 0 && strings.Contains(strings.ToLower(c.url), ".m3u8") {
				day = "live" // Livestream: Datum wechselt täglich, der Sender bleibt derselbe
			}
			h := sha1.Sum([]byte(k + "|" + day))
			out = append(out, library.MediathekEntry{
				Abo: a.ID, Show: a.ShowName(), Key: hex.EncodeToString(h[:8]), ID: c.e.ID, Channel: c.e.Channel,
				Title: c.title, Season: c.s, Episode: c.ep, Part: c.part, Time: c.e.Timestamp, Duration: float64(c.e.Duration),
				Size: sizeBytes(int64(c.e.Size)), Summary: strings.TrimSpace(c.e.Description), URL: c.url,
				Subtitle: c.e.URLSubtitle, Website: c.e.URLWebsite,
			})
		}
	}
	return out
}

// pickURL: Videoadresse in der gewünschten Qualität (sonst die nächstbeste).
func pickURL(e Entry, q string) string {
	var order []string
	switch q {
	case "sd":
		order = []string{e.URLVideo, e.URLHD, e.URLLow}
	case "low":
		order = []string{e.URLLow, e.URLVideo, e.URLHD}
	default:
		order = []string{e.URLHD, e.URLVideo, e.URLLow}
	}
	for _, u := range order {
		if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
			return u
		}
	}
	return ""
}

// sizeBytes: Größe in Bytes (kleine Werte sind Megabyte).
func sizeBytes(n int64) int64 {
	if n > 0 && n < 100000 {
		return n << 20
	}
	return n
}
