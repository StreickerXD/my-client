package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Settings struct {
	Theme       string `json:"theme"` // wine | green
	RamMB       int    `json:"ramMB"`
	LowEnd      bool   `json:"lowEnd"`
	CloseOnPlay bool   `json:"closeOnPlay"`
	UpdateRepo  string `json:"updateRepo"` // "owner/repo" auf GitHub
}

func loadSettings() Settings {
	s := Settings{Theme: "wine", RamMB: 3072, LowEnd: true, CloseOnPlay: true}
	b, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
	if err == nil {
		json.Unmarshal(b, &s)
	}
	if s.RamMB < 1024 {
		s.RamMB = 1024
	}
	return s
}

func saveSettings(s Settings) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(filepath.Join(dataDir, "settings.json"), b, 0o644)
}
