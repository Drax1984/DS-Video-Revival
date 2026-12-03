package vs

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"log"
	"os"
	"path/filepath"
)

// listPlaceholder: Bild für Sender einer Senderliste ohne Logo (960×540,
// dunkel wie die Logobilder, angedeuteter Fernseher). Einmal erzeugt; leer,
// wenn es sich nicht ablegen lässt.
func (s *Server) listPlaceholder() string {
	s.placeholderOnce.Do(func() {
		dir := s.CacheDir
		if dir == "" {
			dir = os.TempDir()
		}
		p := filepath.Join(dir, "sender-ohne-logo.jpg")
		if _, err := os.Stat(p); err == nil {
			s.placeholder = p
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, 960, 540))
		fill := func(x0, y0, x1, y1 int, c color.RGBA) {
			draw.Draw(img, image.Rect(x0, y0, x1, y1), &image.Uniform{c}, image.Point{}, draw.Src)
		}
		bg, line, screen := color.RGBA{0x1f, 0x26, 0x30, 0xff}, color.RGBA{0x4a, 0x55, 0x66, 0xff}, color.RGBA{0x2a, 0x32, 0x40, 0xff}
		fill(0, 0, 960, 540, bg)
		fill(360, 180, 600, 340, line)   // Rahmen
		fill(370, 190, 590, 330, screen) // Bildschirm
		fill(470, 340, 490, 362, line)   // Fuß
		fill(420, 362, 540, 370, line)
		var b bytes.Buffer
		_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 85})
		_ = os.MkdirAll(dir, 0o750)
		if err := os.WriteFile(p, b.Bytes(), 0o640); err != nil {
			log.Printf("vs: Platzhalter für Sender ohne Logo: %v", err)
			return
		}
		s.placeholder = p
	})
	return s.placeholder
}
