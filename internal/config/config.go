// Package config holds the runtime configuration (var/config.json).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Folder is a media folder mapped into a library.
type Folder struct {
	Path string `json:"path"`
	// Type: "movie", "tvshow", "home_video" oder "tv_record" (Bibliothekstypen der Original-VS,
	// belegt durch SYNO.VideoStation2.Library list: movie, tvshow, home_video, tv_record).
	Type      string `json:"type"`
	LibraryID int    `json:"library_id"`
	// Allow: wer den Ordner sehen darf ("user:name", "group:name"); leer = alle.
	Allow []string `json:"allow,omitempty"`
}

// Restriction: FSK-Altersgrenze für einen Benutzer oder eine Gruppe.
type Restriction struct {
	MaxFSK       int  `json:"max_fsk"`       // 0, 6, 12, 16, 18
	BlockUnrated bool `json:"block_unrated"` // Titel ohne FSK-Angabe sperren
}

// Library is an additional user-defined library (id > 0).
type Library struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Type     string `json:"type"`
	IsPublic bool   `json:"is_public"`
}

// Mediathek: Sendungen der öffentlich-rechtlichen Mediatheken (ARD, ZDF,
// arte, 3sat, KiKA, Dritte …) über MediathekViewWeb. Abonnierte Sendungen
// erscheinen als Serien in einer eigenen Bibliothek und laufen direkt aus der
// Mediathek (nichts wird heruntergeladen).
type Mediathek struct {
	Enabled bool   `json:"enabled"`
	Title   string `json:"title,omitempty"` // Name der Bibliothek (leer = „TV-Mediathek“)
	// Quality: "hd" (Standard, sonst nächstbeste), "sd" oder "low".
	Quality string `json:"quality,omitempty"`
	// KeepVersions: Fassungen mit Audiodeskription/Gebärdensprache nicht ausblenden.
	KeepVersions bool `json:"keep_versions,omitempty"`
	// Allow: wer die Mediathek sehen darf (Einträge wie bei Folder.Allow); leer = alle.
	Allow []string       `json:"allow,omitempty"`
	Abos  []MediathekAbo `json:"abos,omitempty"`
}

// MediathekAbo: eine abonnierte Sendung (Thema laut MediathekView).
type MediathekAbo struct {
	ID      string `json:"id"`                // stabil, z.B. "a1"
	Name    string `json:"name,omitempty"`    // Serienname (leer = Thema)
	Topic   string `json:"topic"`             // Thema, z.B. „Tatort“
	Channel string `json:"channel,omitempty"` // Sender, z.B. „ARD“ (leer = alle)
	Title   string `json:"title,omitempty"`   // nur Titel, die dies enthalten
	// MinMinutes: kürzere Beiträge auslassen (Trailer, Ausschnitte).
	MinMinutes int `json:"min_minutes,omitempty"`
	// MaxDays: nur Sendungen der letzten Tage (0 = alles Verfügbare).
	MaxDays int `json:"max_days,omitempty"`
	// Playlist: hochgeladene Senderliste (M3U/M3U8, Dateiname im Datenordner
	// „playlists“) statt einer Sendung aus MediathekViewWeb. Topic ist dann
	// der Name der Datei, Channel/MinMinutes/MaxDays gelten nicht.
	Playlist string `json:"playlist,omitempty"`
	// Weboberfläche des Enigma2-Receivers (OpenWebif) für Programm und
	// Picons der Sender einer Senderliste: Rechner (leer = aus den
	// Stream-Adressen), Port (0 = 80), Anmeldung (optional).
	ReceiverHost string `json:"receiver_host,omitempty"`
	ReceiverPort int    `json:"receiver_port,omitempty"`
	ReceiverUser string `json:"receiver_user,omitempty"`
	ReceiverPass string `json:"receiver_pass,omitempty"`
	// Receiver: alte Angabe als Adresse (Testpaket 0.7.0-0015) – wird beim
	// Laden in die Felder übernommen.
	Receiver string `json:"receiver,omitempty"`
}

