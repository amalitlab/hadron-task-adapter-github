package conformance

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// #15: the conformance harness reaches its fake over plain HTTP on the loopback, through a build tag that exists only in
// the test binary. The shipped build keeps its rule that the credential is never sent in plain text. These tests build
// the adapter both ways and pin both sides of that.

const plainHTTPTag = "conformance_plainhttp"

// buildWithTags builds the adapter from the module root, with the given build tags ("" for none: the shipped build).
func buildWithTags(t *testing.T, tags string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "hadron-task-adapter-github")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	args := []string{"build"}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	cmd := exec.Command("go", append(args, "-o", bin, ".")...)
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// plainFake is a plain-HTTP tracker with no issues; hits counts the requests it receives.
func plainFake(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"data":{"repository":{"issues":{"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[]}}}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// listWith runs list-untracked on a binary with the given API endpoint, and returns its exit code and stderr.
func listWith(t *testing.T, bin, apiURL string) (int, string) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfg, []byte(`{"repositories":["acme/app"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "list-untracked")
	cmd.Env = append([]string{
		"GITHUB_ADAPTER_CONFIG=" + cfg, "GITHUB_TOKEN=ghp_conformance", "GITHUB_API_URL=" + apiURL,
		"GITHUB_GRAPHQL_URL=" + strings.TrimRight(apiURL, "/") + "/graphql", "PATH=" + os.Getenv("PATH"),
	}, windowsEnv()...)
	cmd.Stdin = bytes.NewReader([]byte(`{"contractVersion":1,"limit":100}`))
	var errb bytes.Buffer
	cmd.Stderr = &errb
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), errb.String()
	} else if err != nil {
		t.Fatal(err)
	}
	return 0, errb.String()
}

func TestTheShippedBuildRefusesAPlainHTTPEndpointAndNeverContactsIt(t *testing.T) {
	srv, hits := plainFake(t)
	code, stderr := listWith(t, buildWithTags(t, ""), srv.URL)
	if code == 0 || !strings.Contains(stderr, "https") {
		t.Fatalf("the shipped build accepted a plain-http endpoint: exit %d, %q", code, stderr)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the shipped build sent %d request(s) to a plain-http endpoint", n)
	}
}

func TestTheTaggedBuildSpeaksPlainHTTPToTheLoopbackFake(t *testing.T) {
	srv, hits := plainFake(t) // 127.0.0.1:port
	code, stderr := listWith(t, buildWithTags(t, plainHTTPTag), srv.URL)
	if code != 0 {
		t.Fatalf("the tagged build refused a loopback plain-http endpoint: exit %d, %q", code, stderr)
	}
	if hits.Load() == 0 {
		t.Fatal("the tagged build never reached the fake")
	}
}

func TestTheTaggedBuildStillRefusesEveryPlainHTTPEndpointThatIsNotTheLoopback(t *testing.T) {
	bin := buildWithTags(t, plainHTTPTag)
	for _, u := range []string{
		"http://example.com", "http://example.com:8080", "http://127.0.0.1.example.com", "http://localhost.example.com",
		"http://notlocalhost", "http://0.0.0.0:1", "http://10.0.0.1:1", "http://192.168.1.1", "http://[::2]:1", "http://[::1.example]:1",
		"http://127.0.0.2:1", "http://user@127.0.0.1:1", "http://user:pw@localhost:1", "http://127.0.0.1:1/?x=1", "http://127.0.0.1:1/#f",
		"ftp://127.0.0.1:1", "http://", "http:///x",
	} {
		// The refusal itself, not a failure to connect: an accepted host would fail to connect and still exit non-zero.
		if code, stderr := listWith(t, bin, u); code == 0 || !strings.Contains(stderr, "is not usable") {
			t.Errorf("%s: the tagged build did not refuse it as an endpoint (exit %d, %q)", u, code, stderr)
		}
	}
}
