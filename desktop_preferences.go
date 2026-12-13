package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	"github.com/tsingchan/skilldock/internal/watch"
)

type desktopPreferences struct {
	AgentIDs         []string `json:"agentIds"`
	Roots            []string `json:"projectRoots,omitempty"`
	ExcludedProjects []string `json:"excludedProjects,omitempty"`
	Notify           bool     `json:"notify"`
	KeepInTray       bool     `json:"keepInTray"`
	IntervalMinutes  *int     `json:"intervalMinutes,omitempty"`
}

type AppInfo struct {
	Platform        string `json:"platform"`
	Version         string `json:"version"`
	KeepInTray      bool   `json:"keepInTray"`
	IntervalSeconds int64  `json:"intervalSeconds"`
}

func desktopPreferencesPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(watch.AppDataDir(dir), "settings.json"), nil
}

func loadDesktopPreferences() desktopPreferences {
	defaults := desktopPreferences{Notify: runtime.GOOS != "darwin"}
	file, err := desktopPreferencesPath()
	if err != nil {
		return defaults
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return defaults
	}
	prefs := defaults
	if json.Unmarshal(data, &prefs) != nil {
		return defaults
	}
	return prefs
}

func saveDesktopPreferences(prefs desktopPreferences) error {
	file, err := desktopPreferencesPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(prefs)
	closeErr := temp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), file)
}
