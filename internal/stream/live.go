package stream

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"dsvideorevival/internal/library"
)

// Livestreams aus Senderlisten, die keine HLS-Liste sind (z.B. MPEG-TS vom
// Sat-Receiver, http://box:8001/…): iPhone/iPad spielen nur HLS, die
// Umwandlung für Dateien (Liste wächst ab Anfang, Start bei Sekunde 0) passt
// nicht zu laufendem Fernsehen – der Player holte die Erzeugung ein und das
// Bild blieb stehen. Daher eine echte Live-Liste: gleitendes Fenster kurzer
// Segmente, Ton AAC mit Ausgleich von Lücken und Zeitsprüngen.
//
// Bild: HD-Sender senden meist 1080i (Halbbilder). Der Apple-Player zeigt
// solches H.264 nicht an – Ton ja, Bild schwarz (Test 0.7.0-0004 mit
// ProSieben HD, NatGeo). Das Bild wird daher in Vollbilder umgerechnet
// (yadif, nur wo Halbbilder gekennzeichnet sind) und als H.264 neu kodiert,
// schnell und ohne Verzögerung (x264 „superfast“, „zerolatency“). Kopiert
// wird nur, was nachweislich Vollbilder hat.

// Programm (Dienst): Manche Receiver senden mehrere Programme in einem
// Transportstrom und nennen das gewünschte in der Senderliste
// (#EXTVLCOPT:program=…, z.B. PCTV Broadway). FFmpeg wählt sonst das „beste“
// Bild und den Ton mit den meisten Kanälen über alle Programme – womöglich
// aus verschiedenen Programmen, und verarbeitet alle. Daher nur Bild und Ton
// dieses Programms; enthält der Strom es nicht, einmal ohne Auswahl neu.
//
// Bildangaben (LiveInput): FFmpeg meldet sie beim Öffnen der Quelle. Sie
// gehen an OnLiveInput – Senderlisten werden nicht vorab analysiert, beim
// nächsten Start bleibt Bild in Vollbildern so unverändert (LiveDecision).

// LiveSegLen: Segmentlänge (kurz: schneller Start).
const LiveSegLen = 2.0

const (
	liveListSize  = 10 // Segmente in der Liste (ältere werden gelöscht)
	liveStartSegs = 2  // so viele Segmente, bevor die Liste ausgeliefert wird
	// VLC (auch als Player der DS-video-App) lädt bei Livestreams weder das
	// erste noch die beiden ältesten Segmente der Liste, puffert mindestens
	// 6 s und lädt die Liste nur alle 2–3 s neu (modules/demux/adaptive,
	// BufferingLogic: SAFETY_BUFFERING_EDGE_OFFSET 1, SAFETY_EXPURGING_OFFSET 2,
	// DEFAULT_MIN_BUFFERING 6 s). Mit 2 Segmenten bleibt VLC so dauerhaft
	// ohne Vorrat am Rand und stockt immer wieder. Mit 6 Segmenten hat es von
	// Anfang an seine 6 s – der Start dauert dafür ein paar Sekunden länger.
	liveStartSegsVLC = 6
)

// liveStartSegments: Segmente, bevor die Liste an diesen Player geht.
func liveStartSegments(r *http.Request) int {
	if ua := r.UserAgent(); strings.Contains(ua, "VLC/") || strings.Contains(ua, "LibVLC") {
		return liveStartSegsVLC
	}
	return liveStartSegs
}

// LiveDecision: Bild in Vollbildern als H.264 (siehe oben), unverändert nur
// bei nachweislich progressivem H.264; Ton immer AAC (Sender liefern MP2/AC-3).
func LiveDecision(p *library.Probe, caps Caps) Decision {
	if p != nil && p.OK && p.VideoCodec == "h264" && p.FieldOrder == "progressive" {
		return Decision{Mode: ModeRemux, CopyVideo: true, TS: true, Live: true, Client: caps.Name, Reason: "Livestream: Bild H.264 (Vollbilder) unverändert, Ton → AAC"}
	}
	return Decision{Mode: ModeTranscode, TS: true, Live: true, Client: caps.Name, MaxHeight: 1080, Reason: "Livestream: Bild → H.264 in Vollbildern, Ton → AAC"}
}

// LiveAudio: gewünschte Tonspur (≥0) bzw. -1 = FFmpeg wählt (die beste Spur mit
// Daten – Pay-TV-Sender liefern manche Spur leer).
func LiveAudio(p *library.Probe, want int) int {
	if p != nil && want >= 0 && want < len(p.AudioTracks) && p.AudioTracks[want].Channels > 0 {
		return want
	}
	return -1
}

