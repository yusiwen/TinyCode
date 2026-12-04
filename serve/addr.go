package serve

import (
	"fmt"
	"net"
	"strconv"
)

// ListenAddress resolves --listen and --port into an address, and refuses
// anything that is not loopback: until S4 (TLS, per-client tokens, an audit log)
// the boundary is the interface, and a refusal here is a decision, not a config
// flag (docs/service-mode.md §1).
func ListenAddress(host string, port int) (string, error) {
	if host == "" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", fmt.Errorf("serve: --listen %q is not an IP address; only 127.0.0.1 or ::1 until the deferred remote slice (S4)", host)
	}
	if !ip.IsLoopback() {
		return "", fmt.Errorf("serve: refusing to listen on %q: anything but loopback is deferred to S4 (TLS, per-client tokens, an audit log)", host)
	}
	if port < 0 || port > 65535 {
		return "", fmt.Errorf("serve: port %d is outside 0-65535", port)
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}
