package vsimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsvideorevival/internal/config"
	"dsvideorevival/internal/library"
)

// Export wie von ExportScript erzeugt (pg_dump, Textformat). Spaltennamen von
// watch_status außer uid/video_file_id sind angenommen – sie werden über den
// Namen erkannt.
const dump = `-- dsvr-user admin:1024
-- dsvr-user MaxM:1026
-- dsvr-user lisa:1027
--
-- PostgreSQL database dump
--
SET statement_timeout = 0;

COPY public.mapper (id, type) FROM stdin;
10	movie
11	movie
12	tvshow_episode
\.

COPY public.video_file (id, mapper_id, path, filesize, create_date) FROM stdin;
1	10	/volume1/video/Filme/Film A (2020)/Film A (2020).mp4	5000	2020-01-01 10:00:00
2	11	/volume1/video/Filme/Film B (2001).mkv	7	2020-01-01 10:00:00
3	12	/volume1/video/Serien/Show/Staffel 1/Show S01E01.mkv	7	\N
4	11	/volume1/video/Filme/Gibt\tes nicht.mkv	7	\N
\.

COPY public.watch_status (id, uid, video_file_id, "position", modify_date) FROM stdin;
1	1026	1	1500	2024-05-01 20:15:00.123+02
2	1026	2	300	2024-05-02 21:00:00
3	1027	1	60	2024-04-01 18:00:00
4	1027	4	90	\N
5	1099	2	42	\N
6	1026	3	0	\N
\.
`

func newLib(t *testing.T, root string) *library.Index {
	t.Helper()
	for _, p := range []string{"Filme/Film A (2020)/Film A (2020).mp4", "Filme/Film B (2001).mkv"} {
		_ = os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o755)
		_ = os.WriteFile(filepath.Join(root, p), []byte("x"), 0o644)
	}
	lib, err := library.Open(filepath.Join(t.TempDir(), "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Scan([]config.Folder{{Path: filepath.Join(root, "Filme"), Type: "movie"}}); err != nil {
		t.Fatal(err)
	}
	for _, f := range lib.FileRefs() {
		lib.SetProbe(f.ID, &library.Probe{OK: true, Duration: 5400})
	}
	return lib
}

func fileID(t *testing.T, lib *library.Index, suffix string) int {
	for _, f := range lib.FileRefs() {
		if strings.HasSuffix(f.Path, suffix) {
			return f.ID
		}
	}
	t.Fatalf("Datei %s fehlt", suffix)
	return 0
}

