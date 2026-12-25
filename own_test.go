package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureOwnModUpgrade(t *testing.T) {
	dataDir = t.TempDir()
	p, _ := findPreset("1.21.11")
	d := filepath.Join(instDir(p.ID), "mods")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "hcclient.jar"), []byte("alt-0.2.0"), 0o644)
	os.WriteFile(filepath.Join(d, "hcclient-0.1.0.jar"), []byte("uralt"), 0o644)
	os.WriteFile(filepath.Join(d, "sodium.jar"), []byte("x"), 0o644)
	zf, _ := os.Create(filepath.Join(d, "Zoomify-Importiert (1).jar"))
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("fabric.mod.json")
	w.Write([]byte(`{"id":"zoomify","version":"1"}`))
	zw.Close()
	zf.Close()
	ensureOwnMod(p)
	if _, err := os.Stat(filepath.Join(d, "Zoomify-Importiert (1).jar.disabled")); err != nil {
		t.Fatal("Zoomify (anderer Dateiname) nicht deaktiviert")
	}
	if _, err := os.Stat(filepath.Join(d, "sodium.jar")); err != nil {
		t.Fatal("fremde Mod angefasst")
	}
	b, _ := os.ReadFile(filepath.Join(d, "hcclient.jar"))
	if string(b) != string(ownModJar("1.21.11")) {
		t.Fatal("Jar nicht ersetzt")
	}
	if _, err := os.Stat(filepath.Join(d, "hcclient-0.1.0.jar")); err == nil {
		t.Fatal("alte Jar nicht entfernt")
	}
	if _, err := os.Stat(filepath.Join(d, "sodium.jar")); err != nil {
		t.Fatal("fremde Mod angefasst")
	}
	// deaktiviert: nichts schreiben
	os.Rename(filepath.Join(d, "hcclient.jar"), filepath.Join(d, "hcclient.jar.disabled"))
	ensureOwnMod(p)
	if _, err := os.Stat(filepath.Join(d, "hcclient.jar")); err == nil {
		t.Fatal("deaktivierte Mod wieder aktiviert")
	}
}
