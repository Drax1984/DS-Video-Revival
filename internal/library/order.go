package library

import (
	"errors"
	"sort"
)

// Reihenfolge der Folgen einer TV-Mediathek-Serie von Hand (Weboberfläche):
// Staffel/Folge setzen oder eine Folge in ihrer Staffel nach oben/unten
// schieben. Die festgelegten Plätze überstehen jeden Abgleich (Pin, siehe
// applyPins), bis die Reihenfolge der Serie zurückgesetzt wird.

// Pin: von Hand festgelegter Platz (Staffel/Folge).
type Pin struct {
	Season  int `json:"s"`
	Episode int `json:"e"`
}

var (
	ErrNotOrderable = errors.New("nur Folgen einer TV-Mediathek (keine Senderliste, kein Livestream)")
	ErrPlace        = errors.New("Staffel 0–9999, Folge 1–9999")
)

// orderableLocked: Folge einer TV-Mediathek (Abo), weder Senderliste noch
// Livestream.
func (ix *Index) orderableLocked(it *Item) bool {
	if it == nil || it.Kind != "episode" || len(it.FileIDs) == 0 {
		return false
	}
	f := ix.data.Files[it.FileIDs[0]]
	return f != nil && f.Remote != nil && !f.Remote.List && !f.IsLive()
}

// Orderable: Staffel/Folge dieser Folge lassen sich von Hand ändern.
func (ix *Index) Orderable(id int) bool {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.orderableLocked(ix.data.Items[id])
}

// SetPlace setzt eine Folge auf Staffel/Folge; ist der Platz belegt, rücken
// die folgenden Folgen dieser Staffel eine Nummer weiter (bis zur nächsten
// Lücke).
func (ix *Index) SetPlace(id, season, episode int) error {
	if season < 0 || season > 9999 || episode < 1 || episode > 9999 {
		return ErrPlace
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	it := ix.data.Items[id]
	if !ix.orderableLocked(it) {
		return ErrNotOrderable
	}
	if it.Season == season && it.Episode == episode {
		return nil
	}
	var later []*Item
	for _, o := range ix.data.Items {
		if o.ID == it.ID || o.Kind != "episode" || o.ShowID != it.ShowID || o.Season != season || o.Episode < episode {
			continue
		}
		if !ix.orderableLocked(o) {
			return errors.New("dieser Platz gehört einem Livestream")
		}
		later = append(later, o)
	}
	sort.Slice(later, func(i, j int) bool { return later[i].Episode < later[j].Episode })
	next := episode + 1
	for _, o := range later {
		if o.Episode >= next { // Lücke: der Rest bleibt
			break
		}
		if next > 9999 {
			return ErrPlace
		}
		o.Pin = &Pin{Season: season, Episode: next}
		next++
	}
	it.Pin = &Pin{Season: season, Episode: episode}
	ix.renumberLocked(it)
	return ix.saveLocked()
}

// MoveEpisode schiebt eine Folge in ihrer Staffel eine Stelle nach oben
// (dir < 0, kleinere Folgennummer) oder unten; sie tauscht dabei den Platz mit
// der Nachbarfolge. false: schon ganz oben bzw. unten.
func (ix *Index) MoveEpisode(id, dir int) (bool, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	it := ix.data.Items[id]
	if !ix.orderableLocked(it) {
		return false, ErrNotOrderable
	}
	var nb *Item
	for _, o := range ix.data.Items {
		if o.ID == it.ID || o.Kind != "episode" || o.ShowID != it.ShowID || o.Season != it.Season || !ix.orderableLocked(o) {
			continue
		}
		if dir < 0 && o.Episode < it.Episode && (nb == nil || o.Episode > nb.Episode) ||
			dir > 0 && o.Episode > it.Episode && (nb == nil || o.Episode < nb.Episode) {
			nb = o
		}
	}
	if nb == nil {
		return false, nil
	}
	it.Pin, nb.Pin = &Pin{Season: nb.Season, Episode: nb.Episode}, &Pin{Season: it.Season, Episode: it.Episode}
	ix.renumberLocked(it)
	return true, ix.saveLocked()
}

// ResetOrder: alle von Hand festgelegten Plätze der Serie aufheben (wieder
// automatisch). false: es gab keine.
func (ix *Index) ResetOrder(showID int) (bool, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	var any *Item
	for _, it := range ix.data.Items {
		if it.ShowID == showID && it.Kind == "episode" && it.Pin != nil {
			it.Pin = nil
			any = it
		}
	}
	if any == nil {
		return false, nil
	}
	ix.renumberLocked(any)
	return true, ix.saveLocked()
}

// HasPins: Serie mit von Hand festgelegten Plätzen.
func (ix *Index) HasPins(showID int) bool {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	for _, it := range ix.data.Items {
		if it.ShowID == showID && it.Kind == "episode" && it.Pin != nil {
			return true
		}
	}
	return false
}

// renumberLocked: Nummern der Mediathek neu vergeben (alle Abos gelten als
// geladen – es geht nur um die vorhandenen Folgen).
func (ix *Index) renumberLocked(it *Item) {
	loaded := map[string]bool{}
	for _, f := range ix.data.Files {
		if f.Remote != nil {
			loaded[f.Remote.Abo] = true
		}
	}
	ix.numberMediathekLocked(it.LibraryID, loaded)
}
