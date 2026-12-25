//go:build !conformance_plainhttp

package adapter

import "testing"

// #15: in the shipped build (no tag) nothing relaxes the https rule, for any host, the loopback included.
func TestTheShippedBuildHasNoPlainHTTPSeam(t *testing.T) {
	if plainHTTPLoopback != nil {
		t.Fatal("plainHTTPLoopback is set in a build without the conformance_plainhttp tag")
	}
	for _, u := range []string{"http://127.0.0.1:1", "http://localhost", "http://[::1]:8080", "http://example.com", "ftp://127.0.0.1"} {
		if err := checkEndpoint(u); err == nil {
			t.Errorf("%s: accepted by the shipped build", u)
		}
	}
	if err := checkEndpoint("https://api.github.com"); err != nil {
		t.Errorf("https is refused: %v", err)
	}
}
