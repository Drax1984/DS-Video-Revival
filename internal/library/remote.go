package library

import (
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Mediathek: Sendungen der öffentlich-rechtlichen Mediatheken als Folgen in
// einer eigenen Bibliothek. Es gibt keine Datei auf der NAS – gespielt wird
// direkt die Adresse der Mediathek (File.Remote, File.Source).

// MediathekFolder: Pseudo-Ordner der Mediathek-Sendungen (Benutzerrechte).
const MediathekFolder = "/mediathek"

// RemoteRef: Sendung im Internet statt Datei auf der NAS.
type RemoteRef struct {
	Abo      string `json:"abo"`
	ID       string `json:"id,omitempty"` // MediathekViewWeb
	Channel  string `json:"channel,omitempty"`
	URL      string `json:"url"` // Video in der gewählten Qualität
	Subtitle string `json:"subtitle,omitempty"`
	Website  string `json:"website,omitempty"`
	Image    string `json:"image,omitempty"`    // Vorschaubild von der Sendungsseite (Datei)
	ImageAt  int64  `json:"image_at,omitempty"` // letzter Versuch, es zu holen
	Numbered bool   `json:"numbered,omitempty"` // Staffel/Folge aus dem Titel („S12/E08“)
}

// Source: was FFmpeg bzw. ffprobe öffnet – Dateipfad oder Internetadresse.
func (f File) Source() string {
	if f.Remote != nil && f.Remote.URL != "" {
		return f.Remote.URL
	}
	return f.Path
}

// IsRemote: Sendung aus der Mediathek (keine Datei auf der NAS).
func (f File) IsRemote() bool { return f.Remote != nil }

// IsLive: Livestream der Mediathek (HLS-Liste ohne Laufzeit). Dafür werden
// keine Wiedergabepositionen gespeichert – „Gesehen bis 2:00:08“ ergibt bei
// einem laufenden Programm keinen Sinn, und die DS-video-Apps sprangen beim
// Öffnen der Serie sonst zur „zuletzt gesehenen“ Folge (Reiter Episode).
func (f File) IsLive() bool {
	return f.Remote != nil && remoteContainer(f.Remote.URL) == "m3u8" && (f.Probe == nil || f.Probe.Duration <= 0)
}

// liveLocked: Datei ist ein Livestream (siehe IsLive).
func (ix *Index) liveLocked(fileID int) bool {
	f := ix.data.Files[fileID]
	return f != nil && f.IsLive()
}

// remoteContainer: Format aus der Adresse („mp4“, „m3u8“).
func remoteContainer(u string) string {
	if pu, err := url.Parse(u); err == nil {
		return containerOf(pu.Path)
	}
	return ""
}

// ProbeFile analysiert eine Datei oder Mediathek-Sendung. Scheitert die
// Analyse einer Sendung (Netz), bleiben die Angaben aus der Liste und es wird
// beim nächsten Mal erneut versucht.
func ProbeFile(ffprobe string, f File) *Probe {
	if f.Remote != nil && remoteContainer(f.Remote.URL) == "m3u8" {
		// HLS-Liste (Livestream): spielt der Player selbst, eine Analyse
		// dauert lange und hilft nicht – Angaben aus der Liste behalten.
		stub := Probe{Container: "m3u8", Tool: ffprobe}
		if f.Probe != nil {
			stub = *f.Probe
			stub.Container, stub.Tool = "m3u8", ffprobe
		}
		return &stub
	}
	p := RunProbe(ffprobe, f.Source())
	if f.Remote == nil {
		return p
	}
	p.Container = remoteContainer(f.Remote.URL)
	if !p.OK && f.Probe != nil {
		stub := *f.Probe
		return &stub
	}
	if p.Duration == 0 && f.Probe != nil {
		p.Duration = f.Probe.Duration
	}
	return p
}

// MediathekEntry: eine Sendung eines Abos.
type MediathekEntry struct {
	Abo      string
	Show     string // Serienname
	Key      string // stabil je Sendung (auch wenn die Mediathek sie neu einstellt)
	ID       string
	Channel  string
	Title    string // Folgentitel
	Season   int    // aus dem Titel („S03/E05“), sonst 0 = Jahr der Sendung
	Episode  int    // dto., sonst 0 = fortlaufend
	Time     int64  // Sendezeit (Unix)
	Duration float64
	Size     int64
	Summary  string
	URL      string
	Subtitle string
	Website  string
}

// MediathekPath: Pseudo-Pfad einer Sendung (stabile Datei-ID).
func MediathekPath(abo, key string) string {
	return MediathekFolder + "/" + abo + "/" + key
}

// SyncMediathek gleicht die Folgen der Abos ab. Sendungen bekommen
// Staffel/Folge aus dem Titel, sonst Staffel = Jahr und Folgen neueste zuerst
// (renumberMediathekLocked). Fehlende Sendungen werden nur bei Abos
// entfernt, deren Liste vollständig geladen wurde (loaded), oder wenn das Abo
// nicht mehr eingerichtet ist (configured).
func (ix *Index) SyncMediathek(lib int, es []MediathekEntry, configured, loaded map[string]bool) (added, removed int) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	now := time.Now().Unix()
	sort.SliceStable(es, func(i, j int) bool { return es[i].Time < es[j].Time })
	keep := map[string]bool{}
	changed := false
	maxEp := map[string]int{} // Serie|Staffel → höchste Folge
	epKey := func(show, season int) string { return fmt.Sprintf("%d|%d", show, season) }
	for _, it := range ix.data.Items {
		if it.Kind == "episode" && it.LibraryID == lib {
			if k := epKey(it.ShowID, it.Season); it.Episode > maxEp[k] {
				maxEp[k] = it.Episode
			}
		}
	}
	number := func(it *Item, e MediathekEntry, show *Show) {
		if e.Season > 0 && e.Episode > 0 {
			if _, taken := ix.byKey[fmt.Sprintf("e|%d|%d|%d", show.ID, e.Season, e.Episode)]; !taken {
				it.Season, it.Episode = e.Season, e.Episode
				return
			}
		}
		it.Season = time.Unix(e.Time, 0).Year()
		k := epKey(show.ID, it.Season)
		maxEp[k]++
		it.Episode = maxEp[k]
	}
	for _, e := range es {
		p := MediathekPath(e.Abo, e.Key)
		if keep[p] {
			continue
		}
		keep[p] = true
		show := ix.findOrCreateShowLocked(e.Show, lib, now)
		t := e.Time
		if t <= 0 || t > now {
			t = now
		}
		ref := &RemoteRef{Abo: e.Abo, ID: e.ID, Channel: e.Channel, URL: e.URL, Subtitle: e.Subtitle, Website: e.Website}
		var it *Item
		var f *File
		if id, ok := ix.byPath[p]; ok {
			f = ix.data.Files[id]
			if f != nil {
				it = ix.data.Items[f.ItemID]
			}
		}
		if f != nil && f.Remote != nil && f.Remote.Website == ref.Website { // Bild bleibt
			ref.Image, ref.ImageAt = f.Remote.Image, f.Remote.ImageAt
		}
		meta := &Meta{Source: "mediathek", Summary: e.Summary, Released: time.Unix(t, 0).Format("2006-01-02"),
			Runtime: int(e.Duration/60 + 0.5), Backdrop: ref.Image, Fetched: now}
		if it == nil {
			f = &File{ID: ix.nextID(), Path: p, Folder: MediathekFolder, MTime: t, Size: e.Size, Remote: ref,
				Probe: &Probe{Container: remoteContainer(e.URL), Duration: e.Duration}}
			it = &Item{ID: ix.nextID(), Kind: "episode", LibraryID: lib, Title: e.Title, SortTitle: SortTitle(e.Title),
				Show: show.Title, ShowID: show.ID, Year: time.Unix(t, 0).Year(), AddedAt: t, FileIDs: []int{f.ID},
				Channel: e.Channel, Meta: meta}
			number(it, e, show)
			ref.Numbered = titleNumbered(it, e)
			f.ItemID = it.ID
			ix.data.Files[f.ID] = f
			ix.data.Items[it.ID] = it
			ix.byPath[p] = f.ID
			ix.byKey[itemKey(it)] = it.ID
			added++
			changed = true
			continue
		}
		// vorhandene Folge: Angaben auffrischen, Nummer behalten
		if it.ShowID != show.ID { // Abo umbenannt
			old := it.ShowID
			delete(ix.byKey, itemKey(it))
			it.ShowID, it.Show = show.ID, show.Title
			if _, taken := ix.byKey[itemKey(it)]; taken {
				number(it, e, show)
			}
			ix.byKey[itemKey(it)] = it.ID
			ix.gcShowLocked(old)
			changed = true
		}
		if it.Title != e.Title || it.Channel != e.Channel {
			it.Title, it.SortTitle, it.Channel = e.Title, SortTitle(e.Title), e.Channel
			changed = true
		}
		ref.Numbered = titleNumbered(it, e)
		// Angaben der Mediathek; nur eine von Hand zugeordnete Folge behält
		// ihre (fremden) Metadaten.
		if m := it.Meta; m == nil || !m.Locked && (m.Source != "mediathek" || m.Summary != meta.Summary ||
			m.Runtime != meta.Runtime || m.Released != meta.Released || m.Backdrop != meta.Backdrop) {
			it.Meta = meta
			changed = true
		}
		if f.Remote == nil || *f.Remote != *ref {
			if f.Remote == nil || f.Remote.URL != ref.URL {
				f.Probe = &Probe{Container: remoteContainer(e.URL), Duration: e.Duration} // neue Adresse: neu analysieren
			}
			f.Remote = ref
			changed = true
		}
	}
	for id, f := range ix.data.Files {
		if f.Remote != nil && !keep[f.Path] && (!configured[f.Remote.Abo] || loaded[f.Remote.Abo]) {
			ix.removeFileLocked(id)
			removed++
			changed = true
		}
	}
	if ix.renumberMediathekLocked(lib, loaded) {
		changed = true
	}
	if changed {
		_ = ix.saveLocked()
	}
	return added, removed
}

