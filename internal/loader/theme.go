package loader

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Store only the preset name. Changing a color preference must never rewrite
// the tracker, even when two KeepKit sessions are open.
func themePath() (string, error) {
	meta := MetaPath()
	if meta == "" {
		return "", errors.New("config directory unavailable")
	}
	return filepath.Join(filepath.Dir(meta), "theme"), nil
}

func LoadTheme() string {
	path, err := themePath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func SaveTheme(name string) error {
	path, err := themePath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".theme-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) //nolint:errcheck
	_, err = f.WriteString(name + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