// ReceiverBase: Adresse von OpenWebif (ohne „/“ am Ende); streamHost: Rechner
// aus der Stream-Adresse, wenn keiner angegeben ist ("" = keine).
func (a MediathekAbo) ReceiverBase(streamHost string) string {
	host := strings.TrimSpace(a.ReceiverHost)
	if host == "" {
		host = streamHost
	}
	if host == "" {
		return ""
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") { // IPv6
		host = "[" + host + "]"
	}
	if a.ReceiverPort > 0 && a.ReceiverPort != 80 {
		host += ":" + strconv.Itoa(a.ReceiverPort)
	}
	u := url.URL{Scheme: "http", Host: host}
	if a.ReceiverUser != "" {
		u.User = url.UserPassword(a.ReceiverUser, a.ReceiverPass)
	}
	return u.String()
}

// migrateReceiver übernimmt die alte Adresse in die Felder.
func (a *MediathekAbo) migrateReceiver() {
	if a.Receiver == "" {
		return
	}
	if u, err := url.Parse(a.Receiver); err == nil && u.Host != "" {
		a.ReceiverHost = u.Hostname()
		a.ReceiverPort, _ = strconv.Atoi(u.Port())
		if u.User != nil {
			a.ReceiverUser = u.User.Username()
			a.ReceiverPass, _ = u.User.Password()
		}
	}
	a.Receiver = ""
}

