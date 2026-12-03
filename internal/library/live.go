package library

import (
	"fmt"
	"strings"
	"time"
)

// Laufendes Programm der Livesender (Senderlisten, Livestreams der
// TV-Mediathek): nur im Speicher, regelmäßig neu geladen (mediathek.epg).

// LiveNow: laufende Sendung eines Livesenders.
type LiveNow struct {
	Title, Subtitle, Text string
	Start, End            int64 // Unix-Sekunden
	NextTitle             string
	NextStart             int64
	Image                 string // Bild der Sendung (nur Livestreams der TV-Mediathek), lokal
	Poster                string // dasselbe hochkant (Cover der Serie)
	Source                string // „ARD“, „ZDF“, „Receiver“
	Show                  int    // Serie, die nur aus diesem Sender besteht (zeigt die Sendung auch)
}

// SetLiveNow merkt sich die laufende Sendung einer Folge (leere Sendung =
// löschen).
func (ix *Index) SetLiveNow(itemID int, n LiveNow) {
	ix.liveMu.Lock()
	defer ix.liveMu.Unlock()
	if ix.live == nil {
		ix.live = map[int]LiveNow{}
	}
	if n.Title == "" {
		delete(ix.live, itemID)
		return
	}
	ix.live[itemID] = n
}

// LiveNow: laufende Sendung (ok nur, solange sie läuft – mit einer Minute
// Nachlauf, bis die nächste geladen ist).
func (ix *Index) LiveNow(itemID int) (LiveNow, bool) {
	ix.liveMu.RLock()
	n, ok := ix.live[itemID]
	ix.liveMu.RUnlock()
	now := time.Now().Unix()
	if !ok || n.Start > now+60 || n.End > 0 && n.End+60 < now {
		return LiveNow{}, false
	}
	return n, true
}

// LiveImage: Bild der laufenden Sendung, falls vorhanden und gültig.
func (ix *Index) LiveImage(itemID int) string {
	if n, ok := ix.LiveNow(itemID); ok && n.Image != "" && ValidImage(n.Image) {
		return n.Image
	}
	return ""
}

// ShowLiveNow: laufende Sendung einer Serie, die nur aus einem Livestream
// besteht (z.B. Abo „Arte“) – Beschreibung, Cover und Banner der Serie.
func (ix *Index) ShowLiveNow(showID int) (LiveNow, bool) {
	if showID == 0 {
		return LiveNow{}, false
	}
	item := 0
	ix.liveMu.RLock()
	for id, n := range ix.live {
		if n.Show == showID {
			item = id
			break
		}
	}
	ix.liveMu.RUnlock()
	if item == 0 {
		return LiveNow{}, false
	}
	return ix.LiveNow(item)
}

// ShowLiveImage: Cover (backdrop=false) bzw. Banner der laufenden Sendung
// einer solchen Serie, falls vorhanden und gültig.
func (ix *Index) ShowLiveImage(showID int, backdrop bool) string {
	n, ok := ix.ShowLiveNow(showID)
	if !ok {
		return ""
	}
	p := n.Poster
	if backdrop {
		p = n.Image
	}
	if p != "" && ValidImage(p) {
		return p
	}
	return ""
}

// LiveImageFiles: Bilder, die noch gebraucht werden (alle gemerkten).
func (ix *Index) LiveImageFiles() map[string]bool {
	ix.liveMu.RLock()
	defer ix.liveMu.RUnlock()
	out := map[string]bool{}
	for _, n := range ix.live {
		for _, p := range []string{n.Image, n.Poster} {
			if p != "" {
				out[p] = true
			}
		}
	}
	return out
}

// Summary: Beschreibung für die Apps – „Jetzt 20:15–21:45: Titel“, Untertitel,
// Text, „Danach 21:45: Titel“.
func (n LiveNow) Summary() string {
	clock := func(t int64) string { return time.Unix(t, 0).Format("15:04") }
	var b strings.Builder
	b.WriteString("Jetzt")
	if n.Start > 0 {
		b.WriteString(" " + clock(n.Start))
		if n.End > 0 {
			b.WriteString("–" + clock(n.End))
		}
	}
	b.WriteString(": " + n.Title)
	if n.Subtitle != "" && n.Subtitle != n.Title {
		b.WriteString("\n" + n.Subtitle)
	}
	if t := strings.TrimSpace(n.Text); t != "" && t != n.Subtitle {
		b.WriteString("\n\n" + t)
	}
	if n.NextTitle != "" {
		b.WriteString("\n\n")
		if n.NextStart > 0 {
			b.WriteString(fmt.Sprintf("Danach %s: %s", clock(n.NextStart), n.NextTitle))
		} else {
			b.WriteString("Danach: " + n.NextTitle)
		}
	}
	return b.String()
}

// LiveTarget: Livesender, dessen Programm geladen wird.
type LiveTarget struct {
	ItemID  int
	Abo     string
	Title   string // Name des Senders bzw. Titel des Livestreams
	Channel string // Sender laut Mediathek
	URL     string
	List    bool // aus einer Senderliste (Bild bleibt das Logo)
	ShowID  int
	Single  bool // einzige Folge der Serie (Serie zeigt die laufende Sendung)
}

// LiveTargets: alle Livesender (Senderlisten und Livestreams der Mediathek).
func (ix *Index) LiveTargets() []LiveTarget {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	per := map[int]int{} // Folgen je Serie
	for _, it := range ix.data.Items {
		if it.ShowID != 0 {
			per[it.ShowID]++
		}
	}
	var out []LiveTarget
	for _, f := range ix.data.Files {
		if f.Remote == nil || !f.IsLive() {
			continue
		}
		it := ix.data.Items[f.ItemID]
		if it == nil {
			continue
		}
		out = append(out, LiveTarget{ItemID: it.ID, Abo: f.Remote.Abo, Title: it.Title, Channel: it.Channel, URL: f.Remote.URL,
			List: f.Remote.List, ShowID: it.ShowID, Single: it.ShowID != 0 && per[it.ShowID] == 1})
	}
	return out
}

// SetRemoteResolution: Auflösung eines Livestreams der Mediathek (aus der
// Übersichtsliste des Senders) – für die Anzeige „Auflösung“.
func (ix *Index) SetRemoteResolution(itemID, w, h int) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	it := ix.data.Items[itemID]
	if it == nil {
		return
	}
	changed := false
	for _, id := range it.FileIDs {
		f := ix.data.Files[id]
		if f == nil || f.Remote == nil {
			continue
		}
		p := Probe{}
		if f.Probe != nil {
			p = *f.Probe
		}
		if p.Width == w && p.Height == h {
			continue
		}
		p.Width, p.Height = w, h
		f.Probe = &p
		changed = true
	}
	if changed {
		_ = ix.saveLocked()
	}
}
