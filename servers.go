package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Serverliste: servers.dat der Instanz (nur lesen) + Status per Server List Ping.

type SrvInfo struct {
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Online  bool   `json:"online"`
	Players int    `json:"players"`
	Max     int    `json:"max"`
	Motd    string `json:"motd"`
	Ping    int64  `json:"pingMs"`
}

func putVarInt(b *bytes.Buffer, v int) {
	u := uint32(v)
	for {
		if u&^0x7f == 0 {
			b.WriteByte(byte(u))
			return
		}
		b.WriteByte(byte(u&0x7f | 0x80))
		u >>= 7
	}
}

func readVarInt(r io.ByteReader) (int, error) {
	n, shift := 0, uint(0)
	for i := 0; i < 5; i++ {
		c, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n |= int(c&0x7f) << shift
		if c&0x80 == 0 {
			return n, nil
		}
		shift += 7
	}
	return 0, fmt.Errorf("varint zu lang")
}

func splitHostPort(ip string) (string, string) {
	if strings.HasPrefix(ip, "[") {
		if h, p, err := net.SplitHostPort(ip); err == nil {
			return h, p
		}
	}
	if i := strings.LastIndex(ip, ":"); i > 0 && strings.Count(ip, ":") == 1 {
		return ip[:i], ip[i+1:]
	}
	return ip, "25565"
}

func motdText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		s, _ := t["text"].(string)
		if ex, ok := t["extra"].([]any); ok {
			for _, e := range ex {
				s += motdText(e)
			}
		}
		return s
	}
	return ""
}

func pingServer(ip string) SrvInfo {
	host, port := splitHostPort(ip)
	res := SrvInfo{IP: ip}
	t0 := time.Now()
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 3*time.Second)
	if err != nil {
		return res
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	var hs bytes.Buffer
	putVarInt(&hs, 0)
	putVarInt(&hs, 47)
	putVarInt(&hs, len(host))
	hs.WriteString(host)
	pn, _ := strconv.Atoi(port)
	binary.Write(&hs, binary.BigEndian, uint16(pn))
	putVarInt(&hs, 1)
	var pkt bytes.Buffer
	putVarInt(&pkt, hs.Len())
	pkt.Write(hs.Bytes())
	pkt.Write([]byte{1, 0}) // Status Request
	if _, err := c.Write(pkt.Bytes()); err != nil {
		return res
	}
	br := bufioReader(c)
	if _, err := readVarInt(br); err != nil {
		return res
	}
	if id, err := readVarInt(br); err != nil || id != 0 {
		return res
	}
	n, err := readVarInt(br)
	if err != nil || n <= 0 || n > 1<<20 {
		return res
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(br, body); err != nil {
		return res
	}
	var j struct {
		Players struct {
			Online int `json:"online"`
			Max    int `json:"max"`
		} `json:"players"`
		Description any `json:"description"`
	}
	if json.Unmarshal(body, &j) != nil {
		return res
	}
	res.Online, res.Players, res.Max = true, j.Players.Online, j.Players.Max
	res.Motd = strings.TrimSpace(stripColors(motdText(j.Description)))
	res.Ping = time.Since(t0).Milliseconds()
	return res
}

func stripColors(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '§' {
			i++
			continue
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

func listServers(id string) []SrvInfo {
	d, err := readNBT(filepath.Join(instDir(id), "servers.dat"))
	if err != nil || d == nil {
		return []SrvInfo{}
	}
	l, _ := d["servers"].([]any)
	out := []SrvInfo{}
	for _, e := range l {
		m, _ := e.(map[string]any)
		ip, _ := m["ip"].(string)
		name, _ := m["name"].(string)
		if ip == "" {
			continue
		}
		out = append(out, SrvInfo{Name: name, IP: ip})
		if len(out) >= 8 {
			break
		}
	}
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := pingServer(out[i].IP)
			r.Name = out[i].Name
			out[i] = r
		}(i)
	}
	wg.Wait()
	return out
}

// Neueste Minecraft-Versionen aus dem offiziellen Manifest.
func mcNews() any {
	var m struct {
		Latest   struct{ Release, Snapshot string } `json:"latest"`
		Versions []struct {
			ID          string `json:"id"`
			Type        string `json:"type"`
			ReleaseTime string `json:"releaseTime"`
		} `json:"versions"`
	}
	if getJSON("https://piston-meta.mojang.com/mc/game/version_manifest_v2.json", &m) != nil {
		return []any{}
	}
	out := []map[string]string{}
	for _, v := range m.Versions {
		if v.ID == m.Latest.Release || v.ID == m.Latest.Snapshot {
			out = append(out, map[string]string{"id": v.ID, "type": v.Type, "date": v.ReleaseTime})
		}
	}
	return out
}

var newsMu sync.Mutex
var newsCache any
var newsAt time.Time

func registerServers(mux *http.ServeMux) {
	mux.HandleFunc("/api/servers", handle(func(r *http.Request) (any, error) {
		p, err := findPreset(r.URL.Query().Get("v"))
		if err != nil {
			return nil, err
		}
		return listServers(p.ID), nil
	}))
	mux.HandleFunc("/api/news", handle(func(r *http.Request) (any, error) {
		newsMu.Lock()
		defer newsMu.Unlock()
		if newsCache == nil || time.Since(newsAt) > 30*time.Minute {
			newsCache, newsAt = mcNews(), time.Now()
		}
		return map[string]any{"versions": newsCache, "client": clientNews, "appVersion": appVersion}, nil
	}))
	_ = os.Stat
}

const clientNews = "0.2.9: Suchfeld in „Mods finden“ nimmt wieder Eingaben an, verständlichere Update-Fehler, Zoomify wird durch den eigenen Zoom ersetzt, Spielmenü auch für 26.4.1. Davor: eigenes App-Fenster mit Setup, Ressourcenpakete und Shader von Modrinth, Panoramen-Hintergründe, neue Übersicht mit Welten, Statistik, Screenshots und Serverliste."

func bufioReader(c net.Conn) *bufio.Reader { return bufio.NewReader(c) }
