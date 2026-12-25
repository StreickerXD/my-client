package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Preset struct {
	ID     string `json:"id"`
	MC     string `json:"mc"`
	Loader string `json:"loader"` // fabric | forge
	Mode   string `json:"mode"`   // pvp | survival
	Label  string `json:"label"`
	Sub    string `json:"sub"`
	Java   string `json:"-"`
}

var presets = []Preset{
	{ID: "1.8.9", MC: "1.8.9", Loader: "forge", Mode: "pvp", Label: "1.8.9", Sub: "PvP · Forge"},
	{ID: "1.21.11", MC: "1.21.11", Loader: "fabric", Mode: "survival", Label: "1.21.11", Sub: "Survival / Hardcore · Fabric"},
	{ID: "26.1.2", MC: "26.1.2", Loader: "fabric", Mode: "survival", Label: "26.1.2", Sub: "Survival / Hardcore · Fabric"},
	{ID: "26.2", MC: "26.2", Loader: "fabric", Mode: "survival", Label: "26.2", Sub: "Survival / Hardcore · Fabric"},
	{ID: "26.3", MC: "26.3", Loader: "fabric", Mode: "survival", Label: "26.3", Sub: "Survival / Hardcore · Fabric"},
	{ID: "26.4.1", MC: "26.4.1", Loader: "fabric", Mode: "survival", Label: "26.4.1", Sub: "Survival / Hardcore · Fabric"},
}

var recommended = map[string][]string{
	"fabric-base":     {"fabric-api", "sodium", "lithium", "ferrite-core", "immediatelyfast", "entityculling", "modernfix", "modmenu", "sodium-extra", "reeses-sodium-options", "appleskin", "mouse-tweaks", "iris", "xaeros-minimap", "xaeros-world-map", "no-chat-reports"},
	"fabric-survival": {"inventory-profiles-next", "litematica", "malilib", "tweakeroo", "jade", "shulkerboxtooltip", "lambdynamiclights", "afkz-motion-blur"},
	"forge-pvp":       {"entityculling", "foamfix", "fps-reducer"},
}

func findPreset(id string) (*Preset, error) {
	for i := range presets {
		if presets[i].ID == id {
			return &presets[i], nil
		}
	}
	return nil, fmt.Errorf("unbekannte Version %s", id)
}

func recommendedFor(p *Preset) []string {
	if p.Loader == "forge" {
		return recommended["forge-pvp"]
	}
	l := append(append([]string{}, recommended["fabric-base"]...), recommended["fabric-survival"]...)
	if ownModJar(p.MC) == nil { // nur mit eigener Mod gibt es einen eingebauten Zoom
		l = append(l, "zoomify")
	}
	return l
}

func profileKey(id string) string { return "hcclient-" + id }

// ---------- Loader ----------

func versionsDir() string { return filepath.Join(mcDir, "versions") }

func findInstalledVersionID(p *Preset) string {
	ents, _ := os.ReadDir(versionsDir())
	for _, e := range ents {
		n := e.Name()
		if !e.IsDir() {
			continue
		}
		if p.Loader == "fabric" && strings.HasPrefix(n, "fabric-loader-") && strings.HasSuffix(n, "-"+p.MC) {
			if _, err := os.Stat(filepath.Join(versionsDir(), n, n+".json")); err == nil {
				return n
			}
		}
		if p.Loader == "forge" && strings.Contains(n, "forge") && strings.HasPrefix(n, p.MC) {
			if _, err := os.Stat(filepath.Join(versionsDir(), n, n+".json")); err == nil {
				return n
			}
		}
	}
	return ""
}

func installFabric(p *Preset) (string, error) {
	var loaders []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := getJSON("https://meta.fabricmc.net/v2/versions/loader/"+p.MC, &loaders); err != nil {
		return "", err
	}
	lv := ""
	for _, l := range loaders {
		if l.Loader.Stable {
			lv = l.Loader.Version
			break
		}
	}
	if lv == "" {
		return "", fmt.Errorf("Fabric unterstützt %s (noch) nicht", p.MC)
	}
	var prof json.RawMessage
	if err := getJSON(fmt.Sprintf("https://meta.fabricmc.net/v2/versions/loader/%s/%s/profile/json", p.MC, lv), &prof); err != nil {
		return "", err
	}
	id := fmt.Sprintf("fabric-loader-%s-%s", lv, p.MC)
	dir := filepath.Join(versionsDir(), id)
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, id+".json"), prof, 0o644); err != nil {
		return "", err
	}
	// wie der offizielle Fabric-Installer: leere Platzhalter-Jar
	jar := filepath.Join(dir, id+".jar")
	if _, err := os.Stat(jar); err != nil {
		os.WriteFile(jar, nil, 0o644)
	}
	return id, nil
}

const forgeVer = "1.8.9-11.15.1.2318-1.8.9"

func findJava() string {
	var c []string
	if j := os.Getenv("JAVA_HOME"); j != "" {
		c = append(c, filepath.Join(j, "bin", "java.exe"), filepath.Join(j, "bin", "java"))
	}
	for _, root := range []string{filepath.Join(mcDir, "runtime"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Packages")} {
		filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() && (d.Name() == "javaw.exe" || d.Name() == "java.exe") && strings.Contains(path, "runtime") {
				c = append(c, path)
			}
			return nil
		})
	}
	for _, pf := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		for _, sub := range []string{"Java", "Eclipse Adoptium", "Microsoft", "Zulu"} {
			filepath.WalkDir(filepath.Join(pf, sub), func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && d.Name() == "java.exe" {
					c = append(c, path)
				}
				return nil
			})
		}
	}
	for _, x := range c {
		if st, err := os.Stat(x); err == nil && !st.IsDir() {
			return x
		}
	}
	if p, err := exec.LookPath("java"); err == nil {
		return p
	}
	return ""
}

