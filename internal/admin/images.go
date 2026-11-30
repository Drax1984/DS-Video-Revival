package admin

// Cover und Banner von Hand (Weboberfläche → Mediathek → Titel → Bilder):
// Hochgeladene Bilder haben Vorrang vor lokalen Bildern und Metadaten und
// gelten in allen Apps (DS video, Jellyfin, Weboberfläche). Gespeichert unter
// <Datenordner>/images/custom. FFmpeg bringt sie auf das Format, in dem die
// Apps sie zeigen (Cover 2:3, Banner 16:9): Cover bleiben ganz sichtbar, die
// Ränder füllt das Bild selbst unscharf (die Apps schnitten sonst z.B. von
// einem quadratischen Logo Teile ab); Banner füllen den Platz ganz (skaliert
// und mittig beschnitten). Ohne FFmpeg nur JPEG/PNG unverändert.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // Format erkennen
	_ "image/jpeg" // Format erkennen
	_ "image/png"  // Format erkennen
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dsvideorevival/internal/auth"
	"dsvideorevival/internal/library"
)

const maxImageUpload = 25 << 20

// imageSize: Zielformat je Bildart (Cover 2:3, Banner 16:9).
var imageSize = map[string][2]int{"poster": {1000, 1500}, "backdrop": {1920, 1080}}

// customImage: POST lädt ein Bild hoch (Rumpf = Bilddatei), DELETE setzt es
// zurück. Parameter: kind (movie, tvshow, home_video, tv_record), id,
// type (poster | backdrop).
func (h *Handler) customImage(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	kind, typ := q.Get("kind"), q.Get("type")
	id, _ := strconv.Atoi(q.Get("id"))
	if imageSize[typ][0] == 0 || id <= 0 || !map[string]bool{"movie": true, "tvshow": true, "home_video": true, "tv_record": true}[kind] {
		jsonErr(w, http.StatusBadRequest, "Ungültige Angaben")
		return
	}
	label := map[string]string{"poster": "Cover", "backdrop": "Banner"}[typ]
	switch r.Method {
	case http.MethodPost:
		b, err := io.ReadAll(io.LimitReader(r.Body, maxImageUpload+1))
		if err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(b) > maxImageUpload {
			jsonErr(w, http.StatusRequestEntityTooLarge, "Bild zu groß (höchstens 25 MB)")
			return
		}
		if !h.imageTargetExists(kind, id) {
			http.NotFound(w, r)
			return
		}
		if h.S.Cfg().DataDir == "" {
			jsonErr(w, http.StatusInternalServerError, "Datenordner unbekannt")
			return
		}
		dir := filepath.Join(h.S.Cfg().DataDir, "images", "custom")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		ffmpeg := ""
		if h.S.HLS != nil {
			ffmpeg = h.S.HLS.FFmpeg
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		// Zeitstempel im Namen: neue Datei → neue Änderungszeit, die Apps laden neu.
		base := filepath.Join(dir, fmt.Sprintf("%s-%d-%s-%d", kind, id, typ, time.Now().UnixNano()))
		path, err := storeCustomImage(ctx, ffmpeg, b, base, typ)
		if err != nil {
			jsonErr(w, http.StatusUnsupportedMediaType, err.Error())
			return
		}
		old, ok := h.S.Lib.SetCustomImage(kind, id, typ, path)
		if !ok {
			_ = os.Remove(path)
			http.NotFound(w, r)
			return
		}
		removeCustomImage(dir, old)
		log.Printf("admin: %s für %s %d hochgeladen (%s)", label, kind, id, sess.Account)
	case http.MethodDelete:
		old, ok := h.S.Lib.SetCustomImage(kind, id, typ, "")
		if !ok {
			http.NotFound(w, r)
			return
		}
		removeCustomImage(filepath.Join(h.S.Cfg().DataDir, "images", "custom"), old)
		log.Printf("admin: %s für %s %d zurückgesetzt (%s)", label, kind, id, sess.Account)
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "POST oder DELETE")
		return
	}
	poster, backdrop := h.imagePaths(kind, id)
	writeJSON(w, map[string]any{"ok": true, "poster": imgURL(kind, id, "poster", poster), "backdrop": imgURL(kind, id, "backdrop", backdrop)})
}

