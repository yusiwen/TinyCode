package serve

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// The scopes a client can hold. A client without scopes gets none of them,
// which is the safe default: a token that was provisioned for a listing must not
// start a run.
const (
	ScopeRunStart    = "run:start"
	ScopeRunRead     = "run:read"
	ScopeRunCancel   = "run:cancel"
	ScopeSessionRead = "session:read"
	// ScopeAll is every scope, spelled the way a provisioner expects.
	ScopeAll = "*"
)

// Client is one provisioned caller: a name that goes into the audit log, its
// bearer token, and the scopes it may use.
type Client struct {
	Name   string   `json:"name"`
	Token  string   `json:"token"`
	Scopes []string `json:"scopes"`
}

// Caller is who a request authenticated as, carried on its context.
type Caller struct {
	Name   string
	Scopes []string
}

// Allows reports whether the caller holds a scope. An empty scope means "any
// authenticated caller".
func (c Caller) Allows(scope string) bool {
	if scope == "" {
		return true
	}
	for _, held := range c.Scopes {
		if held == ScopeAll || held == scope {
			return true
		}
	}
	return false
}

// clientsFile is the on-disk shape a provisioner writes:
//
//	{"clients":[{"name":"ide","token":"…","scopes":["run:start","run:read"]}]}
type clientsFile struct {
	Clients []Client `json:"clients"`
}

// clientSet answers "who is this token" and re-reads its file when the file
// changes, so a token can be revoked without a restart (issue #418).
type clientSet struct {
	mu      sync.Mutex
	clients []Client
	path    string
	modTime time.Time
	size    int64
}

var errNoClients = errors.New("serve: no client tokens")

func newClientSet(clients []Client, path string) (*clientSet, error) {
	set := &clientSet{clients: clients, path: path}
	if path != "" {
		if err := set.reload(); err != nil {
			return nil, err
		}
	}
	if len(set.clients) == 0 {
		return nil, errNoClients
	}
	return set, nil
}

// reload reads the clients file and swaps the set in. A file that does not parse
// keeps the previous set: a half-written file must not turn into an empty
// allow-list, and a broken one must not stop the service.
func (s *clientSet) reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(s.path)
	if err != nil {
		return fmt.Errorf("serve: clients file: %w", err)
	}
	if s.modTime.Equal(info.ModTime()) && s.size == info.Size() {
		return nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("serve: clients file: %w", err)
	}
	var file clientsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("serve: clients file %s: %w", s.path, err)
	}
	seen := map[string]bool{}
	for i := range file.Clients {
		client := file.Clients[i]
		if strings.TrimSpace(client.Name) == "" {
			return fmt.Errorf("serve: clients file %s: client %d has no name", s.path, i)
		}
		if client.Token == "" {
			return fmt.Errorf("serve: clients file %s: client %q has no token", s.path, client.Name)
		}
		if seen[client.Token] {
			return fmt.Errorf("serve: clients file %s: client %q repeats a token", s.path, client.Name)
		}
		seen[client.Token] = true
	}
	s.clients = file.Clients
	s.modTime = info.ModTime()
	s.size = info.Size()
	return nil
}

// authenticate returns the caller a token belongs to. Every configured client is
// compared in constant time; the set is re-read first so a revocation takes
// effect on the next request.
func (s *clientSet) authenticate(token string) (Caller, bool) {
	s.mu.Lock()
	path := s.path
	s.mu.Unlock()
	if path != "" {
		// A failed reload keeps the previous set; see reload.
		_ = s.reload()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, client := range s.clients {
		if subtle.ConstantTimeCompare([]byte(token), []byte(client.Token)) == 1 {
			return Caller{Name: client.Name, Scopes: client.Scopes}, true
		}
	}
	return Caller{}, false
}

// bearerToken extracts the token from an Authorization header, or "" when the
// header is missing or not a bearer credential.
func bearerToken(header string) string {
	const prefix = "bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return header[len(prefix):]
}

// LoadClientsFile reads a clients file once, for the command's startup check.
func LoadClientsFile(path string) ([]Client, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("serve: clients file: %w", err)
	}
	var file clientsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("serve: clients file %s: %w", path, err)
	}
	return file.Clients, nil
}
