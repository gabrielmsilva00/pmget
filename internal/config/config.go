package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Prefs are the user preferences persisted between pmget sessions.
// Command-line flags and PMGET_PM always override them for the current run.
type Prefs struct {
	PM          string `json:"pm"`           // last selected package manager ("" = auto-detect)
	Sudo        bool   `json:"sudo"`         // privilege elevation toggle
	Info        bool   `json:"info"`         // info preview pane open
	Filter      string `json:"filter"`       // all | installed | upgradeable
	Auth        string `json:"auth"`         // auto | pkexec | sudo
	SearchFirst bool   `json:"search_first"` // default true: type anywhere to filter live
}

// Default returns the preferences used when no config file exists yet.
func Default() Prefs {
	return Prefs{Info: true, Filter: "all", Auth: "auto", SearchFirst: true}
}

// Path returns the config file location: $PMGET_CONFIG_DIR, else the OS user config dir.
func Path() (string, error) {
	dir := os.Getenv("PMGET_CONFIG_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "pmget")
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads preferences from path. A missing file yields defaults; a corrupt
// file is reported so the caller can fall back to defaults without hiding it.
func Load(path string) (Prefs, error) {
	p := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	// Unmarshal over defaults so fields absent from the file keep their defaults.
	if err := json.Unmarshal(data, &p); err != nil {
		return Default(), fmt.Errorf("invalid %s: %w", path, err)
	}
	return p, nil
}

// Save writes preferences atomically (temp file + rename).
func Save(path string, p Prefs) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "config.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