func (h *Handler) imageTargetExists(kind string, id int) bool {
	if kind == "tvshow" {
		_, ok := h.S.Lib.Show(id)
		return ok
	}
	it, ok := h.S.Lib.Item(id)
	return ok && it.Kind == kind
}

func (h *Handler) imagePaths(kind string, id int) (poster, backdrop string) {
	if kind == "tvshow" {
		sh, _ := h.S.Lib.Show(id)
		return sh.PosterPath(), sh.BackdropPath()
	}
	it, _ := h.S.Lib.Item(id)
	return it.PosterPath(), it.BackdropPath()
}

// removeCustomImage löscht ein früher hochgeladenes Bild (nur im eigenen Ordner).
func removeCustomImage(dir, p string) {
	if p != "" && filepath.Dir(p) == filepath.Clean(dir) {
		_ = os.Remove(p)
		_ = os.Remove(library.AppBackdropVariant(p))
	}
}

// appBackdropFilter: Fassung eines 16:9-Banners für die DS-video-Apps im
// Format des Bannerfelds der iOS-App (1392×1080, etwa 1,29:1) –
// das ganze Banner in voller Breite in der Mitte, oben und unten das Bild
// selbst unscharf (siehe library.AppBackdropVariant).
const appBackdropFilter = "split[a][b];[a]scale=1392:1080:force_original_aspect_ratio=increase,crop=1392:1080,boxblur=20:3[bg];" +
	"[b]scale=1392:-2[fg];[bg][fg]overlay=0:(H-h)/2,setsar=1"

// storeAppBackdrop legt zur Banner-Datei p die Fassung für die Apps an.
func storeAppBackdrop(ctx context.Context, ffmpeg, p string) {
	dst := library.AppBackdropVariant(p)
	tmp := strings.TrimSuffix(dst, ".jpg") + ".tmp.jpg"
	out, err := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-i", p,
		"-filter_complex", appBackdropFilter, "-frames:v", "1", "-update", "1", "-q:v", "3", tmp).CombinedOutput()
	if err != nil || !library.ValidImage(tmp) {
		_ = os.Remove(tmp)
		log.Printf("admin: Banner-Fassung für die Apps nicht erstellt: %v %s", err, strings.TrimSpace(string(out)))
		return
	}
	_ = os.Rename(tmp, dst)
}

// fitTolerance: bis zu welcher Abweichung vom Zielformat nur skaliert und
// beschnitten wird (formatfüllend). Cover sollen ganz sichtbar bleiben (4 %),
// Banner den ganzen Platz füllen – nur sehr breite oder hohe Bilder (über
// 35 %, z.B. ein Logo-Streifen) stehen ganz in der Mitte.
var fitTolerance = map[string]float64{"poster": 0.04, "backdrop": 0.35}

// fitFilter: FFmpeg-Filter für das Zielformat w×h. Innerhalb der Toleranz
// (bzw. bei Bannern mit unbekannter Größe) wird nur skaliert und mittig
// beschnitten; sonst steht das ganze Bild in der Mitte, dahinter das Bild
// selbst formatfüllend und unscharf (wie bei den Plakaten der TV-Mediatheken).
func fitFilter(typ string, w, h, srcW, srcH int) string {
	crop := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1", w, h, w, h)
	if srcW > 0 && srcH > 0 {
		r := float64(srcW*h) / float64(srcH*w)
		if tol := fitTolerance[typ]; r >= 1/(1+tol) && r <= 1+tol {
			return crop
		}
	} else if typ == "backdrop" {
		return crop
	}
	return fmt.Sprintf("split[a][b];[a]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,boxblur=20:3[bg];"+
		"[b]scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2[fg];[bg][fg]overlay=(W-w)/2:(H-h)/2,setsar=1",
		w, h, w, h, w, h)
}

