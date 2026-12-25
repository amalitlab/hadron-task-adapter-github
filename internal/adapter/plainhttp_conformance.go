//go:build conformance_plainhttp

package adapter

import (
	"net/url"
	"strings"
)

// This file exists only in the conformance test binary (go build -tags conformance_plainhttp), which the harness builds
// so that its fake tracker can be plain HTTP on every host: Go trusts a test certificate through SSL_CERT_FILE on Linux
// only (#15). The shipped build is built without the tag, has no such file, and keeps refusing every plain-http endpoint;
// CI fails if the tag name reaches the release build or the release workflow.
func init() { plainHTTPLoopback = loopbackPlainHTTP }

// loopbackPlainHTTP allows the http scheme for 127.0.0.1, ::1 and localhost, and for no other host: not another address
// of the loopback range, not a name that merely contains or starts with one, not a URL with userinfo. checkEndpoint still
// applies its host, query and fragment rules to the URL after this.
func loopbackPlainHTTP(u *url.URL) bool {
	if u.Scheme != "http" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}
