// Package store reads and writes the plugin's JSON files in ALM_PLUGIN_HOME,
// with a lock so two commands never lose each other's changes.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Read decodes path into v. A missing file leaves v as it is.
func Read(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, v)
}

// Update locks path, reads it into v, calls fn, and writes v back if fn
// returns nil. Writes go to a temporary file renamed over the old one.
func Update(path string, v any, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	unlock, err := lock(path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	if err := Read(path, v); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	return Write(path, v)
}

// Write replaces path with v as indented JSON.
func Write(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
