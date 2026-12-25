package agent

import "net/http"

// providerTransportWrap, when set, wraps the HTTP transport of the
// OpenAI-compatible provider. It exists for the evaluation's fault injection
// (roadmap F7): the injected rate limit has to sit inside the provider's retry
// loop to measure A1's retry rather than a retry written by the harness, and the
// transport is the one point every attempt passes through.
//
// Nil is the normal case and changes nothing.
var providerTransportWrap func(http.RoundTripper) http.RoundTripper

// SetProviderTransport installs a wrapper around the OpenAI-compatible
// provider's HTTP transport for this process. It is a test seam, not a product
// feature: nothing in the CLI sets it.
func SetProviderTransport(wrap func(http.RoundTripper) http.RoundTripper) {
	providerTransportWrap = wrap
}

// providerTransport returns the transport one attempt should use: nil when no
// wrapper is installed (the client's default).
func providerTransport() http.RoundTripper {
	if providerTransportWrap == nil {
		return nil
	}
	return providerTransportWrap(http.DefaultTransport)
}
