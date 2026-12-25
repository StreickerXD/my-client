package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Ressourcenpakete und Shader von Modrinth – gleiche Ordner wie im Spiel (resourcepacks / shaderpacks).

func packDir(id, kind string) (string, string, error) {
	switch kind {
	case "resourcepack":
		return filepath.Join(instDir(id), "resourcepacks"), "resourcepack", nil
	case "shader":
		return filepath.Join(instDir(id), "shaderpacks"), "shader", nil
	}
	return "", "", fmt.Errorf("unbekannte Art: %s", kind)
}

func searchPacks(kind, mc, query string, offset int) (any, error) {
	facets := fmt.Sprintf(`[["project_type:%s"],["versions:%s"]]`, kind, mc)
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

func installPack(id, mc, kind, project string) (string, error) {
	dir, _, err := packDir(id, kind)
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("game_versions", `["`+mc+`"]`)
	var vs []MRVersion
	if err := getJSON("https://api.modrinth.com/v2/project/"+url.PathEscape(project)+"/version?"+q.Encode(), &vs); err != nil {
		return "", err
	}
	if len(vs) == 0 {
		return "", fmt.Errorf("keine Fassung für Minecraft %s", mc)
	}
	v := vs[0]
	var f *MRFile
	for i := range v.Files {
		if v.Files[i].Primary {
			f = &v.Files[i]
		}
	}
	if f == nil && len(v.Files) > 0 {
		f = &v.Files[0]
	}
	if f == nil || !strings.HasSuffix(strings.ToLower(f.Filename), ".zip") {
		return "", fmt.Errorf("keine .zip-Datei in dieser Version")
	}
	name := filepath.Base(f.Filename)
	if err := download(f.URL, filepath.Join(dir, name), f.Hashes["sha512"]); err != nil {
		return "", err
	}
	return name, nil
}

func listPacks(id, kind string) []map[string]any {
	dir, _, err := packDir(id, kind)
	out := []map[string]any{}
	if err != nil {
		return out
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(n), ".zip") {
			continue
		}
		var size int64
		if i, err := e.Info(); err == nil {
			size = i.Size() / 1024
		}
		out = append(out, map[string]any{"file": n, "sizeKB": size})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["file"].(string) < out[j]["file"].(string) })
	return out
}

func registerPacks(mux *http.ServeMux) {
	mux.HandleFunc("/api/packs/search", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		kind := r.URL.Query().Get("kind")
		if _, _, err := packDir(p.ID, kind); err != nil {
			return nil, err
		}
		return searchPacks(kind, p.MC, r.URL.Query().Get("q"), 0)
	}))
	mux.HandleFunc("/api/packs/add", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V, Kind, Project string }](r)
		p, err := findPreset(b.V)
		if err != nil {
			return nil, err
		}
		n, err := installPack(p.ID, p.MC, b.Kind, b.Project)
		return map[string]any{"file": n}, err
	}))
	mux.HandleFunc("/api/packs/list", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		return listPacks(p.ID, r.URL.Query().Get("kind")), nil
	}))
	mux.HandleFunc("/api/packs/remove", handle(func(r *http.Request) (any, error) {
		b := body[struct{ V, Kind, File string }](r)
		p, err := findPreset(b.V)
		if err != nil {
			return nil, err
		}
		dir, _, err := packDir(p.ID, b.Kind)
		if err != nil {
			return nil, err
		}
		return "ok", os.Remove(filepath.Join(dir, filepath.Base(b.File)))
	}))
}