// PlaylistNameRe: gültige Dateinamen hochgeladener Senderlisten.
var PlaylistNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+\.m3u8?$`)

// ShowName: Name der Serie in der Bibliothek.
func (a MediathekAbo) ShowName() string {
	if n := strings.TrimSpace(a.Name); n != "" {
		return n
	}
	return strings.TrimSpace(a.Topic)
}

// MediathekLibraryID: Bibliotheks-ID der Mediathek (fest, nicht in Libraries).
const MediathekLibraryID = 9002

// LibTitle: Anzeigename der Mediathek-Bibliothek.
func (m Mediathek) LibTitle() string {
	if t := strings.TrimSpace(m.Title); t != "" {
		return t
	}
	return "TV-Mediathek"
}

// Config is the full server configuration.
type Config struct {
	ListenHTTP  string `json:"listen_http"`  // e.g. ":5180"
	ListenHTTPS string `json:"listen_https"` // e.g. ":5181" ("" = aus)
	TLSCert     string `json:"tls_cert"`     // leer + ListenHTTPS gesetzt → selbstsigniert
	TLSKey      string `json:"tls_key"`

	// AuthMode: "dsm" (Anmeldung wird an DSM durchgereicht – Standard auf der NAS)
	// oder "local" (eigene Benutzerdatei, für Tests/Entwicklung).
	AuthMode   string   `json:"auth_mode"`
	Upstream   string   `json:"upstream"` // DSM-WebAPI, z.B. http://127.0.0.1:5000
	UsersFile  string   `json:"users_file"`
	AdminUsers []string `json:"admin_users"`

	DataDir string `json:"data_dir"` // leer = Ordner der Konfigurationsdatei

	Folders []Folder `json:"folders"`
	// Groups: eigene Gruppen von DS Video Revival (Name → Benutzer), in
	// Freigaben/Regeln als "vgroup:name".
	Groups map[string][]string `json:"groups,omitempty"`
	// Restrictions: "user:name"/"group:name"/"vgroup:name" → FSK-Grenze (Jugendschutz).
	Restrictions map[string]Restriction `json:"restrictions,omitempty"`
	// DownloadAllow: wer in den DS-video-Apps herunterladen darf (Download und
	// Offline-Umwandlung), Einträge wie bei Folder.Allow; leer = alle.
	// Administratoren dürfen immer.
	DownloadAllow []string `json:"download_allow,omitempty"`
	// DupIgnore: Dateipfade, die die Doppelgänger-Suche der Ordneransicht
	// ignoriert („Ignorieren“ in der Ansicht „Nur Doppelgänger“).
	DupIgnore []string `json:"dup_ignore,omitempty"`
	// SingleSession: Benutzer/Gruppen, die nur eine Verbindung gleichzeitig
	// nutzen dürfen (App oder Weboberfläche); weitere sehen keine Medien.
	// Administratoren sind ausgenommen.
	SingleSession []string `json:"single_session,omitempty"`
	// SingleSessionIdle: Minuten ohne Aktivität/Wiedergabe, nach denen der
	// Platz frei wird (0 = 5).
	SingleSessionIdle int       `json:"single_session_idle,omitempty"`
	Libraries         []Library `json:"libraries"`
	// Mediathek: abonnierte Sendungen der öffentlich-rechtlichen Mediatheken.
	Mediathek Mediathek `json:"mediathek"`

	ScanIntervalMinutes int `json:"scan_interval_minutes"`

	// Advertise: "all" = alle Original-Video-Station-APIs in SYNO.API.Info melden
	// (wie das Original), "implemented" = nur tatsächlich implementierte.
	Advertise string `json:"advertise"`

	// ReportVersion: an Clients gemeldete Video-Station-Version.
	// 3.1.0-3153 = letzte Version, die nachweislich unter DSM 7.2.2 läuft (007revad).
	ReportVersion string `json:"report_version"`

	// ExperimentalShapes aktiviert Antwortstrukturen, die NICHT belegt sind
	// (Hypothesen, z.B. Serien-Objekte). Standard aus – siehe docs/protocol.md.
	ExperimentalShapes bool `json:"experimental_shapes"`

	FFmpeg   string `json:"ffmpeg"` // leer = automatisch suchen (SynoCommunity ffmpeg7, PATH)
	Timezone string `json:"timezone"`

	// Metadaten (TMDb, optional IMDb-Bewertung über OMDb)
	TMDbKey      string `json:"tmdb_key"`
	OMDbKey      string `json:"omdb_key"`
	MetaLanguage string `json:"meta_language"` // z.B. de-DE

	// Umwandlung
	MaxTranscodes int    `json:"max_transcodes"`
	HWAccel       string `json:"hw_accel"` // auto | off
	// Transcode: Umwandlung je Zugang aus, Mindestgröße (Einstellungen).
	Transcode Transcode `json:"transcode"`
	// LiveQuality: Umwandlung von Livestreams – auto (Standard), full, light
	LiveQuality string `json:"live_quality,omitempty"`
	// LiveTVHLS: DS video auf Android TV bekommt Sender einer Senderliste als
	// HLS (für den Player des Fernsehers) statt des Original-Stroms (VLC …).
	LiveTVHLS bool `json:"live_tv_hls,omitempty"`

	// Port-Modus: DS Video Revival übernimmt 5000/5001, DSM läuft dahinter
	// (Standard 5010/5011). Vorherige DSM-Werte für die Rücknahme.
	FrontendMode    bool   `json:"frontend_mode"`
	FrontHTTP       string `json:"front_http"`
	FrontHTTPS      string `json:"front_https"`
	DSMPrevHTTP     int    `json:"dsm_prev_http,omitempty"`
	DSMPrevHTTPS    int    `json:"dsm_prev_https,omitempty"`
	DSMPrevRedirect bool   `json:"dsm_prev_redirect,omitempty"`

	// Poster-Zeitstempel an Apps melden (Hypothese, siehe docs/protocol.md)
	SendPosterMtime bool `json:"send_poster_mtime"`

	// Jellyfin-Schnittstelle für Jellyfin-Apps (Infuse, Swiftfin, Jellyfin
	// für Android TV …): eigener Port (Standard 8096) und zusätzlich unter
	// /jellyfin auf dem Port der Weboberfläche bzw. über DSM (Port 5000/5001).
	JellyfinEnabled bool `json:"jellyfin_enabled"`
	JellyfinPort    int  `json:"jellyfin_port,omitempty"` // 0 = 8096
}

// Transcode: Umwandlung (Transkodierung und Umverpacken mit FFmpeg) je
// Zugang. Aus bzw. unter der Mindestgröße bekommt der Player die
// Originaldatei. Gilt für Dateien der Bibliothek – Sendungen der
// TV-Mediatheken und Senderlisten laufen unverändert weiter.
type Transcode struct {
	OffWeb      bool `json:"off_web,omitempty"`      // Weboberfläche
	OffDSVideo  bool `json:"off_dsvideo,omitempty"`  // DS-video-Apps
	OffJellyfin bool `json:"off_jellyfin,omitempty"` // Jellyfin-Apps
	// MinMB: erst ab dieser Dateigröße umwandeln (MiB), 0 = jede Größe.
	MinMB int `json:"min_mb,omitempty"`
}

// Zugänge für TranscodeOn/TranscodeFile.
const (
	ClientWeb      = "web"
	ClientDSVideo  = "dsvideo"
	ClientJellyfin = "jellyfin"
)

// TranscodeOn: Umwandlung für den Zugang eingeschaltet?
func (c Config) TranscodeOn(client string) bool {
	switch client {
	case ClientWeb:
		return !c.Transcode.OffWeb
	case ClientDSVideo:
		return !c.Transcode.OffDSVideo
	case ClientJellyfin:
		return !c.Transcode.OffJellyfin
	}
	return true
}

// TranscodeFile: darf eine Datei dieser Größe für den Zugang automatisch
// umgewandelt werden? Unbekannte Größe (0) zählt nicht als zu klein.
func (c Config) TranscodeFile(client string, size int64) bool {
	if !c.TranscodeOn(client) {
		return false
	}
	return c.Transcode.MinMB <= 0 || size <= 0 || size >= int64(c.Transcode.MinMB)<<20
}

// TranscodeWhy: Grund, warum nicht umgewandelt wird (für Protokoll/Anzeige).
func (c Config) TranscodeWhy(client string) string {
	if !c.TranscodeOn(client) {
		return "Umwandlung ausgeschaltet (Einstellungen) – Originaldatei"
	}
	return fmt.Sprintf("Datei kleiner als %s (Einstellungen) – Originaldatei", SizeLabel(c.Transcode.MinMB))
}

// SizeLabel: 512 → „512 MB“, 1536 → „1,5 GB“.
func SizeLabel(mb int) string {
	if mb < 1024 {
		return strconv.Itoa(mb) + " MB"
	}
	s := strconv.FormatFloat(float64(mb)/1024, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	return strings.Replace(s, ".", ",", 1) + " GB"
}

// JellyfinDefaultPort: Standardport von Jellyfin (die Apps schlagen ihn vor).
const JellyfinDefaultPort = 8096

// JellyfinListenPort: eingestellter oder Standardport.
func (c Config) JellyfinListenPort() int {
	if c.JellyfinPort > 0 {
		return c.JellyfinPort
	}
	return JellyfinDefaultPort
}

// Defaults returns a configuration with safe defaults.
func Defaults() Config {
	return Config{
		ListenHTTP:          ":5180",
		AuthMode:            "dsm",
		Upstream:            "http://127.0.0.1:5000",
		ScanIntervalMinutes: 30,
		Advertise:           "all",
		ReportVersion:       "3.1.0-3153",
		Timezone:            "Europe/Berlin",
		MetaLanguage:        "de-DE",
		MaxTranscodes:       2,
		HWAccel:             "auto",
		SendPosterMtime:     true,
		FrontHTTP:           ":5000",
		FrontHTTPS:          ":5001",
	}
}

// Load reads a JSON config file on top of Defaults.
func Load(path string) (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	for i := range c.Mediathek.Abos {
		c.Mediathek.Abos[i].migrateReceiver()
	}
	return c, c.Validate()
}

// Save writes the config atomically (0600).
func Save(path string, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Validate checks basic consistency.
func (c Config) Validate() error {
	if c.ListenHTTP == "" && c.ListenHTTPS == "" {
		return errors.New("listen_http oder listen_https muss gesetzt sein")
	}
	switch c.AuthMode {
	case "dsm":
		if c.Upstream == "" {
			return errors.New("auth_mode=dsm benötigt upstream")
		}
	case "local":
		if c.UsersFile == "" {
			return errors.New("auth_mode=local benötigt users_file")
		}
	default:
		return errors.New("auth_mode muss dsm oder local sein")
	}
	libType := map[int]string{}
	for _, l := range c.Libraries {
		if l.ID <= 0 {
			return errors.New("Bibliotheks-ID muss größer als 0 sein")
		}
		if _, dup := libType[l.ID]; dup {
			return fmt.Errorf("Bibliotheks-ID %d doppelt", l.ID)
		}
		if strings.TrimSpace(l.Title) == "" {
			return errors.New("Bibliothek ohne Namen")
		}
		if !ValidType(l.Type) {
			return errors.New("Bibliothekstyp ungültig (movie|tvshow|home_video|tv_record): " + l.Type)
		}
		libType[l.ID] = l.Type
	}
	if _, dup := libType[MediathekLibraryID]; dup {
		return fmt.Errorf("Bibliotheks-ID %d ist für die Mediathek reserviert", MediathekLibraryID)
	}
	abos := map[string]bool{}
	for _, a := range c.Mediathek.Abos {
		if strings.TrimSpace(a.ID) == "" || abos[a.ID] {
			return errors.New("Mediathek: Abo-ID fehlt oder doppelt")
		}
		abos[a.ID] = true
		if strings.TrimSpace(a.Topic) == "" {
			return errors.New("Mediathek: Abo ohne Thema")
		}
		if a.MinMinutes < 0 || a.MaxDays < 0 {
			return errors.New("Mediathek: Mindestlänge/Zeitraum ungültig")
		}
		if a.Playlist != "" && !PlaylistNameRe.MatchString(a.Playlist) {
			return errors.New("Mediathek: Senderliste ungültig")
		}
		if a.ReceiverPort < 0 || a.ReceiverPort > 65535 || strings.ContainsAny(a.ReceiverHost, "/@? ") {
			return errors.New("Mediathek: Receiver-Weboberfläche ungültig (Rechner z.B. 192.168.178.20, Port 1–65535)")
		}
	}
	switch c.Mediathek.Quality {
	case "", "hd", "sd", "low":
	default:
		return errors.New("Mediathek: Qualität muss hd, sd oder low sein")
	}
	for _, f := range c.Folders {
		if !filepath.IsAbs(f.Path) {
			return errors.New("Ordnerpfad muss absolut sein: " + f.Path)
		}
		if !ValidType(f.Type) {
			return errors.New("Ordnertyp ungültig (movie|tvshow|home_video|tv_record): " + f.Type)
		}
		if f.LibraryID != 0 {
			t, ok := libType[f.LibraryID]
			if !ok {
				return fmt.Errorf("Ordner %s: Bibliothek %d gibt es nicht", f.Path, f.LibraryID)
			}
			if t != f.Type {
				return fmt.Errorf("Ordner %s: Typ %s passt nicht zur Bibliothek (%s)", f.Path, f.Type, t)
			}
		}
	}
	if c.JellyfinPort < 0 || c.JellyfinPort > 65535 {
		return errors.New("jellyfin_port ungültig")
	}
	switch c.Advertise {
	case "all", "implemented":
	default:
		return errors.New("advertise muss all oder implemented sein")
	}
	return nil
}

// AdminGroup: eigene Gruppe, deren Mitglieder in DS Video Revival (nicht in
// DSM) Administratoren sind. Sie kann nicht gelöscht werden.
const AdminGroup = "administrators"

// ValidType: Bibliotheks-/Ordnertypen der Original-VS (SYNO.VideoStation2.Library list).
func ValidType(t string) bool {
	switch t {
	case "movie", "tvshow", "home_video", "tv_record":
		return true
	}
	return false
}

// ParseFolderList parses "type:/path;type:/path" (Installationsassistent).
// Ohne Typ-Präfix wird "movie" angenommen.
func ParseFolderList(s string) ([]Folder, error) {
	var out []Folder
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		typ, path := "movie", part
		if i := strings.Index(part, ":/"); i > 0 {
			typ, path = part[:i], part[i+1:]
		}
		f := Folder{Path: filepath.Clean(path), Type: typ}
		out = append(out, f)
	}
	c := Defaults()
	c.Folders = out
	return out, c.Validate()
}
