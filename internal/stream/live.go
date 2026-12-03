package stream

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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

// LiveSegLen: Segmentlänge (kurz: schneller Start).
const LiveSegLen = 2.0

const (
	liveListSize  = 10 // Segmente in der Liste (ältere werden gelöscht)
	liveStartSegs = 2  // so viele Segmente, bevor die Liste ausgeliefert wird
)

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
	d := j.Decision
	seg := strconv.FormatFloat(LiveSegLen, 'f', 0, 64)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-fflags", "+genpts+discardcorrupt+nobuffer", "-analyzeduration", "2000000", "-probesize", "4000000"}
	if strings.HasPrefix(j.Src, "http://") || strings.HasPrefix(j.Src, "https://") {
		args = append(args, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5", "-rw_timeout", "15000000")
	}
	args = append(args, "-i", j.Src)
	if audioIndex >= 0 {
		args = append(args, "-map", "0:v:0", "-map", fmt.Sprintf("0:a:%d?", audioIndex))
	} // sonst wählt FFmpeg Bild und Ton selbst (beste Spur mit Daten)
	args = append(args, "-sn", "-dn")
	if d.CopyVideo {
		args = append(args, "-c:v", "copy")
		if d.HEVC {
			args = append(args, "-tag:v", "hvc1")
		}
	} else {
		if !m.CanEncodeH264() {
			return ErrNoH264
		}
		// 1080i und MPEG-2 (SD): Halbbilder zu Vollbildern (nur wo gekennzeichnet)
		args = append(args, "-vf", "yadif=0:-1:1,scale=-2:'min(ih,"+maxH(d)+")'")
		args = append(args, liveH264(m.softwareH264Args())...)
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
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	j.mu.Lock()
	j.cmd, j.cancel, j.HW, j.paused = cmd, cancel, false, false
	j.mu.Unlock()
	if os.Getenv("DSVR_DEBUG_FFMPEG") != "" {
		log.Printf("ffmpeg %s", HideCredentials(strings.Join(args, " ")))
	}
	log.Printf("hls: %s (%s)", HideCredentials(j.Src), d.Reason)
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
		why := strings.TrimSpace(lastLines(string(b), 3))
		if why == "" {
			why = "keine Meldung von FFmpeg"
		}
		log.Printf("hls: Livestream %s liefert nach 20 s noch kein Bild (Sender verschlüsselt, Tuner belegt oder Receiver nicht erreichbar?) – FFmpeg: %s",
			HideCredentials(j.Src), HideCredentials(why))
	}()
	go func() {
		err := cmd.Wait()
		stderr.Close()
		if err != nil && ctx.Err() == nil {
			b, _ := os.ReadFile(filepath.Join(j.Dir, "ffmpeg.log"))
			err = fmt.Errorf("%v: %s", err, HideCredentials(strings.TrimSpace(lastLines(string(b), 3))))
			log.Printf("hls: Livestream beendet: %v", err)
		}
		j.mu.Lock()
		j.err = err
		j.mu.Unlock()
		close(done)
	}()
	return nil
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