// StartLive startet einen Livestream als fortlaufende HLS-Liste.
func (m *HLSManager) StartLive(account, src string, d Decision, audioIndex int) (*Job, error) {
	if m.FFmpeg == "" {
		return nil, ErrNoFFmpeg
	}
	d.Live = true
	if d.Mode == ModeTranscode {
		m.mu.Lock()
		running := 0
		for _, j := range m.jobs {
			if !j.finished() && j.Decision.Mode == ModeTranscode {
				running++
			}
		}
		m.mu.Unlock()
		if running >= m.MaxJobs {
			return nil, ErrBusy
		}
	}
	id := NewStreamID()
	j := &Job{ID: id, Account: account, Src: src, Dir: filepath.Join(m.Dir, id), Decision: d, done: make(chan struct{}), lastUse: time.Now(),
		audioIndex: audioIndex, want: -1, TS: !d.HEVC}
	if err := os.MkdirAll(j.Dir, 0o750); err != nil {
		return nil, err
	}
	if err := m.launchLive(j, audioIndex); err != nil {
		_ = os.RemoveAll(j.Dir)
		return nil, err
	}
	<-j.waitStarted(1500 * time.Millisecond)
	if j.finished() && j.err != nil {
		_ = os.RemoveAll(j.Dir)
		return nil, j.err
	}
	m.mu.Lock()
	m.jobs[id] = j
	m.mu.Unlock()
	return j, nil
}

