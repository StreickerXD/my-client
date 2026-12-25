package main

import (
	"log"
	"bytes"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var httpc = &http.Client{Timeout: 120 * time.Second}

func getJSON(u string, out any) error {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "HC-Client-Launcher/0.1")
	resp, err := httpc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		log.Printf("HTTP %d für %s", resp.StatusCode, u)
		if resp.StatusCode == 403 || resp.StatusCode == 429 {
			return fmt.Errorf("Der Server hat die Anfrage abgelehnt (HTTP %d). Bei GitHub ist das meist das Abfragelimit: in etwa einer Stunde nochmal versuchen", resp.StatusCode)
		}
		return fmt.Errorf("Server antwortet mit Fehler (HTTP %d)", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func download(u, dest, sha512hex string) error {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "HC-Client-Launcher/0.1")
	resp, err := httpc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Download fehlgeschlagen (HTTP %d)", resp.StatusCode)
	}
	os.MkdirAll(filepath.Dir(dest), 0o755)
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha512.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if sha512hex != "" && hex.EncodeToString(h.Sum(nil)) != sha512hex {
		os.Remove(tmp)
		return fmt.Errorf("Prüfsumme stimmt nicht – Datei verworfen")
	}
	return os.Rename(tmp, dest)
}

type MRFile struct {
	URL      string            `json:"url"`
	Filename string            `json:"filename"`
	Primary  bool              `json:"primary"`
	Hashes   map[string]string `json:"hashes"`
}
type MRDep struct {
	ProjectID string `json:"project_id"`
	Type      string `json:"dependency_type"`
}
type MRVersion struct {
	ID        string   `json:"id"`
	ProjectID string   `json:"project_id"`
	Name      string   `json:"name"`
	Number    string   `json:"version_number"`
	Files     []MRFile `json:"files"`
	Deps      []MRDep  `json:"dependencies"`
}
type MRProject struct {
	Icon  string `json:"icon_url"`
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

func latestVersion(project, mc, loader string) (*MRVersion, error) {
	q := url.Values{}
	q.Set("game_versions", `["`+mc+`"]`)
	q.Set("loaders", `["`+loader+`"]`)
	var vs []MRVersion
	if err := getJSON("https://api.modrinth.com/v2/project/"+url.PathEscape(project)+"/version?"+q.Encode(), &vs); err != nil {
		return nil, err
	}
	if len(vs) == 0 {
		return nil, fmt.Errorf("keine Version für %s %s", loader, mc)
	}
	return &vs[0], nil
}

func searchMods(mc, loader, query string, offset int) (any, error) {
	facets := fmt.Sprintf(`[["project_type:mod"],["categories:%s"],["versions:%s"]]`, loader, mc)
	q := url.Values{}
	q.Set("query", query)
	q.Set("facets", facets)
	q.Set("limit", "20")
	q.Set("offset", fmt.Sprint(offset))
	if query == "" {
		q.Set("index", "downloads")
	}
	var res struct {
		Hits []struct {
			ProjectID   string `json:"project_id"`
			Slug        string `json:"slug"`
			Title       string `json:"title"`
			Description string `json:"description"`
			IconURL     string `json:"icon_url"`
			Downloads   int    `json:"downloads"`
			Author      string `json:"author"`
		} `json:"hits"`
		Total int `json:"total_hits"`
	}
	if err := getJSON("https://api.modrinth.com/v2/search?"+q.Encode(), &res); err != nil {
		return nil, err
	}
	return res, nil
}

// ---- Instanz-Mod-Verwaltung ----

type ModMeta struct {
	ProjectID string `json:"projectId"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	Version   string `json:"version"`
	Icon      string `json:"icon,omitempty"`
	Miss      bool   `json:"miss,omitempty"`
}

func instDir(id string) string { return filepath.Join(dataDir, "instances", id) }

func loadMeta(id string) map[string]ModMeta {
	m := map[string]ModMeta{}
	b, err := os.ReadFile(filepath.Join(instDir(id), "hc-mods.json"))
	if err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}
func saveMeta(id string, m map[string]ModMeta) {
	b, _ := json.MarshalIndent(m, "", "  ")
	os.WriteFile(filepath.Join(instDir(id), "hc-mods.json"), b, 0o644)
}

// installMod lädt Mod + Pflicht-Abhängigkeiten. Gibt Liste installierter Titel zurück.
func installMod(id, mc, loader, project string, seen map[string]bool) ([]string, error) {
	v, err := latestVersion(project, mc, loader)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", project, err)
	}
	if seen[v.ProjectID] {
		return nil, nil
	}
	seen[v.ProjectID] = true
	meta := loadMeta(id)
	for fn, m := range meta {
		if m.ProjectID == v.ProjectID {
			if _, err := os.Stat(filepath.Join(instDir(id), "mods", fn)); err == nil {
				return nil, nil // schon da (an oder aus)
			}
			if _, err := os.Stat(filepath.Join(instDir(id), "mods", fn+".disabled")); err == nil {
				return nil, nil
			}
		}
	}
	var f *MRFile
	for i := range v.Files {
		if v.Files[i].Primary {
			f = &v.Files[i]
		}
	}
	if f == nil && len(v.Files) > 0 {
		f = &v.Files[0]
	}
	if f == nil || !strings.HasSuffix(strings.ToLower(f.Filename), ".jar") {
		return nil, fmt.Errorf("%s: keine .jar-Datei", project)
	}
	var proj MRProject
	getJSON("https://api.modrinth.com/v2/project/"+v.ProjectID, &proj)
	if err := download(f.URL, filepath.Join(instDir(id), "mods", f.Filename), f.Hashes["sha512"]); err != nil {
		return nil, err
	}
	meta = loadMeta(id)
	meta[f.Filename] = ModMeta{ProjectID: v.ProjectID, Slug: proj.Slug, Title: proj.Title, Version: v.Number, Icon: proj.Icon}
	saveMeta(id, meta)
	done := []string{proj.Title}
	for _, d := range v.Deps {
		if d.Type == "required" && d.ProjectID != "" {
			sub, err := installMod(id, mc, loader, d.ProjectID, seen)
			if err == nil {
				done = append(done, sub...)
			}
		}
	}
	return done, nil
}

type ModEntry struct {
	Icon    string `json:"icon"`
	File    string `json:"file"`
	Title   string `json:"title"`
	Version string `json:"version"`
	Enabled bool   `json:"enabled"`
	SizeKB  int64  `json:"sizeKB"`
	Slug    string `json:"slug"`
}

func listMods(id string) []ModEntry {
	enrichMods(id)
	meta := loadMeta(id)
	out := []ModEntry{}
	ents, _ := os.ReadDir(filepath.Join(instDir(id), "mods"))
	for _, e := range ents {
		n := e.Name()
		en := true
		base := n
		if strings.HasSuffix(n, ".jar.disabled") {
			en = false
			base = strings.TrimSuffix(n, ".disabled")
		} else if !strings.HasSuffix(n, ".jar") {
			continue
		}
		info, _ := e.Info()
		me := ModEntry{File: n, Title: strings.TrimSuffix(base, ".jar"), Enabled: en}
		if info != nil {
			me.SizeKB = info.Size() / 1024
		}
		if m, ok := meta[base]; ok && !m.Miss {
			me.Title, me.Version, me.Slug, me.Icon = m.Title, m.Version, m.Slug, m.Icon
		}
		if base == "hcclient.jar" {
			me.Title, me.Version = appName+" Mod", ""
		}
		out = append(out, me)
	}
	return out
}

// enrichMods erkennt Jars ohne Metadaten (z. B. aus CurseForge) über ihren SHA-1 bei Modrinth
// und holt Name + Logo. Unbekannte Jars werden einmal markiert und nicht erneut abgefragt.
func enrichMods(id string) {
	meta := loadMeta(id)
	dir := filepath.Join(instDir(id), "mods")
	ents, _ := os.ReadDir(dir)
	hashes := map[string]string{} // sha1 -> basename
	for _, e := range ents {
		n := e.Name()
		base := strings.TrimSuffix(n, ".disabled")
		if e.IsDir() || !strings.HasSuffix(base, ".jar") || base == "hcclient.jar" {
			continue
		}
		if _, ok := meta[base]; ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		s := sha1.Sum(b)
		hashes[hex.EncodeToString(s[:])] = base
	}
	// vorhandene Einträge ohne Logo nachladen
	need := []string{}
	for _, mm := range meta {
		if mm.ProjectID != "" && mm.Icon == "" && !mm.Miss {
			need = append(need, `"`+mm.ProjectID+`"`)
		}
	}
	if len(need) > 0 {
		var ps []MRProject
		if getJSON("https://api.modrinth.com/v2/projects?ids=%5B"+url.QueryEscape(strings.Join(need, ","))+"%5D", &ps) == nil {
			ic := map[string]string{}
			for _, p := range ps {
				ic[p.ID] = p.Icon
			}
			for k, mm := range meta {
				if i, ok := ic[mm.ProjectID]; ok && mm.Icon == "" {
					mm.Icon = i
					meta[k] = mm
				}
			}
			saveMeta(id, meta)
		}
	}
	if len(hashes) == 0 {
		return
	}
	hl := []string{}
	for h := range hashes {
		hl = append(hl, h)
	}
	reqb, _ := json.Marshal(map[string]any{"hashes": hl, "algorithm": "sha1"})
	req, _ := http.NewRequest("POST", "https://api.modrinth.com/v2/version_files", bytes.NewReader(reqb))
	req.Header.Set("User-Agent", "HC-Client-Launcher/0.1")
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 15 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return
	}
	var found map[string]MRVersion
	if json.NewDecoder(resp.Body).Decode(&found) != nil {
		return
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, v := range found {
		if !seen[v.ProjectID] {
			seen[v.ProjectID] = true
			ids = append(ids, `"`+v.ProjectID+`"`)
		}
	}
	projs := map[string]MRProject{}
	if len(ids) > 0 {
		var ps []MRProject
		if getJSON("https://api.modrinth.com/v2/projects?ids=%5B"+url.QueryEscape(strings.Join(ids, ","))+"%5D", &ps) == nil {
			for _, p := range ps {
				projs[p.ID] = p
			}
		}
	}
	for h, base := range hashes {
		if v, ok := found[h]; ok {
			p := projs[v.ProjectID]
			meta[base] = ModMeta{ProjectID: v.ProjectID, Slug: p.Slug, Title: p.Title, Version: v.Number, Icon: p.Icon}
		} else {
			meta[base] = ModMeta{Miss: true}
		}
	}
	saveMeta(id, meta)
}

// iconCache lädt Modrinth-Logos einmal und liefert sie danach von der Platte.
func iconHandler(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("u")
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" || pu.Host != "cdn.modrinth.com" {
		http.NotFound(w, r)
		return
	}
	s := sha1.Sum([]byte(u))
	f := filepath.Join(dataDir, "cache", "icons", hex.EncodeToString(s[:]))
	if _, err := os.Stat(f); err != nil {
		if err := download(u, f, ""); err != nil {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "max-age=604800")
	http.ServeFile(w, r, f)
}
