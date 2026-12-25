package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---- minimale NBT-Leser (nur lesen, Welten werden nie verändert) ----

type nbtR struct {
	b []byte
	p int
}

func (r *nbtR) u8() byte   { v := r.b[r.p]; r.p++; return v }
func (r *nbtR) i16() int   { v := int(int16(binary.BigEndian.Uint16(r.b[r.p:]))); r.p += 2; return v }
func (r *nbtR) i32() int32 { v := int32(binary.BigEndian.Uint32(r.b[r.p:])); r.p += 4; return v }
func (r *nbtR) i64() int64 { v := int64(binary.BigEndian.Uint64(r.b[r.p:])); r.p += 8; return v }
func (r *nbtR) str() string {
	n := int(binary.BigEndian.Uint16(r.b[r.p:]))
	r.p += 2
	s := string(r.b[r.p : r.p+n])
	r.p += n
	return s
}

func (r *nbtR) val(t byte, depth int) any {
	if depth > 24 {
		panic("nbt zu tief")
	}
	switch t {
	case 1:
		return int64(int8(r.u8()))
	case 2:
		return int64(r.i16())
	case 3:
		return int64(r.i32())
	case 4:
		return r.i64()
	case 5:
		return float64(math.Float32frombits(uint32(r.i32())))
	case 6:
		return math.Float64frombits(uint64(r.i64()))
	case 7:
		n := int(r.i32())
		r.p += n
		return nil
	case 8:
		return r.str()
	case 9:
		et := r.u8()
		n := int(r.i32())
		l := []any{}
		for i := 0; i < n; i++ {
			l = append(l, r.val(et, depth+1))
		}
		return l
	case 10:
		m := map[string]any{}
		for {
			t := r.u8()
			if t == 0 {
				return m
			}
			k := r.str()
			m[k] = r.val(t, depth+1)
		}
	case 11:
		r.p += 4 * int(r.i32())
		return nil
	case 12:
		r.p += 8 * int(r.i32())
		return nil
	}
	panic("nbt unbekannt")
}

func readNBT(path string) (m map[string]any, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	var src io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		src = zr
	}
	b, err := io.ReadAll(io.LimitReader(src, 8<<20))
	if err != nil {
		return nil, err
	}
	defer func() {
		if e := recover(); e != nil {
			m, err = nil, fmt.Errorf("level.dat nicht lesbar")
		}
	}()
	r := &nbtR{b: b}
	if r.u8() != 10 {
		return nil, fmt.Errorf("kein NBT")
	}
	r.str()
	v, _ := r.val(10, 0).(map[string]any)
	return v, nil
}

func nint(m map[string]any, k string) (int64, bool) {
	v, ok := m[k].(int64)
	return v, ok
}

// ---- Welten ----

type World struct {
	Folder     string `json:"folder"`
	Name       string `json:"name"`
	Mode       string `json:"mode"` // survival | creative | adventure | spectator
	Hardcore   bool   `json:"hardcore"`
	LastPlayed int64  `json:"lastPlayed"` // ms
	Icon       bool   `json:"icon"`
	PlaySec    int64  `json:"playSec"`
	Deaths     int64  `json:"deaths"`
	Kills      int64  `json:"kills"`
	HasStats   bool   `json:"hasStats"`
}

func worldStats(dir string) (play, deaths, kills int64, ok bool) {
	ents, _ := os.ReadDir(filepath.Join(dir, "stats"))
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "stats", e.Name()))
		if err != nil {
			continue
		}
		var j map[string]any
		if json.Unmarshal(b, &j) != nil {
			continue
		}
		num := func(v any) int64 { f, _ := v.(float64); return int64(f) }
		if st, _ := j["stats"].(map[string]any); st != nil { // 1.13+
			c, _ := st["minecraft:custom"].(map[string]any)
			p := num(c["minecraft:play_time"])
			if p == 0 {
				p = num(c["minecraft:play_one_minute"])
			}
			play += p / 20
			deaths += num(c["minecraft:deaths"])
			kills += num(c["minecraft:mob_kills"])
			ok = true
		} else if _, has := j["stat.playOneMinute"]; has || j["stat.deaths"] != nil { // 1.8
			play += num(j["stat.playOneMinute"]) / 20
			deaths += num(j["stat.deaths"])
			kills += num(j["stat.mobKills"])
			ok = true
		}
	}
	return
}

func listWorlds(id string) []World {
	root := filepath.Join(instDir(id), "saves")
	ents, _ := os.ReadDir(root)
	out := []World{}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		d, err := readNBT(filepath.Join(dir, "level.dat"))
		if err != nil || d == nil {
			continue
		}
		data, _ := d["Data"].(map[string]any)
		if data == nil {
			continue
		}
		w := World{Folder: e.Name(), Name: e.Name(), Mode: "survival"}
		if s, ok := data["LevelName"].(string); ok && s != "" {
			w.Name = s
		}
		if g, ok := nint(data, "GameType"); ok {
			w.Mode = []string{"survival", "creative", "adventure", "spectator"}[int(g)&3]
		}
		if h, ok := nint(data, "hardcore"); ok && h == 1 {
			w.Hardcore = true
		}
		if ds, _ := data["difficulty_settings"].(map[string]any); ds != nil {
			if h, ok := nint(ds, "hardcore"); ok && h == 1 {
				w.Hardcore = true
			}
		}
		if lp, ok := nint(data, "LastPlayed"); ok {
			w.LastPlayed = lp
		}
		if _, err := os.Stat(filepath.Join(dir, "icon.png")); err == nil {
			w.Icon = true
		}
		w.PlaySec, w.Deaths, w.Kills, w.HasStats = worldStats(dir)
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastPlayed > out[j].LastPlayed })
	return out
}

