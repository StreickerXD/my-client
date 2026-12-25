//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

// Eigenes App-Fenster (WebView2) statt Edge --app. Gibt false zurück, wenn WebView2 fehlt.

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	pGetPlacement  = user32.NewProc("GetWindowPlacement")
	pSetPlacement  = user32.NewProc("SetWindowPlacement")
	pShowWindow    = user32.NewProc("ShowWindow")
	pSetForeground = user32.NewProc("SetForegroundWindow")
	pIsIconic      = user32.NewProc("IsIconic")
	pSysMetrics    = user32.NewProc("GetSystemMetrics")
	pAllowSetFg    = user32.NewProc("AllowSetForegroundWindow")
	nativeHWND     uintptr
)

type winPlacement struct {
	Length, Flags, ShowCmd uint32
	MinX, MinY, MaxX, MaxY int32
	L, T, R, B             int32
}

type winState struct {
	X, Y, W, H int32
	Max        bool
	Has        bool
}

func statePath() string { return filepath.Join(dataDir, "window.json") }

func loadWinState() winState {
	s := winState{W: 1200, H: 760}
	if b, err := os.ReadFile(statePath()); err == nil {
		var t winState
		if json.Unmarshal(b, &t) == nil && t.W >= 800 && t.H >= 560 {
			s = t
		}
	}
	return s
}

func onScreen(x, y, w, h int32) bool {
	m := func(i uintptr) int32 { v, _, _ := pSysMetrics.Call(i); return int32(v) }
	vx, vy, vw, vh := m(76), m(77), m(78), m(79)
	// mindestens 100x60 px des Fensters müssen auf einem Bildschirm liegen
	return x+w > vx+100 && x < vx+vw-100 && y+h > vy+60 && y < vy+vh-60
}

func saveWinState() {
	if nativeHWND == 0 {
		return
	}
	var p winPlacement
	p.Length = uint32(unsafe.Sizeof(p))
	if r, _, _ := pGetPlacement.Call(nativeHWND, uintptr(unsafe.Pointer(&p))); r == 0 {
		return
	}
	s := winState{X: p.L, Y: p.T, W: p.R - p.L, H: p.B - p.T, Max: p.ShowCmd == 3, Has: true}
	if s.W < 800 || s.H < 560 {
		return
	}
	b, _ := json.Marshal(s)
	os.WriteFile(statePath(), b, 0o644)
}

func runNativeWindow(url string) bool {
	runtime.LockOSThread()
	st := loadWinState()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: os.Getenv("HCC_NOAUTOFOCUS") == "",
		DataPath:  filepath.Join(dataDir, "webview2"),
		WindowOptions: webview2.WindowOptions{
			Title: appName, Width: uint(st.W), Height: uint(st.H), IconId: 1, Center: !st.Has,
		},
	})
	if w == nil {
		return false
	}
	defer w.Destroy()
	nativeHWND = uintptr(w.Window())
	if st.Has && onScreen(st.X, st.Y, st.W, st.H) {
		p := winPlacement{Length: uint32(unsafe.Sizeof(winPlacement{})), ShowCmd: 1, L: st.X, T: st.Y, R: st.X + st.W, B: st.Y + st.H}
		if st.Max {
			p.ShowCmd = 3
		}
		pSetPlacement.Call(nativeHWND, uintptr(unsafe.Pointer(&p)))
	}
	w.Navigate(url)
	go func() {
		for range time.Tick(3 * time.Second) {
			saveWinState()
		}
	}()
	w.Run()
	saveWinState()
	return true
}

func focusNative() {
	if nativeHWND == 0 {
		return
	}
	if r, _, _ := pIsIconic.Call(nativeHWND); r != 0 {
		pShowWindow.Call(nativeHWND, 9) // SW_RESTORE
	}
	pSetForeground.Call(nativeHWND)
}

// Die zweite Instanz erlaubt der ersten, ins Vordergrund zu kommen.
func allowForeground() { pAllowSetFg.Call(^uintptr(0)) }