func (m *HLSManager) launchLive(j *Job, audioIndex int) error {
	j.mu.Lock()
	d := j.Decision
	j.mu.Unlock()
	seg := strconv.FormatFloat(LiveSegLen, 'f', 0, 64)
	hw := !d.CopyVideo && m.liveHW()
	light := !d.CopyVideo && !hw && m.liveLight()
	// „level+info“: Stufe vor jeder Zeile – Fehler und Quellangaben kommen ins
	// Protokoll des Auftrags, laufende Meldungen nicht (liveLog). „-progress“
	// meldet die erzeugte Spielzeit (Prüfung auf Echtzeit).
	args := []string{"-hide_banner", "-loglevel", "level+info", "-nostats", "-progress", "pipe:1", "-nostdin", "-y",
		"-fflags", "+genpts+discardcorrupt+nobuffer", "-analyzeduration", "2000000", "-probesize", "4000000"}
	if hw {
		args = append(args, "-vaapi_device", "/dev/dri/renderD128")
	}
	if strings.HasPrefix(j.Src, "http://") || strings.HasPrefix(j.Src, "https://") {
		args = append(args, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5", "-rw_timeout", "15000000")
	}
	args = append(args, "-i", j.Src)
	args = append(args, liveMaps(d.Program, audioIndex)...)
	args = append(args, "-sn", "-dn")
	if d.CopyVideo {
		args = append(args, "-c:v", "copy")
		if d.HEVC {
			args = append(args, "-tag:v", "hvc1")
		}
	} else if hw {
		// Halbbilder auf der CPU zu Vollbildern, Kodieren per VAAPI (Intel-GPU)
		args = append(args, "-vf", "yadif=0:-1:1,format=nv12,hwupload,scale_vaapi=w=-2:h='min(ih,"+maxH(d)+")'",
			"-c:v", "h264_vaapi", "-qp", "23", "-g", "250", "-force_key_frames", "expr:gte(t,n_forced*"+seg+")")
	} else {
		if !m.CanEncodeH264() {
			return ErrNoH264
		}
		// 1080i und MPEG-2 (SD): Halbbilder zu Vollbildern (nur wo gekennzeichnet)
		h, vf, enc := maxH(d), "", liveH264(m.softwareH264Args())
		if light { // schwache NAS: kleiner, höchstens 25 Bilder/s, schnellste Stufe
			if n, _ := strconv.Atoi(h); n > 720 {
				h = "720"
			}
			vf, enc = ",fps=fps=25", withPreset(enc, "ultrafast")
		}
		args = append(args, "-vf", "yadif=0:-1:1,scale=-2:'min(ih,"+h+")'"+vf)
		args = append(args, enc...)
		args = append(args, "-force_key_frames", "expr:gte(t,n_forced*"+seg+")")
	}
	a := m.audioArgs(d.Client)
	if a == nil {
		return ErrNoAAC
	}
	args = append(args, a...)
	// Lücken und Zeitsprünge im Ton ausgleichen (sonst läuft er dem Bild davon)
	args = append(args, "-af", "aresample=async=1")
	args = append(args, "-max_muxing_queue_size", "4096", "-f", "hls", "-hls_time", seg, "-hls_list_size", strconv.Itoa(liveListSize),
		"-hls_flags", "independent_segments+delete_segments+temp_file")
	if j.TS {
		args = append(args, "-hls_segment_type", "mpegts", "-hls_segment_filename", filepath.Join(j.Dir, "seg%05d.ts"))
	} else {
		args = append(args, "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4",
			"-hls_segment_filename", filepath.Join(j.Dir, "seg%05d.m4s"))
	}
	args = append(args, filepath.Join(j.Dir, "index.m3u8"))
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, m.FFmpeg, args...)
	stderr, _ := os.Create(filepath.Join(j.Dir, "ffmpeg.log"))
	pipe, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		stderr.Close()
		return err
	}
	progress, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		stderr.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		stderr.Close()
		return err
	}
	logged := make(chan struct{})
	go func() {
		defer close(logged)
		liveLog(pipe, stderr, func(in LiveInput) {
			if in.Codec == "" {
				return
			}
			log.Printf("hls: Quelle %s: %s", HideCredentials(j.Src), in)
			if m.OnLiveInput != nil {
				m.OnLiveInput(j.Src, in)
			}
		})
	}()
	progressed := make(chan struct{})
	go func() {
		defer close(progressed)
		liveProgress(progress, &j.outTime)
	}()
	j.mu.Lock()
	j.cmd, j.cancel, j.HW, j.paused = cmd, cancel, hw, false
	j.mu.Unlock()
	if os.Getenv("DSVR_DEBUG_FFMPEG") != "" {
		log.Printf("ffmpeg %s", HideCredentials(strings.Join(args, " ")))
	}
	how := d.Reason
	if d.Program > 0 {
		how += fmt.Sprintf(", Programm %d", d.Program)
	}
	switch {
	case hw:
		how += ", Hardware (VAAPI)"
	case light:
		how += ", sparsam: bis 720p, 25 Bilder/s"
	}
	log.Printf("hls: %s (%s)", HideCredentials(j.Src), how)
	done := j.done
	go func() { // Diagnose: kommt nach 20 s noch kein Segment, steht der Grund im Protokoll
		select {
		case <-done:
			return
		case <-time.After(20 * time.Second):
		}
		if fileExists(filepath.Join(j.Dir, j.segName(0))) {
			return
		}
		b, _ := os.ReadFile(filepath.Join(j.Dir, "ffmpeg.log"))
		why := strings.TrimSpace(liveErrLines(string(b), 3))
		if why == "" {
			why = "keine Meldung von FFmpeg"
		}
		log.Printf("hls: Livestream %s liefert nach 20 s noch kein Bild (Sender verschlüsselt, Tuner belegt oder Receiver nicht erreichbar?) – FFmpeg: %s",
			HideCredentials(j.Src), HideCredentials(why))
	}()
	go func() { // Diagnose: läuft der Livestream in Echtzeit?
		wait := func(d time.Duration) bool {
			select {
			case <-done:
				return false
			case <-time.After(d):
				return true
			}
		}
		if !wait(liveSpeedWarmup) {
			return
		}
		o1, t1 := j.outTime.Load(), time.Now()
		if !wait(liveSpeedWindow) {
			return
		}
		o2 := j.outTime.Load()
		if o1 <= 0 || o2 <= o1 {
			return
		}
		rate := float64(o2-o1) / 1e6 / time.Since(t1).Seconds()
		if rate >= liveSpeedMin {
			return
		}
		src := HideCredentials(j.Src)
		if d.CopyVideo {
			log.Printf("hls: Livestream %s kommt nur mit %.0f %% Echtzeit an, obwohl das Bild unverändert bleibt – Netzwerk (WLAN?) oder Receiver zu langsam", src, rate*100)
			return
		}
		log.Printf("hls: Umwandlung von %s schafft nur %.0f %% Echtzeit – das Bild ruckelt (%s)", src, rate*100, how)
		if !hw && !light && m.liveAuto() {
			m.mu.Lock()
			m.liveSlow = true
			m.mu.Unlock()
			log.Printf("hls: Livestreams ab dem nächsten Start sparsam (bis 720p, 25 Bilder/s) – Einstellungen → „Live-TV umwandeln“")
		}
	}()
	go func() {
		<-logged // erst alles lesen (Wait schließt die Leitungen)
		<-progressed
		err := cmd.Wait()
		stderr.Close()
		if err != nil && ctx.Err() == nil {
			b, _ := os.ReadFile(filepath.Join(j.Dir, "ffmpeg.log"))
			why := HideCredentials(strings.TrimSpace(liveErrLines(string(b), 3)))
			j.mu.Lock()
			prog, noSeg := j.Decision.Program, !fileExists(filepath.Join(j.Dir, j.segName(0)))
			retry := prog > 0 && noSeg && liveNoStreams(string(b))
			if retry {
				j.Decision.Program = 0
			}
			retryHW := !retry && hw && noSeg
			j.mu.Unlock()
			if retryHW {
				m.mu.Lock()
				m.liveNoHW = true
				m.mu.Unlock()
				log.Printf("hls: VAAPI für Livestreams fehlgeschlagen (%s) – weiter in Software", why)
			}
			if retry {
				log.Printf("hls: Programm %d nicht im Strom von %s – ohne Auswahl neu gestartet", prog, HideCredentials(j.Src))
			}
			if (retry || retryHW) && m.launchLive(j, audioIndex) == nil {
				return // neuer Auftrag schließt done
			}
			err = fmt.Errorf("%v: %s", err, why)
			log.Printf("hls: Livestream beendet: %v", err)
		}
		j.mu.Lock()
		j.err = err
		j.mu.Unlock()
		close(done)
	}()
	return nil
}

