package serve

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Token generates the bearer token a service accepts: 32 random bytes,
// hex-encoded. It is generated per process, and the path is printed instead of
// the token so a terminal history or a log never carries it.
func Token() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("serve: random token: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// DefaultTokenPath is the token's home when --token-file is not given:
// <session-dir>/../serve.token, beside the configuration rather than inside the
// directory a session listing walks.
func DefaultTokenPath(sessionDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(sessionDir)), "serve.token")
}

// WriteToken writes token through a temporary file and a rename, with mode 0600,
// so a reader never sees a half-written token. A token that cannot be written is
// a refused start, never a service that runs without one (docs/service-mode.md
// §2).
func WriteToken(path, token string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("serve: token directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("serve: create token file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("serve: token file mode: %w", err)
	}
	if _, err := tmp.WriteString(token + "\n"); err != nil {
		tmp.Close()
		return fmt.Errorf("serve: write token file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("serve: sync token file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("serve: close token file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("serve: replace token file: %w", err)
	}
	return nil
}

// ReadToken reads a token supplied with --token-file.
func ReadToken(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("serve: read token file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", fmt.Errorf("serve: token file %s is empty", path)
	}
	return token, nil
}
