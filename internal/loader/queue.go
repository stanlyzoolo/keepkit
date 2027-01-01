package loader

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func queuePath() (string, error) {
	meta := MetaPath()
	if meta == "" {
		return "", errors.New("config directory unavailable")
	}
	return filepath.Join(filepath.Dir(meta), "queue.json"), nil
}

// PendingUpdates is a selection hint only. Never persist or replay commands.
func PendingUpdates() (map[string]bool, error) {
	path, err := queuePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	if err = json.Unmarshal(data, &names); err != nil {
		return nil, err
	}
	pending := make(map[string]bool, len(names))
	for _, name := range names {
		pending[name] = true
	}
	return pending, nil
}

func SavePendingUpdates(names []string) error {
	path, err := queuePath()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		err = os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".queue-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) //nolint:errcheck
	err = json.NewEncoder(f).Encode(names)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