// storeCustomImage speichert das Bild im Zielformat als base+".jpg" (FFmpeg)
// bzw. ohne FFmpeg als JPEG/PNG unverändert. Liefert den Pfad.
func storeCustomImage(ctx context.Context, ffmpeg string, b []byte, base, typ string) (string, error) {
	size := imageSize[typ]
	cfg, format, decErr := image.DecodeConfig(bytes.NewReader(b))
	if ffmpeg != "" {
		src, dst := base+".src.tmp", base+".tmp.jpg"
		if err := os.WriteFile(src, b, 0o640); err != nil {
			return "", err
		}
		defer os.Remove(src)
		cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-i", src,
			"-filter_complex", fitFilter(typ, size[0], size[1], cfg.Width, cfg.Height), "-frames:v", "1", "-update", "1", "-q:v", "3", dst)
		out, err := cmd.CombinedOutput()
		if err == nil && library.ValidImage(dst) {
			if err := os.Rename(dst, base+".jpg"); err != nil {
				return "", err
			}
			if typ == "backdrop" {
				storeAppBackdrop(ctx, ffmpeg, base+".jpg")
			}
			return base + ".jpg", nil
		}
		_ = os.Remove(dst)
		if decErr != nil {
			log.Printf("admin: Bild nicht lesbar: %v %s", err, strings.TrimSpace(string(out)))
			return "", errors.New("Bild nicht lesbar – bitte JPEG, PNG oder WebP verwenden")
		}
	}
	var ext string
	switch {
	case decErr != nil:
		return "", errors.New("Bild nicht lesbar – bitte JPEG oder PNG verwenden")
	case format == "jpeg":
		ext = ".jpg"
	case format == "png":
		ext = ".png"
	default:
		return "", errors.New("Bildformat ohne FFmpeg nicht nutzbar – bitte JPEG oder PNG verwenden")
	}
	tmp := base + ".tmp" + ext
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return "", err
	}
	return base + ext, os.Rename(tmp, base+ext)
}

// NormalizeCustomImages bringt früher hochgeladene Cover und Banner, die
// noch nicht im Zielformat sind (vor 0.6.9-0006 nur verkleinert), einmalig
// ins Zielformat und legt fehlende Banner-Fassungen für die Apps an. Läuft
// beim Start im Hintergrund; ohne FFmpeg nichts.
func (h *Handler) NormalizeCustomImages(ctx context.Context) {
	if h.S.HLS == nil || h.S.HLS.FFmpeg == "" || h.S.Cfg().DataDir == "" {
		return
	}
	type target struct {
		kind string
		id   int
		typ  string
		path string
	}
	var todo []target
	add := func(kind string, id int, poster, backdrop string) {
		for typ, p := range map[string]string{"poster": poster, "backdrop": backdrop} {
			// Banner ohne Fassung für die Apps (vor 0.6.9-0009) ebenfalls neu
			// anlegen – neue Datei, damit die Apps das Bild neu laden.
			if p != "" && (!inFormat(p, imageSize[typ]) || typ == "backdrop" && !library.ValidImage(library.AppBackdropVariant(p))) {
				todo = append(todo, target{kind, id, typ, p})
			}
		}
	}
	items, _ := h.S.Lib.Items(library.Query{})
	for _, it := range items {
		add(it.Kind, it.ID, it.CustomPoster, it.CustomBackdrop)
	}
	shows, _ := h.S.Lib.Shows(nil, 0, 0)
	for _, sh := range shows {
		add("tvshow", sh.ID, sh.CustomPoster, sh.CustomBackdrop)
	}
	dir := filepath.Join(h.S.Cfg().DataDir, "images", "custom")
	for _, t := range todo {
		b, err := os.ReadFile(t.path)
		if err != nil {
			continue
		}
		base := filepath.Join(dir, fmt.Sprintf("%s-%d-%s-%d", t.kind, t.id, t.typ, time.Now().UnixNano()))
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		p, err := storeCustomImage(cctx, h.S.HLS.FFmpeg, b, base, t.typ)
		cancel()
		if err != nil {
			log.Printf("admin: %s von %s %d nicht umgewandelt: %v", t.typ, t.kind, t.id, err)
			continue
		}
		if old, ok := h.S.Lib.SetCustomImage(t.kind, t.id, t.typ, p); ok {
			removeCustomImage(dir, old)
			log.Printf("admin: %s von %s %d ins Format %dx%d gebracht", map[string]string{"poster": "Cover", "backdrop": "Banner"}[t.typ],
				t.kind, t.id, imageSize[t.typ][0], imageSize[t.typ][1])
		} else {
			_ = os.Remove(p)
		}
	}
}

// inFormat: Bild hat genau das Zielformat (bzw. ist nicht lesbar – dann nichts tun).
func inFormat(p string, size [2]int) bool {
	f, err := os.Open(p)
	if err != nil {
		return true
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	return err != nil || cfg.Width == size[0] && cfg.Height == size[1]
}
