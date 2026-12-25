//go:build conformance_plainhttp

package adapter

import "testing"

// #15: the tagged build allows plain http for 127.0.0.1, ::1 and localhost, and for nothing else.
func TestTheTaggedBuildAllowsPlainHTTPForTheLoopbackOnly(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1", "http://127.0.0.1:8080", "http://localhost", "http://LOCALHOST:1", "http://[::1]:1", "http://localhost:1/v3"} {
		if err := checkEndpoint(u); err != nil {
			t.Errorf("%s: refused: %v", u, err)
		}
	}
	for _, u := range []string{
		"http://example.com", "http://127.0.0.1.example.com", "http://localhost.example.com", "http://notlocalhost", "http://0.0.0.0",
		"http://127.0.0.2", "http://10.0.0.1", "http://[::2]", "http://localhost.", "http://user@127.0.0.1", "http://user:pw@localhost",
		"http://127.0.0.1/?x=1", "http://127.0.0.1/#f", "http://127.0.0.1/?", "ftp://127.0.0.1", "ws://localhost", "http://", "",
	} {
		if err := checkEndpoint(u); err == nil {
			t.Errorf("%s: accepted", u)
		}
	}
	if err := checkEndpoint("https://example.com"); err != nil {
		t.Errorf("https is refused: %v", err)
	}
}
