package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pricedRoute is the route the shipped example prices.
const pricedRoute = "deepseek/deepseek-flash"

// TestStartupRefusesAMalformedPriceWindow is the wiring half of the refusal: the
// error priceTable returns has to stop the process rather than be printed and
// ignored. `--list-sessions` is the cheapest startup path that reaches the pricing
// step, so this proves the call site without starting a UI.
func TestStartupRefusesAMalformedPriceWindow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir()) // no project-local config in the way

	dir := filepath.Join(home, ".tinycode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"pricing":{"currency":"USD","prices":{"deepseek/deepseek-flash":{"input_per_million":0.15,` +
		`"windows":[{"weekdays":["mon"],"from":"01:00","to":"04:00","input_per_million":0.3},` +
		`{"weekdays":["mon"],"from":"03:00","to":"06:00","input_per_million":0.3}]}}}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCmd()
	cmd.SetArgs([]string{"--list-sessions"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.Execute()
	if err == nil {
		t.Fatal("a malformed price schedule started the program")
	}
	for _, want := range []string{pricedRoute, "overlap on mon"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("startup refused with %q, which does not name %q", err, want)
		}
	}
}