// Prüfung auf Echtzeit: erzeugte Spielzeit zwischen liveSpeedWarmup und
// liveSpeedWarmup+liveSpeedWindow; darunter liveSpeedMin gilt als zu langsam.
var (
	liveSpeedWarmup = 15 * time.Second
	liveSpeedWindow = 30 * time.Second
	liveSpeedMin    = 0.92
)

// liveHW: Livestreams per VAAPI kodieren (Intel-GPU, Selbsttest bestanden)?
func (m *HLSManager) liveHW() bool {
	m.mu.Lock()
	no := m.liveNoHW
	m.mu.Unlock()
	return !no && m.HWAccel != "off" && m.Encoders()["h264_vaapi"] && m.vaapi()
}

func (m *HLSManager) liveAuto() bool {
	return m.LiveQuality == "" || m.LiveQuality == "auto"
}

// liveLight: Livestreams sparsam kodieren (Einstellung oder zu langsam).
func (m *HLSManager) liveLight() bool {
	if m.LiveQuality == "light" {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.liveSlow && m.liveAuto()
}

// liveProgress: „-progress“ von FFmpeg lesen (out_time_us = erzeugte
// Spielzeit).
func liveProgress(r io.Reader, out *atomic.Int64) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
				out.Store(n)
			}
		}
	}
}

// liveMaps: Bild und Ton des Programms (Dienstes) bzw. der gewünschten
// Tonspur; ohne beides wählt FFmpeg selbst (beste Spur mit Daten).
func liveMaps(program, audioIndex int) []string {
	if program <= 0 && audioIndex < 0 {
		return nil
	}
	p := ""
	if program > 0 {
		p = fmt.Sprintf("p:%d:", program)
	}
	a := max(audioIndex, 0)
	return []string{"-map", "0:" + p + "v:0", "-map", fmt.Sprintf("0:%sa:%d?", p, a)}
}

// liveNoStreams: FFmpeg fand das gewählte Programm nicht im Strom.
func liveNoStreams(log string) bool {
	return strings.Contains(log, "matches no streams") || strings.Contains(log, "does not contain any stream")
}

// liveErrLines: letzte Fehlermeldungen von FFmpeg (sonst die letzten Zeilen).
func liveErrLines(s string, n int) string {
	var errs []string
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "[error]") || strings.Contains(l, "[fatal]") || strings.Contains(l, "[panic]") {
			errs = append(errs, strings.TrimSpace(l))
		}
	}
	if len(errs) == 0 {
		return lastLines(s, n)
	}
	return strings.Join(errs[max(0, len(errs)-n):], "\n")
}

// LiveInput: Bild der Quelle laut FFmpeg.
type LiveInput struct {
	Codec  string // h264, mpeg2video, hevc …
	Field  string // progressive, tt, bb, tb, bt; leer = unbekannt
	Width  int
	Height int
	FPS    float64
}

func (in LiveInput) String() string {
	f := in.Field
	if f == "" {
		f = "Halb-/Vollbilder unbekannt"
	}
	return fmt.Sprintf("%s %dx%d, %s, %g Bilder/s", in.Codec, in.Width, in.Height, f, in.FPS)
}

