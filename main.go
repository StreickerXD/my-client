package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed ui/index.html
var indexHTML []byte

//go:embed assets/hcclient.jar
var hcClientJar []byte

var _ embed.FS

// Name an EINER Stelle ändern (Anzeigename, Logo-Kürzel, Profilname, Release-Datei, Update-Quelle).
const (
	appName    = "MY Client"
	appMark    = "MY"
	profPrefix = "MY"
	assetName  = "MY-Client.exe"
	dataFolder = "HC-Client" // Datenordner bleibt, damit vorhandene Mods/Profile erhalten bleiben
)
const port = "47831"

var (
	dataDir  string // %APPDATA%\HC-Client
	mcDir    string // %APPDATA%\.minecraft
	lastPing time.Time
	pingMu   sync.Mutex
	pinged   bool
)

func initDirs() {
	roaming := os.Getenv("APPDATA")
	if roaming == "" {
		h, _ := os.UserHomeDir()
		roaming = filepath.Join(h, ".config")
	}
	dataDir = os.Getenv("HCC_DATA")
	if dataDir == "" {
		dataDir = filepath.Join(roaming, dataFolder)
	}
	mcDir = os.Getenv("HCC_MC")
	if mcDir == "" {
		mcDir = filepath.Join(roaming, ".minecraft")
	}
	os.MkdirAll(dataDir, 0o755)
}

func writeJSON(w http.ResponseWriter, v any, code int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func handle(fn func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		if err != nil {
			writeJSON(w, map[string]string{"error": err.Error()}, 400)
			return
		}
		writeJSON(w, v, 200)
	}
}

func body[T any](r *http.Request) T {
	var t T
	json.NewDecoder(r.Body).Decode(&t)
	return t
}

func openWindow(url string) {
	if runtime.GOOS != "windows" {
		fmt.Println("UI:", url)
		return
	}
	cands := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Google\Chrome\Application\chrome.exe`),
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			exec.Command(c, "--app="+url, "--user-data-dir="+filepath.Join(dataDir, "window"),
				"--window-size=1200,760", "--no-first-run", "--disable-extensions").Start()
			return
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func main() {
	initDirs()
	url := "http://127.0.0.1:" + port
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil { // läuft schon: nur Fenster öffnen
		openWindow(url)
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(strings.NewReplacer("{{NAME}}", appName, "{{MARK}}", appMark).Replace(string(indexHTML))))
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		pingMu.Lock()
		lastPing, pinged = time.Now(), true
		pingMu.Unlock()
		w.Write([]byte("ok"))
	})
	registerAPI(mux)
	go func() {
		start := time.Now()
		for range time.Tick(2 * time.Second) {
			if os.Getenv("HCC_NOEXIT") != "" {
				continue
			}
			pingMu.Lock()
			p, lp := pinged, lastPing
			pingMu.Unlock()
			if (!p && time.Since(start) > 60*time.Second) || (p && time.Since(lp) > 15*time.Second) {
				os.Exit(0)
			}
		}
	}()
	if os.Getenv("HCC_NOEXIT") == "" {
		openWindow(url)
	} else {
		fmt.Println("UI:", url)
	}
	http.Serve(ln, mux)
}
