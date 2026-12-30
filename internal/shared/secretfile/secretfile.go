// Package secretfile keeps a random secret in a file of the data directory: made once, with
// permissions 0600, and read back on every start (Garceslab Anime, #397).
package secretfile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// minLen is the shortest secret read back (hex characters); a shorter or empty file is replaced.
const minLen = 32

// LoadOrCreate returns the secret kept in dir/name, creating it (32 random bytes, hex) when the
// file is missing, empty or too short. The file is written with permissions 0600 and replaced
// atomically. An empty dir returns a new secret that is kept nowhere (tests).
func LoadOrCreate(dir, name string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return newSecret()
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	switch {
	case err == nil:
		// Only a regular file: a symbolic link (or anything else) could point the secret anywhere.
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("secretfile: %s is not a regular file", name)
		}
		if info.Mode().Perm()&0o077 != 0 {
			// Readable by others: keep it to the owner.
			if err := os.Chmod(path, 0o600); err != nil {
				return "", fmt.Errorf("secretfile: restrict %s: %w", name, err)
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("secretfile: read %s: %w", name, err)
		}
		if s := strings.TrimSpace(string(data)); len(s) >= minLen {
			return s, nil
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("secretfile: stat %s: %w", name, err)
	}
	secret, err := newSecret()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("secretfile: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return "", fmt.Errorf("secretfile: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("secretfile: %w", err)
	}
	if _, err := tmp.WriteString(secret + "\n"); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("secretfile: write %s: %w", name, err)
	}
	// On disk before it replaces the file: a crash must not leave an empty secret behind.
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("secretfile: sync %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("secretfile: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", fmt.Errorf("secretfile: %w", err)
	}
	return secret, nil
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("secretfile: %w", err)
	}
	return hex.EncodeToString(b), nil
}