var (
	liveInStreamRe = regexp.MustCompile(`Stream #0:(\d+)\S*: Video: (\w+)`)
	liveMapRe      = regexp.MustCompile(`Stream #0:(\d+) -> #0:\d+ \(`)
	liveSizeRe     = regexp.MustCompile(`, (\d{2,5})x(\d{2,5})[ ,\[]`)
	liveFPSRe      = regexp.MustCompile(`, ([\d.]+) fps`)
	liveFields     = []struct{ text, field string }{
		{"progressive", "progressive"}, {"top coded first", "tb"}, {"bottom coded first", "bt"}, {"top first", "tt"}, {"bottom first", "bb"},
	}
)

const (
	liveLogInfo = 200 // Zeilen „info“ (Quelle, Ausgabe, Zuordnung) im Protokoll
	liveLogWarn = 50  // Warnungen (Empfangsstörungen wiederholen sich)
)

// liveLog: Meldungen von FFmpeg („-loglevel level+info“) gefiltert ins
// Protokoll des Auftrags (ohne Zugangsdaten). found bekommt einmal die
// Angaben zum Bild der Quelle – des zugeordneten Bildes (Programmauswahl)
// bzw. des ersten –, sobald FFmpeg die Zuordnung gemeldet hat.
func liveLog(r io.Reader, w io.Writer, found func(LiveInput)) {
	videos := map[string]LiveInput{}
	first, mapped := "", ""
	infos, warns := 0, 0
	done := false
	report := func() {
		if done || first == "" {
			return
		}
		done = true
		if mapped == "" {
			mapped = first
		}
		found(videos[mapped])
	}
	defer report()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	section := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.Contains(line, "[info]"):
			if strings.Contains(line, "Opening '") {
				continue
			}
			if section == "map" && !strings.Contains(line, " -> ") && !strings.Contains(line, "Stream mapping:") {
				report() // Zuordnung vollständig
			}
			switch {
			case strings.Contains(line, "Input #0"):
				section = "in"
			case strings.Contains(line, "Output #0"):
				section = "out"
			case strings.Contains(line, "Stream mapping:"):
				section = "map"
			}
			if m := liveInStreamRe.FindStringSubmatch(line); m != nil && section == "in" {
				in := LiveInput{Codec: m[2]}
				for _, f := range liveFields {
					if strings.Contains(line, f.text) {
						in.Field = f.field
						break
					}
				}
				if s := liveSizeRe.FindStringSubmatch(line); s != nil {
					in.Width, _ = strconv.Atoi(s[1])
					in.Height, _ = strconv.Atoi(s[2])
				}
				if s := liveFPSRe.FindStringSubmatch(line); s != nil {
					in.FPS, _ = strconv.ParseFloat(s[1], 64)
				}
				videos[m[1]] = in
				if first == "" {
					first = m[1]
				}
			}
			if m := liveMapRe.FindStringSubmatch(line); m != nil && section == "map" && mapped == "" {
				if _, ok := videos[m[1]]; ok {
					mapped = m[1]
				}
			}
			if infos++; infos > liveLogInfo {
				continue
			}
		case strings.Contains(line, "[warning]"):
			if warns++; warns > liveLogWarn {
				continue
			}
		case strings.Contains(line, "[verbose]"), strings.Contains(line, "[debug]"):
			continue
		}
		_, _ = io.WriteString(w, HideCredentials(line)+"\n")
	}
}

// liveH264: Encoder-Einstellungen für Livestreams – schnell, ohne Vorausschau
// und B-Bilder (Bild sofort da), Schlüsselbilder nur alle LiveSegLen Sekunden.
func liveH264(enc []string) []string {
	out := withPreset(enc, "superfast")
	for i := 0; i+1 < len(out); i++ {
		if out[i] == "-g" {
			out[i+1] = "250"
		}
	}
	if len(out) > 1 && out[1] == "libx264" {
		out = append(out, "-tune", "zerolatency")
	}
	return out
}

// HideCredentials: Zugangsdaten aus Adressen in Meldungen entfernen
// (http://benutzer:passwort@box/…).
func HideCredentials(s string) string {
	for {
		i := strings.Index(s, "://")
		if i < 0 {
			return s
		}
		rest := s[i+3:]
		end := strings.IndexAny(rest, "/ \t\n")
		if end < 0 {
			end = len(rest)
		}
		at := strings.LastIndex(rest[:end], "@")
		if at < 0 {
			return s[:i+3] + HideCredentials(rest)
		}
		return s[:i+3] + "***@" + HideCredentials(rest[at+1:])
	}
}

// liveSegments: Zahl der Segmente in der Liste eines Livestreams.
func liveSegments(b []byte) int {
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			n++
		}
	}
	return n
}
