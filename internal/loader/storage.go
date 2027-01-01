package loader

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/stanlyzoolo/keepkit/internal/logx"
)

var (
	ErrTrackerChanged = errors.New("meta.yaml changed on disk")
	ErrTrackerBusy    = errors.New("another session is saving meta.yaml")
	ErrTrackerInvalid = errors.New("invalid meta.yaml")
)

// Tracker retains the last successfully read or written revision for one TUI.
type Tracker struct {
	path   string
	data   []byte
	exists bool
}

func readTracker(path string) (Tracker, error) {
	if path == "" {
		return Tracker{}, errors.New("config directory unavailable")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Tracker{path: path}, nil
	}
	if err != nil {
		return Tracker{}, err
	}
	return Tracker{path: path, data: data, exists: true}, nil
}

func decodeTracker(data []byte) ([]ToolMeta, error) {
	var meta []ToolMeta
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&meta); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: %w", ErrTrackerInvalid, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: expected a single YAML document", ErrTrackerInvalid)
	}
	for i, entry := range meta {
		if strings.TrimSpace(entry.Name) == "" {
			return nil, fmt.Errorf("%w: entry %d has no name", ErrTrackerInvalid, i+1)
		}
	}
	return meta, nil
}

// Use a separate persistent file because the tracker inode changes on each
// rename. Closing the handle releases the OS lock, even on process exit.
func lockTracker(path string) (*os.File, error) {
	if path == "" {
		return nil, errors.New("config directory unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := tryTrackerLock(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// SaveMeta replaces a snapshot without an earlier read. Interactive callers
// keep the Tracker returned by OpenTracker and call its Save method instead.
func SaveMeta(meta []ToolMeta) error {
	return new(Tracker).Save(meta)
}

func (t *Tracker) Save(meta []ToolMeta) (err error) {
	defer func() {
		if err != nil {
			logx.Errorf("loader.SaveMeta: %v", err)
		}
	}()
	path := MetaPath()
	lock, err := lockTracker(path)
	if err != nil {
		return err
	}
	defer lock.Close() //nolint:errcheck
	current, err := readTracker(path)
	if err != nil {
		return err
	}
	if t.path != "" && (t.path != path || t.exists != current.exists || !bytes.Equal(t.data, current.data)) {
		return ErrTrackerChanged
	}
	if current.exists {
		if _, err := decodeTracker(current.data); err != nil {
			return err
		}
	}
	data, err := yaml.Marshal(meta)
	if err != nil {
		return err
	}
	if _, err := decodeTracker(data); err != nil {
		return err
	}
	if !bytes.Equal(current.data, data) {
		if current.exists && len(bytes.TrimSpace(current.data)) != 0 {
			if err := replaceTrackerFile(path+".previous", current.data); err != nil {
				return fmt.Errorf("backup: %w", err)
			}
		}
		if err := replaceTrackerFile(path, data); err != nil {
			return err
		}
	}
	*t = Tracker{path: path, data: data, exists: true}
	return nil
}

// Write and sync the private file completely before publishing its name.
func trackerTemp(path string, data []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func replaceTrackerFile(path string, data []byte) error {
	tmp, err := trackerTemp(path, data)
	if err != nil {
		return err
	}
	defer os.Remove(tmp) //nolint:errcheck
	return os.Rename(tmp, path)
}

func saveMigrationCopy(path string, data []byte) error {
	tmp, err := trackerTemp(path, data)
	if err != nil {
		return err
	}
	defer os.Remove(tmp) //nolint:errcheck
	if err = os.Link(tmp, path); errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

// RestorePrevious is only for a malformed primary. Do not hold the lock
// during the prompt. After confirmation both files must still match.
func (t Tracker) RestorePrevious(confirm func(int) bool) (string, error) {
	if !t.exists || t.path != MetaPath() {
		return "", ErrTrackerChanged
	}
	if _, err := decodeTracker(t.data); err == nil {
		return "", errors.New("refusing to replace a valid tracker")
	}
	previous := t.path + ".previous"
	data, err := os.ReadFile(previous)
	if err != nil {
		return "", err
	}
	meta, err := decodeTracker(data)
	if err != nil || meta == nil {
		return "", errors.New("invalid meta.yaml.previous")
	}
	if !confirm(len(meta)) {
		return "", nil
	}

	lock, err := lockTracker(t.path)
	if err != nil {
		return "", err
	}
	defer lock.Close() //nolint:errcheck
	for path, want := range map[string][]byte{t.path: t.data, previous: data} {
		got, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if !bytes.Equal(got, want) {
			return "", ErrTrackerChanged
		}
	}
	damaged, err := trackerTemp(t.path+".damaged", t.data)
	if err != nil {
		return "", err
	}
	return damaged, replaceTrackerFile(t.path, data)
}
