package library

import "strings"

// FileRef: Datei mit Pfad und Laufzeit (für Übernahmen aus Video Station).
type FileRef struct {
	ID       int
	Path     string
	Duration float64
}

// FileRefs: alle Dateien.
func (ix *Index) FileRefs() []FileRef {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := make([]FileRef, 0, len(ix.data.Files))
	for _, f := range ix.data.Files {
		r := FileRef{ID: f.ID, Path: f.Path}
		if f.Probe != nil {
			r.Duration = f.Probe.Duration
		}
		out = append(out, r)
	}
	return out
}

// ImportWatch übernimmt eine Wiedergabeposition. Das Konto wird ohne Groß-/
// Kleinschreibung einem vorhandenen zugeordnet (Anmeldung „MaxM“ oder
// „maxm“). Vorhandene neuere Positionen bleiben, außer overwrite.
func (ix *Index) ImportWatch(account string, fileID, pos int, at int64, overwrite bool) bool {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	f := ix.data.Files[fileID]
	if f == nil || pos <= 0 {
		return false
	}
	key := account
	for k := range ix.data.Watch {
		if k != "" && strings.EqualFold(k, account) {
			key = k
			break
		}
	}
	m := ix.data.Watch[key]
	if m == nil {
		m = map[int]WatchState{}
		ix.data.Watch[key] = m
	}
	if old, ok := m[fileID]; ok && !overwrite && old.UpdatedAt >= at {
		return false
	}
	m[fileID] = WatchState{Position: pos, UpdatedAt: at}
	_ = ix.saveLocked()
	return true
}
