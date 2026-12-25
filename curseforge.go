package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type CFInstance struct {
	Name   string `json:"name"`
	Dir    string `json:"dir"`
	MC     string `json:"mc"`
	Loader string `json:"loader"`
	Mods   int    `json:"mods"`
	Saves  int    `json:"saves"`
	Preset string `json:"preset"` // passende Version in MY Client oder ""
}

func cfRoots(extra string) []string {
	r := []string{}
	if extra != "" {
		r = append(r, extra)
	}
	if h, err := os.UserHomeDir(); err == nil {
		r = append(r, filepath.Join(h, "curseforge", "minecraft", "Instances"))
	}
	return r
}

func countFiles(dir, suffix string) int {
	n := 0
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if suffix == "" && e.IsDir() || suffix != "" && strings.HasSuffix(e.Name(), suffix) {
			n++
		}
	}
	return n
}

func scanCurseForge(extra string) []CFInstance {
	out := []CFInstance{}
	for _, root := range cfRoots(extra) {
		ents, _ := os.ReadDir(root)
		for _, e := range ents {
			dir := filepath.Join(root, e.Name())
			b, err := os.ReadFile(filepath.Join(dir, "minecraftinstance.json"))
			if err != nil {
				continue
			}
			var mi struct {
				GameVersion   string `json:"gameVersion"`
				BaseModLoader *struct {
					Name string `json:"name"`
				} `json:"baseModLoader"`
			}
			if json.Unmarshal(b, &mi) != nil {
				continue
			}
			ci := CFInstance{Name: e.Name(), Dir: dir, MC: mi.GameVersion, Loader: "vanilla",
				Mods: countFiles(filepath.Join(dir, "mods"), ".jar"), Saves: countFiles(filepath.Join(dir, "saves"), "")}
			if mi.BaseModLoader != nil {
				n := strings.ToLower(mi.BaseModLoader.Name)
				switch {
				case strings.HasPrefix(n, "fabric"):
					ci.Loader = "fabric"
				case strings.HasPrefix(n, "forge"):
					ci.Loader = "forge"
				default:
					ci.Loader = strings.SplitN(n, "-", 2)[0]
				}
			}
			for _, p := range presets {
				if p.MC == ci.MC && p.Loader == ci.Loader {
					ci.Preset = p.ID
				}
			}
			out = append(out, ci)
		}
	}
	return out
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	os.MkdirAll(filepath.Dir(dst), 0o755)
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func copyTree(src, dst string) (int, error) {
	n := 0
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		t := filepath.Join(dst, rel)
		if _, e := os.Stat(t); e == nil {
			return nil // nie überschreiben
		}
		n++
		return copyFile(p, t)
	})
	return n, err
}

// importCurseForge KOPIERT. Das Original bleibt unberührt, vorhandene Dateien werden nicht überschrieben.
func importCurseForge(dir, presetID string, mods, saves bool) (map[string]int, error) {
	if _, err := os.Stat(filepath.Join(dir, "minecraftinstance.json")); err != nil {
		return nil, fmt.Errorf("kein CurseForge-Ordner")
	}
	p, err := findPreset(presetID)
	if err != nil {
		return nil, err
	}
	res := map[string]int{}
	if mods {
		ents, _ := os.ReadDir(filepath.Join(dir, "mods"))
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || !(strings.HasSuffix(n, ".jar") || strings.HasSuffix(n, ".jar.disabled")) {
				continue
			}
			t := filepath.Join(instDir(p.ID), "mods", n)
			if _, err := os.Stat(t); err == nil {
				continue
			}
			if err := copyFile(filepath.Join(dir, "mods", n), t); err != nil {
				return res, err
			}
			res["mods"]++
		}
	}
	if saves {
		n, err := copyTree(filepath.Join(dir, "saves"), filepath.Join(instDir(p.ID), "saves"))
		res["files"] = n
		if err != nil {
			return res, err
		}
	}
	return res, nil
}
