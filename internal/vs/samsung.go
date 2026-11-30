package vs

// DS video für Samsung-TV (Tizen-Web-App, z.B. Smart Monitor M5): User-Agent
// des Fernsehers statt „DS video“, Methodennamen teils groß, Datei-IDs als
// Zeichenkette, Bilder nacheinander geladen (Abbruch beim ersten Fehler).
// Belegt aus Mitschnitten von DS video 10.7.0 (Tizen 5.5).

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"strings"
	"sync"
)

// isSamsungTV: Anfrage der Samsung-TV-App (auch Bilder, die ohne Origin kommen).
func isSamsungTV(r *http.Request) bool {
	ua := r.UserAgent()
	return strings.Contains(ua, "SMART-TV") || strings.Contains(ua, "Tizen")
}

var (
	placeholderOnce sync.Once
	placeholderJPEG []byte
)

// placeholderPoster: neutrales Plakat (2:3, dunkelgrau) für Titel ohne Bild.
func placeholderPoster() []byte {
	placeholderOnce.Do(func() {
		img := image.NewRGBA(image.Rect(0, 0, 200, 300))
		bg, edge := color.RGBA{0x2a, 0x2f, 0x38, 0xff}, color.RGBA{0x3a, 0x40, 0x4c, 0xff}
		for y := 0; y < 300; y++ {
			for x := 0; x < 200; x++ {
				c := bg
				if x < 4 || y < 4 || x >= 196 || y >= 296 {
					c = edge
				}
				img.Set(x, y, c)
			}
		}
		var b bytes.Buffer
		_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 80})
		placeholderJPEG = b.Bytes()
	})
	return placeholderJPEG
}