func installForge(p *Preset) (string, error) {
	java := findJava()
	if java == "" {
		return "", fmt.Errorf("Kein Java gefunden. Starte einmal Minecraft 1.8.9 im offiziellen Launcher (lädt Java), dann nochmal hier versuchen")
	}
	// Installer braucht launcher_profiles.json
	lp := filepath.Join(mcDir, "launcher_profiles.json")
	if _, err := os.Stat(lp); err != nil {
		return "", fmt.Errorf("launcher_profiles.json fehlt – starte den offiziellen Minecraft Launcher einmal")
	}
	inst := filepath.Join(dataDir, "cache", "forge-"+forgeVer+"-installer.jar")
	u := "https://maven.minecraftforge.net/net/minecraftforge/forge/" + forgeVer + "/forge-" + forgeVer + "-installer.jar"
	if _, err := os.Stat(inst); err != nil {
		if err := download(u, inst, ""); err != nil {
			return "", err
		}
	}
	cmd := exec.Command(java, "-jar", inst, "--installClient", mcDir)
	cmd.Dir = filepath.Join(dataDir, "cache")
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		tail := string(out)
		if len(tail) > 400 {
			tail = tail[len(tail)-400:]
		}
		return "", fmt.Errorf("Forge-Installer fehlgeschlagen: %v %s", err, tail)
	}
	id := findInstalledVersionID(p)
	if id == "" {
		return "", fmt.Errorf("Forge installiert, aber Version nicht gefunden")
	}
	return id, nil
}

func ensureInstalled(p *Preset) (string, error) {
	id := findInstalledVersionID(p)
	if id != "" {
		return id, nil
	}
	if p.Loader == "forge" {
		return installForge(p)
	}
	return installFabric(p)
}

// ---------- Profil im offiziellen Launcher ----------

func launcherRunning() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	out, _ := exec.Command("tasklist", "/FI", "IMAGENAME eq MinecraftLauncher.exe", "/NH").Output()
	return strings.Contains(string(out), "MinecraftLauncher.exe")
}

func javaArgs(s Settings) string {
	mx := s.RamMB
	ms := 1024
	if mx >= 6144 {
		ms = 2048
	}
	a := fmt.Sprintf("-Xmx%dM -Xms%dM -XX:+UseG1GC", mx, ms)
	if !s.LowEnd {
		a += " -XX:+UnlockExperimentalVMOptions -XX:G1NewSizePercent=20 -XX:MaxGCPauseMillis=50"
	}
	return a
}

func writeProfile(p *Preset, versionID string, s Settings) error {
	lp := filepath.Join(mcDir, "launcher_profiles.json")
	raw, err := os.ReadFile(lp)
	if err != nil {
		return fmt.Errorf("launcher_profiles.json fehlt – starte den offiziellen Minecraft Launcher einmal")
	}
	bak := filepath.Join(dataDir, "backups")
	os.MkdirAll(bak, 0o755)
	os.WriteFile(filepath.Join(bak, "launcher_profiles."+time.Now().Format("20060102-150405")+".json"), raw, 0o644)
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("launcher_profiles.json nicht lesbar: %w", err)
	}
	profiles := map[string]json.RawMessage{}
	if doc["profiles"] != nil {
		json.Unmarshal(doc["profiles"], &profiles)
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	gameDir := instDir(p.ID)
	os.MkdirAll(filepath.Join(gameDir, "mods"), 0o755)
	prof := map[string]any{
		"name":          profPrefix + " · " + p.Label,
		"type":          "custom",
		"created":       now,
		"lastUsed":      now,
		"lastVersionId": versionID,
		"gameDir":       gameDir,
		"javaArgs":      javaArgs(s),
		"icon":          "Furnace",
	}
	// created der bestehenden HC-Profile behalten
	if old, ok := profiles[profileKey(p.ID)]; ok {
		var o map[string]any
		if json.Unmarshal(old, &o) == nil {
			if c, ok := o["created"]; ok {
				prof["created"] = c
			}
		}
	}
	pb, _ := json.Marshal(prof)
	profiles[profileKey(p.ID)] = pb
	doc["profiles"], _ = json.Marshal(profiles)
	out, _ := json.MarshalIndent(doc, "", "  ")
	tmp := lp + ".hctmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, lp)
}

func writeDefaultOptions(p *Preset, s Settings) {
	f := filepath.Join(instDir(p.ID), "options.txt")
	if _, err := os.Stat(f); err == nil || !s.LowEnd {
		return
	}
	var o string
	if p.MC == "1.8.9" {
		o = "renderDistance:6\nfancyGraphics:false\nparticles:2\nao:0\nclouds:0\nenableVsync:false\nmaxFps:120\nuseVbo:true\n"
	} else {
		o = "renderDistance:8\ngraphicsMode:0\nparticles:2\nao:false\ncloudStatus:\"off\"\nenableVsync:false\nmaxFps:120\nentityDistanceScaling:0.75\n"
	}
	os.WriteFile(f, []byte(o), 0o644)
}

func launchOfficial() error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("Start nur unter Windows (Profil ist geschrieben)")
	}
	for _, c := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Minecraft Launcher\MinecraftLauncher.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Minecraft Launcher\MinecraftLauncher.exe`),
	} {
		if _, err := os.Stat(c); err == nil {
			return exec.Command(c).Start()
		}
	}
	return exec.Command("explorer.exe", `shell:AppsFolder\Microsoft.4297127D64EC6_8wekyb3d8bbwe!Minecraft`).Start()
}