// titleNumbered: trägt die Folge Staffel/Folge aus dem Titel der Sendung?
func titleNumbered(it *Item, e MediathekEntry) bool {
	return e.Season > 0 && e.Episode > 0 && it.Season == e.Season && it.Episode == e.Episode
}

// renumberMediathekLocked: Folgen ohne Nummer im Titel werden je Serie und
// Staffel (Jahr) neueste zuerst gezählt – die neueste Sendung ist Folge 1.
// Die DS-video-Apps sortieren die Folgen selbst aufsteigend nach Nummer; nur so
// steht dort die neueste oben. Staffeln mit Nummern aus dem Titel bleiben,
// ebenso Staffeln mit Folgen eines Abos, das diesmal nicht geladen werden
// konnte (Angaben nicht frisch).
func (ix *Index) renumberMediathekLocked(lib int, loaded map[string]bool) bool {
	type key struct{ show, season int }
	groups := map[key][]*Item{}
	titled := map[key]bool{}
	seen := map[int]bool{}
	for _, f := range ix.data.Files {
		it := ix.data.Items[f.ItemID]
		if f.Remote == nil || it == nil || it.LibraryID != lib || it.Kind != "episode" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		k := key{it.ShowID, it.Season}
		if f.Remote.Numbered || !loaded[f.Remote.Abo] {
			titled[k] = true
			continue
		}
		groups[k] = append(groups[k], it)
	}
	changed := false
	for k, its := range groups {
		if titled[k] {
			continue
		}
		sort.Slice(its, func(i, j int) bool {
			if its[i].AddedAt != its[j].AddedAt {
				return its[i].AddedAt > its[j].AddedAt
			}
			return its[i].ID > its[j].ID
		})
		need := false
		for i, it := range its {
			need = need || it.Episode != i+1
		}
		if !need {
			continue
		}
		for _, it := range its {
			if ix.byKey[itemKey(it)] == it.ID {
				delete(ix.byKey, itemKey(it))
			}
		}
		for i, it := range its {
			it.Episode = i + 1
			ix.byKey[itemKey(it)] = it.ID
		}
		changed = true
	}
	return changed
}

