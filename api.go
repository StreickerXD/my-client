package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var appVersion = "0.2.9"

const defaultUpdateRepo = "StreickerXD/my-client"

func registerAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/state", handle(func(r *http.Request) (any, error) {
		s := loadSettings()
		type V struct {
			Preset
			Installed  bool   `json:"installed"`
			LastPlayed string `json:"lastPlayed"`
			Mods       int    `json:"mods"`
			HasMenu    bool   `json:"hasMenu"`
		}
		vs := []V{}
		for _, p := range presets {
			n := 0
			for _, m := range listMods(p.ID) {
				if m.Enabled {
					n++
				}
			}
			lp, _ := os.ReadFile(filepath.Join(instDir(p.ID), "lastplayed.txt"))
			vs = append(vs, V{p, findInstalledVersionID(&p) != "", string(lp), n, ownModJar(p.MC) != nil})
		}
		_, err := os.Stat(filepath.Join(mcDir, "launcher_profiles.json"))
		return map[string]any{"settings": s, "versions": vs, "appVersion": appVersion,
			"launcherProfiles": err == nil, "os": runtime.GOOS, "test": os.Getenv("HCC_TEST") != ""}, nil
	}))
	mux.HandleFunc("/api/settings", handle(func(r *http.Request) (any, error) {
		s := body[Settings](r)
		if s.Theme != "wine" && s.Theme != "green" {
			s.Theme = "wine"
		}
		if s.RamMB > 32768 {
			s.RamMB = 32768
		}
		return s, saveSettings(s)
	}))
	mux.HandleFunc("/api/icon", iconHandler)
	mux.HandleFunc("/api/mods", handle(func(r *http.Request) (any, error) {
		return listMods(r.URL.Query().Get("v")), nil
	}))
	mux.HandleFunc("/api/search", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		return searchMods(p.MC, p.Loader, r.URL.Query().Get("q"), off)
	}))
	mux.HandleFunc("/api/mods/add", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V, Project string }](r)
		p, err := findPreset(b.V)
		if err != nil {
			return nil, err
		}
		done, err := installMod(p.ID, p.MC, p.Loader, b.Project, map[string]bool{})
		if err != nil {
			return nil, err
		}
		return map[string]any{"installed": done}, nil
	}))
	mux.HandleFunc("/api/mods/recommended", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V string }](r)
		p, err := findPreset(b.V)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		ok, skipped := []string{}, []string{}
		for _, slug := range recommendedFor(p) {
			done, err := installMod(p.ID, p.MC, p.Loader, slug, seen)
			if err != nil {
				skipped = append(skipped, slug)
				continue
			}
			ok = append(ok, done...)
			if len(done) > 0 && optionalOff[slug] { // neu installiert: standardmäßig aus (schwache PCs); Bestehendes bleibt unangetastet
				for fn, m := range loadMeta(p.ID) {
					if m.Slug == slug {
						d := filepath.Join(instDir(p.ID), "mods")
						os.Rename(filepath.Join(d, fn), filepath.Join(d, fn+".disabled"))
					}
				}
			}
		}
		if jar := ownModJar(p.MC); jar != nil {
			os.MkdirAll(filepath.Join(instDir(p.ID), "mods"), 0o755)
			os.WriteFile(filepath.Join(instDir(p.ID), "mods", "hcclient.jar"), jar, 0o644)
			ok = append(ok, appName+" (Mod)")
		}
		return map[string]any{"installed": ok, "skipped": skipped}, nil
	}))
	mux.HandleFunc("/api/mods/toggle", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V, File string }](r)
		if strings.ContainsAny(b.File, `/\`) {
			return nil, fmt.Errorf("ungültiger Name")
		}
		d := filepath.Join(instDir(b.V), "mods")
		src := filepath.Join(d, b.File)
		var dst string
		if strings.HasSuffix(b.File, ".disabled") {
			dst = strings.TrimSuffix(src, ".disabled")
		} else {
			dst = src + ".disabled"
		}
		return "ok", os.Rename(src, dst)
	}))
	mux.HandleFunc("/api/mods/remove", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V, File string }](r)
		if strings.ContainsAny(b.File, `/\`) {
			return nil, fmt.Errorf("ungültiger Name")
		}
		return "ok", os.Remove(filepath.Join(instDir(b.V), "mods", b.File))
	}))
	mux.HandleFunc("/api/mods/openfolder", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V string }](r)
		d := filepath.Join(instDir(b.V), "mods")
		os.MkdirAll(d, 0o755)
		openFolder(d)
		return d, nil
	}))
	mux.HandleFunc("/api/install", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V string }](r)
		p, err := findPreset(b.V)
		if err != nil {
			return nil, err
		}
		id, err := ensureInstalled(p)
		return map[string]string{"versionId": id}, err
	}))
	mux.HandleFunc("/api/play", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V string }](r)
		p, err := findPreset(b.V)
		if err != nil {
			return nil, err
		}
		if launcherRunning() {
			return nil, fmt.Errorf("Der offizielle Minecraft Launcher läuft noch. Schließ ihn kurz, sonst überschreibt er das Profil. Dann nochmal Spielen")
		}
		s := loadSettings()
		id, err := ensureInstalled(p)
		if err != nil {
			return nil, err
		}
		ensureOwnMod(p)
		if err := writeProfile(p, id, s); err != nil {
			return nil, err
		}
		writeDefaultOptions(p, s)
		os.WriteFile(filepath.Join(instDir(p.ID), "lastplayed.txt"), []byte(time.Now().Format(time.RFC3339)), 0o644)
		if err := launchOfficial(); err != nil {
			return nil, err
		}
		if s.CloseOnPlay {
			go func() { time.Sleep(4 * time.Second); log.Printf("Ende: Nach dem Start schließen"); os.Exit(0) }()
		}
		return map[string]any{"profile": profPrefix + " · " + p.Label}, nil
	}))
	mux.HandleFunc("/api/curseforge/scan", handle(func(r *http.Request) (any, error) {
		return scanCurseForge(r.URL.Query().Get("path")), nil
	}))
	mux.HandleFunc("/api/curseforge/import", handle(func(r *http.Request) (any, error) {
		b := body[struct {
			Dir, V      string
			Mods, Saves bool
		}](r)
		return importCurseForge(b.Dir, b.V, b.Mods, b.Saves)
	}))
	mux.HandleFunc("/api/update/check", handle(checkUpdate))
	mux.HandleFunc("/api/update/apply", handle(applyUpdate))
}

// ---------- Updater ----------
// Nutzerdaten liegen in %APPDATA%\HC-Client (nicht neben der .exe). Ein Update tauscht nur die .exe.

type ghRelease struct {
	Tag    string `json:"tag_name"`
	Body   string `json:"body"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func newer(a, b string) bool { // a neuer als b?
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func latestRelease() (*ghRelease, error) {
	repo := loadSettings().UpdateRepo
	if repo == "" {
		repo = os.Getenv("HCC_UPDATE_REPO")
	}
	if repo == "" {
		repo = defaultUpdateRepo
	}
	if repo == "" {
		return nil, fmt.Errorf("noch keine Update-Quelle eingestellt")
	}
	var rel ghRelease
	if err := getJSON(apiBase()+"/repos/"+repo+"/releases/latest", &rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

func checkUpdate(r *http.Request) (any, error) {
	rel, err := latestRelease()
	if err != nil {
		return map[string]any{"configured": false, "current": appVersion, "message": err.Error()}, nil
	}
	return map[string]any{"configured": true, "current": appVersion, "latest": rel.Tag,
		"available": newer(rel.Tag, appVersion), "notes": rel.Body}, nil
}

func applyUpdate(r *http.Request) (any, error) {
	if runtime.GOOS != "windows" {
		return nil, fmt.Errorf("Auto-Update nur unter Windows")
	}
	rel, err := latestRelease()
	if err != nil {
		return nil, err
	}
	if !newer(rel.Tag, appVersion) {
		return nil, fmt.Errorf("schon aktuell")
	}
	var exeURL, shaURL string
	for _, a := range rel.Assets {
		if a.Name == assetName {
			exeURL = a.URL
		}
		if a.Name == assetName+".sha256" {
			shaURL = a.URL
		}
	}
	if exeURL == "" || shaURL == "" {
		return nil, fmt.Errorf("Release hat keine " + assetName + " + .sha256")
	}
	resp, err := httpc.Get(shaURL)
	if err != nil {
		return nil, err
	}
	sb, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	want := strings.ToLower(strings.Fields(string(sb) + " ")[0])
	self, _ := os.Executable()
	tmp := self + ".new"
	if err := download(exeURL, tmp, ""); err != nil {
		log.Printf("Update: Download fehlgeschlagen: %v", err)
		return nil, fmt.Errorf("Download des Updates fehlgeschlagen: %v", err)
	}
	f, _ := os.Open(tmp)
	h := sha256.New()
	io.Copy(h, f)
	f.Close()
	if hex.EncodeToString(h.Sum(nil)) != want {
		os.Remove(tmp)
		return nil, fmt.Errorf("Prüfsumme des Updates stimmt nicht – abgebrochen")
	}
	old := self + ".old"
	os.Remove(old)
	var rerr error
	for i := 0; i < 10; i++ { // Virenscanner/Explorer halten die Datei manchmal kurz fest
		if rerr = os.Rename(self, old); rerr == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if rerr != nil {
		log.Printf("Update: exe nicht umbenennbar: %v", rerr)
		os.Remove(tmp)
		return nil, fmt.Errorf("MY-Client.exe ist gesperrt (%v). Schließ andere MY-Client-Fenster oder warte kurz, sonst lade das Setup von github.com/%s/releases/latest", rerr, defaultUpdateRepo)
	}
	if err := os.Rename(tmp, self); err != nil {
		os.Rename(old, self)
		log.Printf("Update: Austausch fehlgeschlagen: %v", err)
		return nil, fmt.Errorf("Austausch der exe fehlgeschlagen: %v", err)
	}
	log.Printf("Update: %s -> %s eingespielt, starte neu", appVersion, rel.Tag)
	exec.Command(self).Start()
	go func() { time.Sleep(1500 * time.Millisecond); os.Exit(0) }()
	return "restarting", nil
}

// ensureOwnMod legt die eigene Mod (nur 1.21.11) bei jedem Start in den mods-Ordner.
// Wurde sie bewusst ausgeschaltet (.jar.disabled), bleibt sie aus.
func ensureOwnMod(p *Preset) {
	jar := ownModJar(p.MC)
	if jar == nil {
		return
	}
	d := filepath.Join(instDir(p.ID), "mods")
	if _, err := os.Stat(filepath.Join(d, "hcclient.jar.disabled")); err == nil {
		return
	}
	os.MkdirAll(d, 0o755)
	// Alte Fassungen mit anderem Dateinamen (hcclient-*.jar) entfernen, damit nichts doppelt liegt
	if ents, err := os.ReadDir(d); err == nil {
		for _, e := range ents {
			n := strings.ToLower(e.Name())
			if n != "hcclient.jar" && strings.HasPrefix(n, "hcclient") && strings.HasSuffix(n, ".jar") {
				os.Remove(filepath.Join(d, e.Name()))
			}
		}
	}
	// Zoomify auf C kollidiert mit dem Zoom der eigenen Mod: nach Mod-ID (fabric.mod.json) suchen, egal wie die Datei heißt,
	// und deaktivieren statt löschen.
	if ents, err := os.ReadDir(d); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".jar") && jarModID(filepath.Join(d, e.Name())) == "zoomify" {
				log.Printf("Zoomify deaktiviert: %s", e.Name())
				os.Rename(filepath.Join(d, e.Name()), filepath.Join(d, e.Name()+".disabled"))
			}
		}
	}
	f := filepath.Join(d, "hcclient.jar")
	if cur, err := os.ReadFile(f); err == nil && sha256.Sum256(cur) == sha256.Sum256(jar) {
		return
	}
	os.WriteFile(f, jar, 0o644)
}

func openFolder(d string) {
	if runtime.GOOS == "windows" {
		exec.Command("explorer.exe", d).Start()
	}
}

// Kosten FPS: werden beim Einrichten mitgeladen, aber ausgeschaltet (in "Meine Mods" einschaltbar).
var optionalOff = map[string]bool{"lambdynamiclights": true, "afkz-motion-blur": true}

// Nur für Tests im Workflow: eigene API-Adresse statt api.github.com.
func apiBase() string {
	if b := os.Getenv("HCC_UPDATE_API"); b != "" {
		return strings.TrimRight(b, "/")
	}
	return "https://api.github.com"
}

func jarModID(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "fabric.mod.json" {
			rc, err := f.Open()
			if err != nil {
				return ""
			}
			defer rc.Close()
			var j struct {
				ID string `json:"id"`
			}
			if json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&j) != nil {
				return ""
			}
			return j.ID
		}
	}
	return ""
}
