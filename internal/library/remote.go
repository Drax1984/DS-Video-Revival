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
	// Staffel/Folge laut Titel der Sendung („(S12/E08)“) und Teilnummer
	// („Aus Angst (2)“) – Grundlage der Nummerierung (numberMediathekLocked).
	TagSeason  int `json:"s,omitempty"`
	TagEpisode int `json:"e,omitempty"`
	Part       int `json:"part,omitempty"`
	// Senderliste (M3U/M3U8 hochgeladen): Folge = Platz in der Liste.
	List bool   `json:"list,omitempty"`
	Logo string `json:"logo,omitempty"` // Senderlogo (Adresse aus der Liste)
	Live bool   `json:"live,omitempty"` // Livestream laut Liste (#EXTINF:-1)
	// Program: Dienst im Transportstrom laut Liste (#EXTVLCOPT:program=…)
	Program int `json:"program,omitempty"`
}

// LiveProgram: Programm (Dienst) eines Senders der Senderliste, 0 = keins
// angegeben.
func (f File) LiveProgram() int {
	if f.Remote == nil || !f.Remote.List {
		return 0
	}
	return f.Remote.Program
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

// IsListEntry: Sender einer hochgeladenen Senderliste (M3U/M3U8) – wird
// unverändert durchgereicht und in den Apps mit seinem Namen statt mit
// Staffel/Folge gezeigt.
func (f File) IsListEntry() bool { return f.Remote != nil && f.Remote.List }

// ListItem: Folge aus einer Senderliste?
func (ix *Index) ListItem(it Item) bool {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	for _, id := range it.FileIDs {
		if f := ix.data.Files[id]; f != nil && f.IsListEntry() {
			return true
		}
	}
	return false
}

// NoNumber: Folge ohne Staffel/Folge in der Anzeige – Sender einer
// Senderliste oder Livestream der Mediathek (Name statt „S01E07“).
func (ix *Index) NoNumber(it Item) bool {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	for _, id := range it.FileIDs {
		if f := ix.data.Files[id]; f != nil && f.Remote != nil && (f.Remote.List || f.IsLive()) {
			return true
		}
	}
	return false
}

// IsLive: Livestream der Mediathek (HLS-Liste ohne Laufzeit). Dafür werden
// keine Wiedergabepositionen gespeichert – „Gesehen bis 2:00:08“ ergibt bei
// einem laufenden Programm keinen Sinn, und die DS-video-Apps sprangen beim
// Öffnen der Serie sonst zur „zuletzt gesehenen“ Folge (Reiter Episode).
func (f File) IsLive() bool {
	return f.Remote != nil && (f.Remote.Live || remoteContainer(f.Remote.URL) == "m3u8" && (f.Probe == nil || f.Probe.Duration <= 0))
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
	if f.Remote != nil && (remoteContainer(f.Remote.URL) == "m3u8" || f.Remote.List) {
		// HLS-Liste (Livestream) bzw. Sender einer Senderliste: spielt der
		// Player selbst (unverändert durchgereicht), eine Analyse dauert lange
		// und hilft nicht – Angaben aus der Liste behalten.
		c := remoteContainer(f.Remote.URL)
		stub := Probe{Container: c, Tool: ffprobe}
		if f.Probe != nil {
			stub = *f.Probe
			stub.Container, stub.Tool = c, ffprobe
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
	Season   int    // aus dem Titel („S03/E05“), sonst 0 (siehe numberMediathekLocked)
	Episode  int    // dto.
	Part     int    // Teilnummer aus dem Titel („Aus Angst (2)“), sonst 0
	Time     int64  // Sendezeit (Unix)
	Duration float64
	Size     int64
	Summary  string
	URL      string
	Subtitle string
	Website  string
	// Senderliste: Staffel/Folge stehen fest (Platz in der Liste).
	List    bool
	Logo    string
	Live    bool
	Program int // Dienst im Transportstrom (#EXTVLCOPT:program=…)
}

// MediathekPath: Pseudo-Pfad einer Sendung (stabile Datei-ID).
func MediathekPath(abo, key string) string {
	return MediathekFolder + "/" + abo + "/" + key
}

// SyncMediathek gleicht die Folgen der Abos ab. Staffel und Folge vergibt
// numberMediathekLocked je Serie einheitlich. Fehlende Sendungen werden nur bei Abos
// entfernt, deren Liste vollständig geladen wurde (loaded), oder wenn das Abo
// nicht mehr eingerichtet ist (configured).
func (ix *Index) SyncMediathek(lib int, es []MediathekEntry, configured, loaded map[string]bool) (added, removed int) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	now := time.Now().Unix()
	sort.SliceStable(es, func(i, j int) bool { return es[i].Time < es[j].Time })
	keep := map[string]bool{}
	order := map[string][2]int{} // Senderlisten: Pfad → Staffel/Folge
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
	// Bilder nach Adresse: bekommt eine Sendung einen neuen Schlüssel (z.B.
	// Livestream mit neuem Datum), behält sie ihr Bild bzw. Senderlogo
	byURL := map[string]*RemoteRef{}
	for _, f := range ix.data.Files {
		if r := f.Remote; r != nil && (r.Image != "" && ValidImage(r.Image) || r.Image == "" && r.ImageAt > 0) {
			byURL[r.Abo+"\x00"+r.URL] = r
		}
	}
	// vorläufige, eindeutige Nummer – die endgültige vergibt
	// numberMediathekLocked nach dem Abgleich
	number := func(it *Item, e MediathekEntry, show *Show) {
		if e.Season > 0 && e.Episode > 0 {
			if _, taken := ix.byKey[fmt.Sprintf("e|%d|%d|%d", show.ID, e.Season, e.Episode)]; !taken {
				it.Season, it.Episode = e.Season, e.Episode
				return
			}
		}
		it.Season = time.Unix(it.AddedAt, 0).Year() // Sendezeit (Livestream: jetzt, nicht 1970)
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
		ref := &RemoteRef{Abo: e.Abo, ID: e.ID, Channel: e.Channel, URL: e.URL, Subtitle: e.Subtitle, Website: e.Website,
			List: e.List, Logo: e.Logo, Live: e.List && e.Live}
		if e.List {
			ref.Program = e.Program
		}
		if !e.List {
			ref.TagSeason, ref.TagEpisode, ref.Part = e.Season, e.Episode, e.Part
		}
		if e.List {
			order[p] = [2]int{e.Season, e.Episode}
		}
		var it *Item
		var f *File
		if id, ok := ix.byPath[p]; ok {
			f = ix.data.Files[id]
			if f != nil {
				it = ix.data.Items[f.ItemID]
			}
		}
		if f != nil && f.Remote != nil && f.Remote.Website == ref.Website && f.Remote.Logo == ref.Logo { // Bild bleibt
			ref.Image, ref.ImageAt = f.Remote.Image, f.Remote.ImageAt
		} else if o := byURL[ref.Abo+"\x00"+ref.URL]; f == nil && o != nil && o.Website == ref.Website && o.Logo == ref.Logo {
			ref.Image, ref.ImageAt = o.Image, o.ImageAt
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
		if e.List && it.AddedAt != t { // Senderliste: Reihenfolge über die Zeit (neueste zuerst = Platz 1)
			it.AddedAt, f.MTime = t, t
			changed = true
		}
		// Angaben der Mediathek; nur eine von Hand zugeordnete Folge behält
		// ihre (fremden) Metadaten – nicht bei Senderlisten (Logo als Bild).
		if m := it.Meta; m == nil || (!m.Locked || e.List) && (m.Source != "mediathek" || m.Summary != meta.Summary ||
			m.Runtime != meta.Runtime || m.Released != meta.Released || m.Backdrop != meta.Backdrop) {
			it.Meta = meta
			changed = true
		}
		if e.List && (f.Probe == nil || f.Probe.Duration != e.Duration) {
			// Senderliste: Laufzeit nur aus der Liste (eine frühere Analyse
			// des Livestreams meldete z.B. ein paar Sekunden)
			f.Probe = &Probe{Container: remoteContainer(e.URL), Duration: e.Duration}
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
	if ix.orderListsLocked(order) {
		changed = true
	}
	if ix.numberMediathekLocked(lib, loaded) {
		changed = true
	}
	if ix.dropLiveShowMetaLocked() {
		changed = true
	}
	if changed {
		_ = ix.saveLocked()
	}
	return added, removed
}

// liveShowsLocked: Serien nur aus Sendern (Senderlisten, Livestreams der
// Mediathek) – Name frei gewählt („Arte“, „Live-TV“), eine Suche fände
// fremde Serien („Phoenix Runde“ statt phoenix).
func (ix *Index) liveShowsLocked() map[int]bool {
	live, other := map[int]bool{}, map[int]bool{}
	for _, f := range ix.data.Files {
		if it := ix.data.Items[f.ItemID]; it != nil && it.ShowID != 0 {
			if f.Remote != nil && (f.Remote.List || f.IsLive()) {
				live[it.ShowID] = true
			} else {
				other[it.ShowID] = true
			}
		}
	}
	for id := range other {
		delete(live, id)
	}
	return live
}

// dropLiveShowMetaLocked: früher gefundene Metadaten solcher Serien
// entfernen (nicht von Hand zugeordnete).
func (ix *Index) dropLiveShowMetaLocked() bool {
	changed := false
	for id := range ix.liveShowsLocked() {
		if s := ix.data.Shows[id]; s != nil && s.Meta != nil && !s.Meta.Locked {
			s.Meta = nil
			changed = true
		}
	}
	return changed
}

// orderListsLocked: Sender einer Senderliste bekommen ihren Platz in der Liste
// als Folge (auch nach dem Ersetzen der Liste mit neuer Reihenfolge). Ist ein
// Platz durch eine fremde Folge belegt (gleichnamige Serie), gilt der nächste
// freie.
func (ix *Index) orderListsLocked(want map[string][2]int) bool {
	var its []*Item
	var nums [][2]int
	for p, n := range want {
		f := ix.data.Files[ix.byPath[p]]
		if f == nil {
			continue
		}
		if it := ix.data.Items[f.ItemID]; it != nil && (it.Season != n[0] || it.Episode != n[1]) {
			its, nums = append(its, it), append(nums, n)
		}
	}
	if len(its) == 0 {
		return false
	}
	for _, it := range its {
		if ix.byKey[itemKey(it)] == it.ID {
			delete(ix.byKey, itemKey(it))
		}
	}
	for i, it := range its {
		it.Season, it.Episode = nums[i][0], nums[i][1]
		for {
			if _, taken := ix.byKey[itemKey(it)]; !taken {
				break
			}
			it.Episode++
		}
		ix.byKey[itemKey(it)] = it.ID
	}
	return true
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

// MediathekImageCount: Sendungen mit Vorschaubild je Abo.
func (ix *Index) MediathekImageCount() map[string]int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := map[string]int{}
	for _, f := range ix.data.Files {
		if f.Remote != nil && f.Remote.Image != "" {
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
	Abo     string
	Time    int64
	// Senderliste: Logo statt Sendungsseite – tvg-logo aus der Liste (kann
	// fehlen), Sendername und Adresse (Picon des Receivers)
	List  bool
	Logo  string
	Title string
	URL   string
	// Livestream der TV-Mediathek: Senderlogo nach Titel bzw. Sender statt
	// des Bildes der Sendungsseite; Image = bisheriges Bild (bleibt, solange
	// kein Logo gefunden wird)
	Live    bool
	Channel string
	Image   string
}

// LiveLogoSuffix: Kennzeichen der Senderlogos von Livestreams der
// TV-Mediathek im Dateinamen (unterscheidet sie vom Bild der Sendungsseite
// früherer Versionen).
const LiveLogoSuffix = "-senderlogo"

// LiveLogo: Bild ist ein Senderlogo eines Livestreams (siehe LiveLogoSuffix).
func LiveLogo(p string) bool {
	return strings.Contains(filepath.Base(p), LiveLogoSuffix)
}

// MediathekImageTargets: Folgen ohne Vorschaubild, neueste zuerst. Ohne Bild
// gebliebene Seiten werden erst nach retry erneut gefragt.
// listRetry: dasselbe für Senderlogos der Senderlisten (0 = sofort erneut).
func (ix *Index) MediathekImageTargets(retry, listRetry time.Duration) []MediathekImage {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	var out []MediathekImage
	for _, f := range ix.data.Files {
		r := f.Remote
		if r == nil {
			continue
		}
		live := !r.List && f.IsLive()
		if r.Website == "" && r.Logo == "" && !r.List && !live {
			continue
		}
		wait := retry
		if r.List || live {
			wait = listRetry // Senderlogos: bald erneut versuchen (Receiver aus, Netz)
		}
		recent := r.ImageAt > 0 && time.Since(time.Unix(r.ImageAt, 0)) < wait
		switch {
		case r.Image != "" && ValidImage(r.Image) && (!live || LiveLogo(r.Image)):
			continue
		case live && r.Image != "" && ValidImage(r.Image) && recent: // noch ohne Logo
			continue
		case r.Image == "" && recent:
			continue
		}
		name := strings.ReplaceAll(strings.TrimPrefix(f.Path, MediathekFolder+"/"), "/", "-")
		t := MediathekImage{FileID: f.ID, Name: name, Website: r.Website, Logo: r.Logo, Abo: r.Abo, Time: f.MTime, List: r.List, URL: r.URL,
			Live: live}
		if live {
			t.Image = r.Image
		}
		if it := ix.data.Items[f.ItemID]; it != nil {
			t.Title, t.Channel = it.Title, it.Channel
		}
		out = append(out, t)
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
		// Senderliste: das Logo gilt immer (keine fremden Metadaten)
		if it := ix.data.Items[f.ItemID]; it != nil && it.Meta != nil && (it.Meta.Source == "mediathek" || r.List) {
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
		if sh.ChannelBackdrop != "" {
			out[sh.ChannelBackdrop] = true
		}
		if sh.ChannelLogo != "" {
			out[sh.ChannelLogo] = true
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
	vod := map[int]bool{} // Serie mit Sendungen (nicht nur Livestreams)
	for _, f := range ix.data.Files {
		it := ix.data.Items[f.ItemID]
		if it == nil {
			continue
		}
		if !f.IsLive() {
			vod[it.ShowID] = true
		}
		if f.Remote == nil || f.Remote.Website == "" || f.IsLive() {
			continue
		}
		byShow[it.ShowID] = append(byShow[it.ShowID], f)
	}
	var out []MediathekShow
	for id, fs := range byShow {
		sh := ix.data.Shows[id]
		// Serien nur aus Livestreams: Senderlogo (listPosters), nicht das Bild
		// der Seite (zeigt oft die laufende Sendung)
		if sh == nil || !vod[id] || sh.PosterPath() != "" || sh.ChannelPosterAt > 0 && time.Since(time.Unix(sh.ChannelPosterAt, 0)) < retry {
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

// ListShowPoster: Serie einer Senderliste (oder nur aus Livestreams der
// TV-Mediathek) – Logos der ersten Sender für Plakat und Banner, soweit die
// Serie keine eigenen hat (hochgeladen, Metadaten).
type ListShowPoster struct {
	ShowID          int
	Logos           []string // Vorschaubilder der ersten Sender mit Logo, in Listenfolge
	Poster          bool     // Plakat aus den Logos nötig
	Backdrop        bool     // Banner aus den Logos nötig
	CurrentPoster   string   // bisheriges Plakat (ChannelPoster)
	CurrentBackdrop string   // bisheriges Banner (ChannelBackdrop)
	// Serie nur aus Livestreams der TV-Mediathek: ein Logo statt mehrerer –
	// das zum Namen der Serie („ARD Live“ → ARD), sonst das des ersten Senders
	Live        bool
	Title       string   // Name der Serie
	Names       []string // Titel und Sender der Livestreams (Prüfung des Namens)
	CurrentLogo string   // bisheriges Logo zum Namen (ChannelLogo)
}

// ListShowPosters: Serien aus Senderlisten bzw. nur aus Livestreams der
// TV-Mediathek, die Plakat oder Banner aus den Logos bekommen (höchstens max
// Logos je Serie).
func (ix *Index) ListShowPosters(max int) []ListShowPoster {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	type ep struct {
		n     int
		image string
	}
	eps, other, lists := map[int][]ep{}, map[int]bool{}, map[int]bool{}
	names := map[int][]string{}
	for _, f := range ix.data.Files {
		it := ix.data.Items[f.ItemID]
		if it == nil || it.ShowID == 0 {
			continue
		}
		live := f.Remote != nil && !f.Remote.List && f.IsLive() // Livestream der TV-Mediathek
		if f.Remote == nil || !f.Remote.List && !live {
			other[it.ShowID] = true
			continue
		}
		img := f.Remote.Image
		if live && !LiveLogo(img) { // noch das Bild der Sendungsseite
			img = ""
		}
		if f.Remote.List {
			lists[it.ShowID] = true
		} else {
			names[it.ShowID] = append(names[it.ShowID], it.Title, it.Channel)
		}
		eps[it.ShowID] = append(eps[it.ShowID], ep{it.Episode, img})
	}
	var out []ListShowPoster
	for id, es := range eps {
		sh := ix.data.Shows[id]
		if sh == nil || other[id] {
			continue
		}
		t := ListShowPoster{ShowID: id, CurrentPoster: sh.ChannelPoster, CurrentBackdrop: sh.ChannelBackdrop,
			Live: !lists[id], Title: sh.Title, Names: names[id], CurrentLogo: sh.ChannelLogo,
			Poster: !(sh.CustomPoster != "" && ValidImage(sh.CustomPoster) || sh.Poster != "" && ValidImage(sh.Poster) ||
				sh.Meta != nil && ValidImage(sh.Meta.Poster)),
			Backdrop: !(sh.CustomBackdrop != "" && ValidImage(sh.CustomBackdrop) || sh.Meta != nil && ValidImage(sh.Meta.Backdrop))}
		if !t.Poster && !t.Backdrop {
			continue
		}
		sort.Slice(es, func(i, j int) bool { return es[i].n < es[j].n })
		for _, e := range es {
			if len(t.Logos) < max && e.image != "" && ValidImage(e.image) {
				t.Logos = append(t.Logos, e.image)
			}
		}
		if len(t.Logos) > 0 || t.Live { // Livestreams: auch ohne Logo (altes Bild der Seite weg)
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ShowID < out[j].ShowID })
	return out
}

// SetShowChannelLogo merkt sich das Senderlogo zum Namen einer Serie nur aus
// Livestreams.
func (ix *Index) SetShowChannelLogo(id int, p string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if sh := ix.data.Shows[id]; sh != nil && sh.ChannelLogo != p {
		sh.ChannelLogo = p
		_ = ix.saveLocked()
	}
}

// SetShowChannelBackdrop merkt sich das Banner aus den Senderlogos.
func (ix *Index) SetShowChannelBackdrop(id int, p string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if sh := ix.data.Shows[id]; sh != nil {
		sh.ChannelBackdrop = p
		_ = ix.saveLocked()
	}
}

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