func TestAnalyzeApply(t *testing.T) {
	d, err := Parse(strings.NewReader(dump), wantTables)
	if err != nil {
		t.Fatal(err)
	}
	if d.Users[1026] != "MaxM" || len(d.Tables["video_file"].Rows) != 4 {
		t.Fatalf("Parse: %+v", d.Users)
	}
	if p := d.Tables["video_file"].Rows[3][2]; p == nil || *p != "/volume1/video/Filme/Gibt\tes nicht.mkv" {
		t.Fatalf("Escape: %q", *p)
	}
	if d.Tables["video_file"].Rows[2][4] != nil {
		t.Fatal("NULL nicht erkannt")
	}

	// Gleiche NAS: Pfade stimmen überein
	root := filepath.Join(t.TempDir(), "volume1", "video")
	lib := newLib(t, root)
	// Exakte Pfade simulieren: Export auf diesen Testordner umbiegen
	rep, plans, err := Analyze(d, lib, Options{From: "/volume1/video", To: root})
	if err != nil {
		t.Fatal(err)
	}
	if rep.PosColumn != "position" || rep.TimeColumn != "modify_date" || rep.Unit != "s" {
		t.Fatalf("Spalten/Einheit: %+v", rep)
	}
	// 5 Einträge mit Position > 0; uid 1099 unbekannt; Datei 4 und die Folge fehlen in der Bibliothek
	if rep.Entries != 5 || rep.Matched != 3 || len(rep.UnknownUIDs) != 1 || rep.UnknownUIDs[0] != 1099 || len(rep.Unmatched) != 1 {
		t.Fatalf("Zuordnung: %+v", rep)
	}
	a := fileID(t, lib, "Film A (2020).mp4")
	// Vorhandene, neuere Position von lisa bleibt; die Anmeldung „maxm“ (klein) bekommt die Positionen
	_ = lib.SetWatch("lisa", a, 999)
	_ = lib.SetWatch("maxm", fileID(t, lib, "Film B (2001).mkv"), 10)
	rep = Apply(lib, rep, plans, false)
	if rep.Applied != 1 || rep.Kept != 2 { // lisa/Film A und maxm/Film B sind neuer als der Export
		t.Fatalf("Übernahme: %+v", rep)
	}
	if w, _ := lib.Watch("maxm", fileID(t, lib, "Film B (2001).mkv")); w.Position != 10 {
		t.Fatalf("neuere Position überschrieben: %+v", w)
	}
	if w, ok := lib.Watch("maxm", a); !ok || w.Position != 1500 {
		t.Fatalf("MaxM → maxm: %+v %v", w, ok)
	}
	if w, _ := lib.Watch("lisa", a); w.Position != 999 {
		t.Fatalf("neuere Position überschrieben: %+v", w)
	}
	if w, _ := lib.Watch("maxm", a); w.UpdatedAt == 0 || w.UpdatedAt > 1714600000 {
		t.Fatalf("Zeitpunkt aus modify_date erwartet: %d", w.UpdatedAt)
	}

	// Andere NAS ohne Pfadersetzung: Zuordnung über Ordner/Dateiname
	lib2 := newLib(t, filepath.Join(t.TempDir(), "volume2", "medien"))
	rep, _, err = Analyze(d, lib2, Options{})
	if err != nil || rep.Matched != 3 || rep.BySuffix != 3 || rep.LibFiles != 2 {
		t.Fatalf("über Dateinamen: %+v %v", rep, err)
	}

	// Ordner umbenannt („Filme“ → „Filme neu“): nur über den Dateinamen
	root3 := filepath.Join(t.TempDir(), "volume1", "video")
	_ = os.MkdirAll(filepath.Join(root3, "Filme neu"), 0o755)
	_ = os.WriteFile(filepath.Join(root3, "Filme neu", "Film B (2001).mkv"), []byte("x"), 0o644)
	lib3, _ := library.Open(filepath.Join(t.TempDir(), "library.json"))
	_, _ = lib3.Scan([]config.Folder{{Path: root3, Type: "movie"}})
	rep, _, _ = Analyze(d, lib3, Options{})
	if rep.Matched != 1 || rep.ByName != 1 || rep.LibFiles != 1 {
		t.Fatalf("nur Dateiname: %+v", rep)
	}
	// leere Bibliothek (nichts eingelesen, keine Leserechte): erkennbar; Beispiele ohne Doppelte
	lib4, _ := library.Open(filepath.Join(t.TempDir(), "library.json"))
	rep, _, _ = Analyze(d, lib4, Options{})
	if rep.Matched != 0 || rep.LibFiles != 0 || len(rep.Unmatched) != 3 {
		t.Fatalf("leere Bibliothek: %+v", rep)
	}

	// Millisekunden erkennen
	ms := strings.Replace(strings.Replace(dump, "\t1500\t", "\t1500000\t", 1), "\t300\t", "\t300000\t", 1)
	ms = strings.Replace(ms, "1027\t1\t60\t", "1027\t1\t60000\t", 1)
	d2, _ := Parse(strings.NewReader(ms), wantTables)
	rep, plans, _ = Analyze(d2, lib2, Options{})
	if rep.Unit != "ms" || int(plans[0].pos) > 5400 {
		t.Fatalf("Millisekunden: %+v %+v", rep, plans)
	}

	// Ohne Video-Station-Tabellen (Datenbank fehlt): verständliche Meldung
	d3, _ := Parse(strings.NewReader("-- dsvr-user a:1026\n"), wantTables)
	if _, _, err := Analyze(d3, lib2, Options{}); err == nil || !strings.Contains(err.Error(), "video_file") {
		t.Fatalf("leerer Export: %v", err)
	}
}

func TestExportScript(t *testing.T) {
	s := ExportScript("/var/packages/dsvideorevival/var/videostation-export.sql", 1027)
	for _, want := range []string{"/etc/passwd", "pg_dump -d video_metadata --data-only -t video_file -t mapper -t watch_status", `2> "$OUT.log"`,
		`chown 1027 "$OUT" "$OUT.log"; chmod 600`} {
		if !strings.Contains(s, want) {
			t.Errorf("Skript ohne %q:\n%s", want, s)
		}
	}
}
