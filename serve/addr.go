package serve

import (
	"errors"
	"fmt"
	"net"
	"strconv"
)

// Exposure is what --listen asks for.
type Exposure struct {
	Host        string
	Port        int
	TLSCert     string
	TLSKey      string
	ClientsFile string
}

// ResolveListen validates the exposure and returns the address to bind.
//
// Loopback is the default and needs nothing else. Leaving it is the deferred S4
// decision coming due (issue #418): a non-loopback bind requires TLS and named
// per-client tokens, so the two facts the audit log needs — an encrypted
// transport and a client identity — are present before the service is useful.
// The refusal names what is missing.
func ResolveListen(e Exposure) (string, error) {
	host := e.Host
	if host == "" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", fmt.Errorf("serve: --listen %q is not an IP address", host)
	}
	if e.Port < 0 || e.Port > 65535 {
		return "", fmt.Errorf("serve: port %d is outside 0-65535", e.Port)
	}
	if (e.TLSCert == "") != (e.TLSKey == "") {
		return "", errors.New("serve: --tls-cert and --tls-key go together")
	}
	if !ip.IsLoopback() {
		if e.TLSCert == "" || e.TLSKey == "" {
			return "", fmt.Errorf("serve: refusing to listen on %q: TLS is required off loopback (--tls-cert and --tls-key)", host)
		}
		if e.ClientsFile == "" {
			return "", fmt.Errorf("serve: refusing to listen on %q: per-client tokens are required off loopback (--clients-file)", host)
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(e.Port)), nil
}
