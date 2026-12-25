package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sync"
)

// Nur mit HCC_TEST=1: die Oberfläche meldet Feldwerte, Positionen und Fokus, damit der Workflow echte Tastatureingaben prüfen kann.
var (
	testMu    sync.Mutex
	testState = map[string]any{}
)

func registerTestHook(mux *http.ServeMux) {
	if os.Getenv("HCC_TEST") == "" {
		return
	}
	mux.HandleFunc("/api/_t/report", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			return
		}
		testMu.Lock()
		for k, v := range m {
			testState[k] = v
		}
		testMu.Unlock()
	})
	mux.HandleFunc("/api/_t/get", func(w http.ResponseWriter, r *http.Request) {
		testMu.Lock()
		defer testMu.Unlock()
		writeJSON(w, testState, 200)
	})
}
