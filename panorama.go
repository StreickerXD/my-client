package main

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// Panoramen kommen aus der eigenen Minecraft-Installation (Client-Jar) bzw. werden – wie beim
// offiziellen Launcher – von Mojang geladen. Sie landen nur im lokalen Cache, nie im Programm.

var (
	panoMu   sync.Mutex
	panoBusy = map[string]bool{}
	panoErr  = map[string]string{}
)

func panoDir(mc string) string { return filepath.Join(dataDir, "cache", "panorama", mc) }

func panoReady(mc string) bool {
	for i := 0; i < 6; i++ {
		if st, err := os.Stat(filepath.Join(panoDir(mc), fmt.Sprintf("%d.png", i))); err != nil || st.Size() < 5000 {
			return false
		}
	}
	return true
}

// Die echten Panoramen liegen (seit 1.21) nicht mehr in der Jar, sondern im Asset-Index der Version.
func fetchPanorama(mc string) error {
	var man struct {
		Versions []struct{ ID, URL string } `json:"versions"`
	}
	if err := getJSON("https://piston-meta.mojang.com/mc/game/version_manifest_v2.json", &man); err != nil {
		return err
	}
	url := ""
	for _, v := range man.Versions {
		if v.ID == mc {
			url = v.URL
		}
	}
	if url == "" {
		return fmt.Errorf("Version %s bei Mojang nicht gefunden", mc)
	}
	var vj struct {
		AssetIndex struct {
			URL string `json:"url"`
		} `json:"assetIndex"`
		Downloads struct {
			Client struct {
				URL string `json:"url"`
			} `json:"client"`
		} `json:"downloads"`
	}
	if err := getJSON(url, &vj); err != nil {
		return err
	}
	var ai struct {
		Objects map[string]struct {
			Hash string `json:"hash"`
			Size int    `json:"size"`
		} `json:"objects"`
	}
	if err := getJSON(vj.AssetIndex.URL, &ai); err != nil {
		return err
	}
	os.MkdirAll(panoDir(mc), 0o755)
	for i := 0; i < 6; i++ {
		o, ok := ai.Objects[fmt.Sprintf("minecraft/textures/gui/title/background/panorama_%d.png", i)]
		if !ok || len(o.Hash) < 2 {
			return fetchPanoramaFromJar(mc, vj.Downloads.Client.URL) // ältere Versionen: Bilder stecken in der Jar
		}
		dest := filepath.Join(panoDir(mc), fmt.Sprintf("%d.png", i))
		local := filepath.Join(mcDir, "assets", "objects", o.Hash[:2], o.Hash)
		if b, err := os.ReadFile(local); err == nil && len(b) == o.Size {
			if err := os.WriteFile(dest, b, 0o644); err != nil {
				return err
			}
			continue
		}
		if err := download("https://resources.download.minecraft.net/"+o.Hash[:2]+"/"+o.Hash, dest, ""); err != nil {
			return err
		}
	}
	return nil
}

func preparePanorama(mc string) {
	panoMu.Lock()
	if panoBusy[mc] || panoReady(mc) {
		panoMu.Unlock()
		return
	}
	panoBusy[mc] = true
	delete(panoErr, mc)
	panoMu.Unlock()
	go func() {
		err := fetchPanorama(mc)
		panoMu.Lock()
		delete(panoBusy, mc)
		if err != nil {
			panoErr[mc] = err.Error()
		}
		panoMu.Unlock()
	}()
}

func panoList() map[string]any {
	ready, pending := []string{}, []string{}
	for _, p := range presets {
		if panoReady(p.MC) {
			ready = append(ready, p.MC)
		}
	}
	panoMu.Lock()
	for k := range panoBusy {
		pending = append(pending, k)
	}
	errs := map[string]string{}
	for k, v := range panoErr {
		errs[k] = v
	}
	panoMu.Unlock()
	imgs := []string{}
	var ents []os.DirEntry
	for _, d := range bgDirs() {
		e, _ := os.ReadDir(d)
		ents = append(ents, e...)
	}
	for _, e := range ents {
		ext := filepath.Ext(e.Name())
		if !e.IsDir() && (ext == ".jpg" || ext == ".jpeg" || ext == ".png") {
			imgs = append(imgs, e.Name())
		}
	}
	return map[string]any{"ready": ready, "pending": pending, "images": imgs, "errors": errs}
}

func registerPanorama(mux *http.ServeMux) {
	mux.HandleFunc("/api/panorama/list", handle(func(r *http.Request) (any, error) { return panoList(), nil }))
	mux.HandleFunc("/api/panorama/prepare", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		preparePanorama(p.MC)
		return "ok", nil
	}))
	mux.HandleFunc("/pano/", func(w http.ResponseWriter, r *http.Request) {
		// /pano/<mc>/<i>.png
		rel := filepath.Clean(r.URL.Path[len("/pano/"):])
		if filepath.IsAbs(rel) || len(rel) > 40 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=86400")
		http.ServeFile(w, r, filepath.Join(dataDir, "cache", "panorama", rel))
	})
	mux.HandleFunc("/api/backgrounds/openfolder", handle(func(r *http.Request) (any, error) {
		d := bgDirs()[len(bgDirs())-1]
		os.MkdirAll(d, 0o755)
		openFolder(d)
		return d, nil
	}))
}

func prepareStartPanoramas() {
	for _, p := range presets {
		preparePanorama(p.MC)
	}
}

var panoRe = regexp.MustCompile(`textures/gui/title/background/panorama_([0-5])\.png$`)

func fetchPanoramaFromJar(mc, jarURL string) error {
	if jarURL == "" {
		return fmt.Errorf("Panorama in %s nicht gefunden", mc)
	}
	tmp := filepath.Join(dataDir, "cache", "tmp-"+mc+".jar")
	defer os.Remove(tmp)
	if err := download(jarURL, tmp, ""); err != nil {
		return err
	}
	zr, err := zip.OpenReader(tmp)
	if err != nil {
		return err
	}
	defer zr.Close()
	n := 0
	for _, f := range zr.File {
		m := panoRe.FindStringSubmatch(f.Name)
		if m == nil {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(filepath.Join(panoDir(mc), m[1]+".png"))
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
		n++
	}
	if n < 6 {
		return fmt.Errorf("Panorama in %s nicht gefunden", mc)
	}
	return nil
}

// Eigene Bilder: %APPDATA%\HC-Client\backgrounds und "hintergruende" neben der exe.
func bgDirs() []string {
	d := []string{filepath.Join(dataDir, "backgrounds")}
	if exe, err := os.Executable(); err == nil {
		d = append(d, filepath.Join(filepath.Dir(exe), "hintergruende"))
	}
	return d
}
