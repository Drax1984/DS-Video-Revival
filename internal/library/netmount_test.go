package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsvideorevival/internal/config"
)

// TestNetMountProtection: eingehängter Netzwerkordner (SMB) – ist das Gerät
// aus (nicht mehr in /proc/mounts, Einhängepunkt leer), bleiben die Titel
// erhalten; nach bewusstem Trennen nicht mehr.
func TestNetMountProtection(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "video")
	netz := filepath.Join(root, "Wohnzimmer PC")
	if err := os.MkdirAll(netz, 0o755); err != nil {
		t.Fatal(err)
	}
	film := filepath.Join(netz, "Nordwind (2022).mkv")
	_ = os.WriteFile(film, []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "Lokal (2020).mkv"), []byte("x"), 0o644)
	mounts := filepath.Join(dir, "mounts")
	old := MountsFile
	MountsFile = mounts
	up := true
	oldDial, oldTTL := NetDial, reachTTL
	reachTTL = 0
	NetDial = func(addr string) bool { return up && addr == "192.168.178.30:445" }
	defer func() { MountsFile, NetDial, reachTTL = old, oldDial, oldTTL }()
	mounted := "//nas2.local/Filme " + strings.ReplaceAll(netz, " ", `\040`) + " cifs rw,relatime,addr=192.168.178.30,file_mode=0777 0 0\n"
	_ = os.WriteFile(mounts, []byte("/dev/md0 / ext4 rw 0 0\n"+mounted), 0o644)

	ix, err := Open(filepath.Join(dir, "lib.json"))
	if err != nil {
		t.Fatal(err)
	}
	folders := []config.Folder{{Path: root, Type: "movie"}}
	res, _ := ix.Scan(folders)
	if res.Total != 2 {
		t.Fatalf("Start: %+v", res)
	}
	nf := ix.NetFolders(root)
	if len(nf) != 1 || !nf[0].Online || nf[0].Source != "//nas2.local/Filme" || nf[0].Path != netz {
		t.Fatalf("NetFolders: %+v", nf)
	}
	// Gerät antwortet nicht, Mount hängt noch (Zugriffe würden hängen):
	// nicht durchsuchen, nichts löschen
	up = false
	_ = os.Remove(film)
	res, _ = ix.Scan(folders)
	if res.Total != 2 || res.Removed != 0 || len(res.Errors) == 0 {
		t.Fatalf("Gerät antwortet nicht: %+v", res)
	}
	if nf = ix.NetFolders(root); len(nf) != 1 || nf[0].Online || !nf[0].Mounted {
		t.Fatalf("NetFolders hängend: %+v", nf)
	}
	up = true
	// Gerät aus: Einhängepunkt leer, nicht mehr eingehängt
	_ = os.WriteFile(mounts, []byte("/dev/md0 / ext4 rw 0 0\n"), 0o644)
	res, _ = ix.Scan(folders)
	if res.Total != 2 || res.Removed != 0 || len(res.Errors) == 0 || !strings.Contains(res.Errors[0], "nicht erreichbar") {
		t.Fatalf("Gerät aus: %+v", res)
	}
	if nf = ix.NetFolders(root); len(nf) != 1 || nf[0].Online {
		t.Fatalf("NetFolders aus: %+v", nf)
	}
	// Netzwerkordner ist selbst der Medienordner
	res, _ = ix.Scan([]config.Folder{{Path: root, Type: "movie"}, {Path: netz, Type: "movie"}})
	if res.Removed != 0 {
		t.Fatalf("Wurzel aus: %+v", res)
	}
	// bewusst getrennt: Schutz weg
	ix.ForgetNetMount(netz)
	res, _ = ix.Scan(folders)
	if res.Total != 1 || res.Removed != 1 {
		t.Fatalf("getrennt: %+v", res)
	}
}

func TestUnescapeMount(t *testing.T) {
	if got := unescapeMount(`/volume1/video/Wohnzimmer\040PC\134x`); got != `/volume1/video/Wohnzimmer PC\x` {
		t.Fatal(got)
	}
}