// MediathekCount: Sendungen je Abo.
func (ix *Index) MediathekCount() map[string]int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := map[string]int{}
	for _, f := range ix.data.Files {
		if f.Remote != nil {
			out[f.Remote.Abo]++
		}
	}
	return out
}

// remoteLocked: Folge aus der Mediathek?
func (ix *Index) remoteLocked(it *Item) bool {
	for _, id := range it.FileIDs {
		if f := ix.data.Files[id]; f != nil && f.Remote != nil {
			return true
		}
	}
	return false
}

// MediathekImage: Folge, deren Vorschaubild noch fehlt.
type MediathekImage struct {
	FileID  int
	Name    string // Dateiname ohne Endung (Abo und Schlüssel)
	Website string // Sendungsseite des Senders
	Time    int64
}

// MediathekImageTargets: Folgen ohne Vorschaubild, neueste zuerst. Ohne Bild
// gebliebene Seiten werden erst nach retry erneut gefragt.
func (ix *Index) MediathekImageTargets(retry time.Duration) []MediathekImage {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	var out []MediathekImage
	for _, f := range ix.data.Files {
		r := f.Remote
		if r == nil || r.Website == "" {
			continue
		}
		if r.Image != "" {
			if ValidImage(r.Image) {
				continue
			}
		} else if r.ImageAt > 0 && time.Since(time.Unix(r.ImageAt, 0)) < retry {
			continue
		}
		name := strings.ReplaceAll(strings.TrimPrefix(f.Path, MediathekFolder+"/"), "/", "-")
		out = append(out, MediathekImage{FileID: f.ID, Name: name, Website: r.Website, Time: f.MTime})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

// SetMediathekImages merkt sich geholte Vorschaubilder (leer = keins
// gefunden) und zeigt sie als Szenenbild der Folge.
func (ix *Index) SetMediathekImages(res map[int]string) {
	if len(res) == 0 {
		return
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	now := time.Now().Unix()
	for id, p := range res {
		f := ix.data.Files[id]
		if f == nil || f.Remote == nil {
			continue
		}
		r := *f.Remote
		r.Image, r.ImageAt = p, now
		f.Remote = &r
		if it := ix.data.Items[f.ItemID]; it != nil && it.Meta != nil && it.Meta.Source == "mediathek" {
			m := *it.Meta
			m.Backdrop = p
			it.Meta = &m
		}
	}
	_ = ix.saveLocked()
}

// MediathekImageFiles: alle verwendeten Vorschaubilder und Senderplakate
// (zum Aufräumen).
func (ix *Index) MediathekImageFiles() map[string]bool {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := map[string]bool{}
	for _, f := range ix.data.Files {
		if f.Remote != nil && f.Remote.Image != "" {
			out[f.Remote.Image] = true
		}
	}
	for _, sh := range ix.data.Shows {
		if sh.ChannelPoster != "" {
			out[sh.ChannelPoster] = true
		}
	}
	return out
}

// MediathekShow: Mediathek-Serie ohne Plakat.
type MediathekShow struct {
	ShowID   int
	Websites []string // Sendungsseiten der neuesten Folgen (höchstens drei)
}

// MediathekShowTargets: Mediathek-Serien, die weder ein Plakat aus den
// Metadaten noch ein Bild des Senders haben (erneut erst nach retry).
func (ix *Index) MediathekShowTargets(retry time.Duration) []MediathekShow {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	byShow := map[int][]*File{}
	for _, f := range ix.data.Files {
		if f.Remote == nil || f.Remote.Website == "" {
			continue
		}
		if it := ix.data.Items[f.ItemID]; it != nil {
			byShow[it.ShowID] = append(byShow[it.ShowID], f)
		}
	}
	var out []MediathekShow
	for id, fs := range byShow {
		sh := ix.data.Shows[id]
		if sh == nil || sh.PosterPath() != "" || sh.ChannelPosterAt > 0 && time.Since(time.Unix(sh.ChannelPosterAt, 0)) < retry {
			continue
		}
		sort.Slice(fs, func(i, j int) bool { return fs[i].MTime > fs[j].MTime })
		t := MediathekShow{ShowID: id}
		for _, f := range fs {
			if len(t.Websites) < 3 {
				t.Websites = append(t.Websites, f.Remote.Website)
			}
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ShowID < out[j].ShowID })
	return out
}

// SetShowChannelPoster merkt sich das Bild des Senders einer Serie (leer =
// keins gefunden).
func (ix *Index) SetShowChannelPoster(id int, p string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if sh := ix.data.Shows[id]; sh != nil {
		sh.ChannelPoster, sh.ChannelPosterAt = p, time.Now().Unix()
		_ = ix.saveLocked()
	}
}

// RemoteTitle: „Serie – Titel“ einer Mediathek-Folge (für Anzeigen).
func RemoteTitle(it Item) string {
	if it.Show == "" || strings.HasPrefix(strings.ToLower(it.Title), strings.ToLower(it.Show)) {
		return it.Title
	}
	return it.Show + " – " + it.Title
}

// FileName: Dateiname für Downloads – bei Mediathek-Sendungen aus Serie und
// Titel („Tatort - Der Fall.mp4“).
func FileName(it Item, f File) string {
	if f.Remote == nil {
		return filepath.Base(f.Path)
	}
	n := strings.TrimSpace(it.Title)
	if it.Show != "" && !strings.HasPrefix(strings.ToLower(n), strings.ToLower(it.Show)) {
		n = it.Show + " - " + n
	}
	n = strings.ReplaceAll(n, ": ", " - ")
	n = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, n)
	ext := remoteContainer(f.Remote.URL)
	if ext == "" || ext == "m3u8" {
		ext = "mp4"
	}
	return n + "." + ext
}

// RemoteHLSHosts: Rechner der abonnierten HLS-Sendungen (Livestreams) –
// für die Inhaltsrichtlinie der Webseiten.
func (ix *Index) RemoteHLSHosts() []string {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	seen := map[string]bool{}
	var out []string
	for _, f := range ix.data.Files {
		if f.Remote == nil || remoteContainer(f.Remote.URL) != "m3u8" {
			continue
		}
		if u, err := url.Parse(f.Remote.URL); err == nil && u.Hostname() != "" && !seen[u.Hostname()] {
			seen[u.Hostname()] = true
			out = append(out, u.Hostname())
		}
	}
	sort.Strings(out)
	return out
}

// IsMediathekPath: Pseudo-Pfad einer Mediathek-Sendung?
func IsMediathekPath(p string) bool {
	return strings.HasPrefix(p, MediathekFolder+"/")
}