// ---- Screenshots ----

type Shot struct {
	File string `json:"file"`
	Time int64  `json:"time"`
}

func listShots(id string, n int) []Shot {
	dir := filepath.Join(instDir(id), "screenshots")
	ents, _ := os.ReadDir(dir)
	out := []Shot{}
	for _, e := range ents {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if e.IsDir() || (ext != ".png" && ext != ".jpg") {
			continue
		}
		if i, err := e.Info(); err == nil {
			out = append(out, Shot{e.Name(), i.ModTime().Unix()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// ---- Mod-Updates (Modrinth, Hash-basiert) ----

type ModUpd struct {
	File    string `json:"file"`
	Title   string `json:"title"`
	From    string `json:"from"`
	To      string `json:"to"`
	url     string
	newName string
	sha512  string
}

func modHashes(id string) map[string]string { // sha1 -> dateiname (inkl. .disabled)
	dir := filepath.Join(instDir(id), "mods")
	ents, _ := os.ReadDir(dir)
	out := map[string]string{}
	for _, e := range ents {
		n := e.Name()
		base := strings.TrimSuffix(n, ".disabled")
		if e.IsDir() || !strings.HasSuffix(base, ".jar") || base == "hcclient.jar" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		s := sha1.Sum(b)
		out[hex.EncodeToString(s[:])] = n
	}
	return out
}

func findModUpdates(p *Preset) ([]ModUpd, error) {
	hs := modHashes(p.ID)
	if len(hs) == 0 {
		return nil, nil
	}
	hl := []string{}
	for h := range hs {
		hl = append(hl, h)
	}
	body, _ := json.Marshal(map[string]any{"hashes": hl, "algorithm": "sha1", "loaders": []string{p.Loader}, "game_versions": []string{p.MC}})
	req, _ := http.NewRequest("POST", "https://api.modrinth.com/v2/version_files/update", bytes.NewReader(body))
	req.Header.Set("User-Agent", "HC-Client-Launcher/0.1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Modrinth HTTP %d", resp.StatusCode)
	}
	var latest map[string]MRVersion
	if err := json.NewDecoder(resp.Body).Decode(&latest); err != nil {
		return nil, err
	}
	meta := loadMeta(p.ID)
	out := []ModUpd{}
	for h, file := range hs {
		v, ok := latest[h]
		if !ok {
			continue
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
		if f == nil || !strings.HasSuffix(strings.ToLower(f.Filename), ".jar") || strings.EqualFold(f.Hashes["sha1"], h) {
			continue
		}
		base := strings.TrimSuffix(file, ".disabled")
		m := meta[base]
		t := m.Title
		if t == "" {
			t = strings.TrimSuffix(base, ".jar")
		}
		out = append(out, ModUpd{File: file, Title: t, From: m.Version, To: v.Number, url: f.URL, newName: f.Filename, sha512: f.Hashes["sha512"]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

// Alte Dateien werden gesichert, nie gelöscht.
func applyModUpdates(p *Preset) (int, string, error) {
	ups, err := findModUpdates(p)
	if err != nil {
		return 0, "", err
	}
	if len(ups) == 0 {
		return 0, "", nil
	}
	bk := filepath.Join(dataDir, "backups", "mods-"+p.ID+"-"+time.Now().Format("20060102-150405"))
	os.MkdirAll(bk, 0o755)
	dir := filepath.Join(instDir(p.ID), "mods")
	meta := loadMeta(p.ID)
	n := 0
	for _, u := range ups {
		dest := filepath.Join(dir, u.newName)
		if err := download(u.url, dest+".new", u.sha512); err != nil {
			continue
		}
		if os.Rename(filepath.Join(dir, u.File), filepath.Join(bk, u.File)) != nil {
			os.Remove(dest + ".new")
			continue
		}
		disabled := strings.HasSuffix(u.File, ".disabled")
		final := dest
		if disabled {
			final += ".disabled"
		}
		os.Rename(dest+".new", final)
		old := strings.TrimSuffix(u.File, ".disabled")
		mm := meta[old]
		delete(meta, old)
		mm.Version = u.To
		meta[u.newName] = mm
		n++
	}
	saveMeta(p.ID, meta)
	return n, bk, nil
}

func registerHome(mux *http.ServeMux) {
	mux.HandleFunc("/api/home", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"worlds": listWorlds(p.ID), "shots": listShots(p.ID, 8)}, nil
	}))
	mux.HandleFunc("/api/shot", func(w http.ResponseWriter, r *http.Request) {
		p, err := findPreset(r.URL.Query().Get("v"))
		f := filepath.Base(r.URL.Query().Get("f"))
		if err != nil || f == "." || f == string(filepath.Separator) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=300")
		http.ServeFile(w, r, filepath.Join(instDir(p.ID), "screenshots", f))
	})
	mux.HandleFunc("/api/world/icon", func(w http.ResponseWriter, r *http.Request) {
		p, err := findPreset(r.URL.Query().Get("v"))
		f := filepath.Base(r.URL.Query().Get("f"))
		if err != nil || f == "." {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=300")
		http.ServeFile(w, r, filepath.Join(instDir(p.ID), "saves", f, "icon.png"))
	})
	mux.HandleFunc("/api/mods/updates", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		u, err := findModUpdates(p)
		if u == nil {
			u = []ModUpd{}
		}
		return map[string]any{"updates": u}, err
	}))
	mux.HandleFunc("/api/mods/updateall", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		n, bk, err := applyModUpdates(p)
		return map[string]any{"updated": n, "backup": bk}, err
	}))
}
