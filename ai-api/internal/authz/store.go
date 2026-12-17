package authz

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed default-permissions.json
var defaults embed.FS

// FileStore keeps the mapping in a JSON file. When the file does not exist
// yet it is created from the built-in default roles (admin, operator,
// developer), so a fresh install starts with the three standard roles.
type FileStore struct {
	Path string
}

// Load implements Store.
func (f FileStore) Load() (map[string][]Permission, error) {
	raw, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		seed, err := defaults.ReadFile("default-permissions.json")
		if err != nil {
			return nil, fmt.Errorf("read built-in permissions: %w", err)
		}
		roles, err := decode(seed)
		if err != nil {
			return nil, err
		}
		if err := f.Save(roles); err != nil {
			return nil, fmt.Errorf("create %s: %w", f.Path, err)
		}
		return roles, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.Path, err)
	}
	return decode(raw)
}

func decode(raw []byte) (map[string][]Permission, error) {
	var roles map[string][]Permission
	if err := json.Unmarshal(raw, &roles); err != nil {
		return nil, fmt.Errorf("parse permissions: %w", err)
	}
	return roles, nil
}

// Save implements Store. It writes a temporary file and renames it, so a
// crash never leaves a half-written mapping.
func (f FileStore) Save(roles map[string][]Permission) error {
	raw, err := json.MarshalIndent(roles, "", "  ")
	if err != nil {
		return fmt.Errorf("encode permissions: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o750); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.Path), ".permissions-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after a successful rename
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	if err := os.Chmod(tmp.Name(), 0o640); err != nil {
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	if err := os.Rename(tmp.Name(), f.Path); err != nil {
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	return nil
}
