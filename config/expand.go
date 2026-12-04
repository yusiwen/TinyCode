package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/yusiwen/tinycode/internal/home"
)

// ExpandPath expands $VARS and a leading "~" in a configured path, so values
// like "~/.tinycode/sessions" behave the way users expect.
//
// HOME wins over the platform's own answer when it is set: a test, a container, a
// service and Git Bash on Windows all say where home is that way, and Windows is
// the case where os.UserHomeDir ignores HOME and answers with USERPROFILE — a
// different directory than the one the person's shell and their `~` mean.
func ExpandPath(p string) string {
	p = os.ExpandEnv(p)
	if p == "~" {
		if dir, err := home.Dir(); err == nil {
			return dir
		}
		return p
	}
	if strings.HasPrefix(p, "~/") {
		if dir, err := home.Dir(); err == nil {
			return filepath.Join(dir, p[2:])
		}
	}
	return p
}
