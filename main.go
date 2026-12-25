package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

//go:embed ui/index.html
var indexHTML []byte

//go:embed assets/pixel.ttf
var fontTTF []byte

//go:embed assets/mod/*.jar
var ownModFS embed.FS

// Eigene Mod je Minecraft-Version: assets/mod/<mc>.jar. Fehlt die Datei, gibt es dort noch kein Spielmenü.
func ownModJar(mc string) []byte {
	b, err := ownModFS.ReadFile("assets/mod/" + mc + ".jar")
	if err != nil {
		return nil
	}
	return b
}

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

var nativeMode bool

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

func initLog() {
	p := filepath.Join(dataDir, "client.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 512<<10 {
		os.Rename(p, p+".old")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags)
	debug.SetCrashOutput(f, debug.CrashOptions{}) // harte Abstürze (fatal error) landen auch hier
	log.Printf("--- Start %s %s (%s) ---", appName, appVersion, runtime.GOOS)
}

func main() {
	initDirs()
	initLog()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("ABSTURZ: %v\n%s", r, debug.Stack())
			os.Exit(2)
		}
	}()
	base := "http://127.0.0.1:" + port
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil { // Port belegt: läuft schon eine Instanz?
		var v struct{ Version string }
		c := &http.Client{Timeout: 2 * time.Second}
		if r, e := c.Get(base + "/api/version"); e == nil {
			json.NewDecoder(r.Body).Decode(&v)
			r.Body.Close()
		}
		if v.Version == appVersion {
			allowForeground()
			if r, e := c.Post(base+"/api/focus", "text/plain", nil); e == nil {
				r.Body.Close()
				if r.StatusCode == 200 {
					return
				}
			}
			openWindow(base)
			return
		}
		// alte Version läuft noch: beenden lassen und übernehmen
		if r, e := c.Post(base+"/api/quit", "text/plain", nil); e == nil {
			r.Body.Close()
		}
		for i := 0; i < 15 && ln == nil; i++ {
			time.Sleep(300 * time.Millisecond)
			ln, _ = net.Listen("tcp", "127.0.0.1:"+port)
		}
		if ln == nil { // alte Version kann nicht beendet werden: freien Port nehmen
			ln, err = net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return
			}
		}
	}
	url := "http://127.0.0.1:" + fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page := indexHTML
		if f := os.Getenv("HCC_UI"); f != "" { // nur Entwicklung: UI von Platte
			if b, err := os.ReadFile(f); err == nil {
				page = b
			}
		}
		w.Write([]byte(strings.NewReplacer("{{NAME}}", appName, "{{MARK}}", appMark).Replace(string(page))))
	})
	mux.HandleFunc("/bg/", func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		w.Header().Set("Cache-Control", "max-age=3600")
		for _, d := range bgDirs() {
			if _, err := os.Stat(filepath.Join(d, name)); err == nil {
				http.ServeFile(w, r, filepath.Join(d, name))
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/font.ttf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "font/ttf")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(fontTTF)
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		pingMu.Lock()
		lastPing, pinged = time.Now(), true
		pingMu.Unlock()
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"Version": appVersion}, 200)
	})
	mux.HandleFunc("/api/focus", func(w http.ResponseWriter, r *http.Request) {
		if !nativeMode {
			http.NotFound(w, r)
			return
		}
		focusNative()
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("bye"))
		log.Printf("Ende: /api/quit (neuere Version übernimmt)")
		go func() { time.Sleep(200 * time.Millisecond); os.Exit(0) }()
	})
	registerAPI(mux)
	registerPanorama(mux)
	registerHome(mux)
	registerServers(mux)
	registerPacks(mux)
	registerTestHook(mux)
	prepareStartPanoramas()
	go func() {
		start := time.Now()
		for range time.Tick(2 * time.Second) {
			if os.Getenv("HCC_NOEXIT") != "" || nativeMode {
				continue
			}
			pingMu.Lock()
			p, lp := pinged, lastPing
			pingMu.Unlock()
			if (!p && time.Since(start) > 60*time.Second) || (p && time.Since(lp) > 5*time.Minute) {
				log.Printf("Ende: kein Lebenszeichen vom Fenster mehr (Edge-Fallback)")
				os.Exit(0)
			}
		}
	}()
	if os.Getenv("HCC_NOEXIT") != "" {
		fmt.Println("UI:", url)
		http.Serve(ln, mux)
		return
	}
	go http.Serve(ln, mux)
	if runtime.GOOS == "windows" && os.Getenv("HCC_FORCE_EDGE") == "" {
		nativeMode = true
		if runNativeWindow(url) { // eigenes Fenster; Ende = App beenden
			log.Printf("Ende: Fenster geschlossen")
			return
		}
		log.Printf("WebView2 nicht verfügbar, nutze Edge-/Chrome-Fenster")
		nativeMode = false // WebView2 fehlt: Fallback auf Edge-/Chrome-App-Fenster
	}
	openWindow(url)
	select {}
}
