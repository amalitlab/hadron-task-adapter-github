package adapter

import (
	"net/http"
	"testing"
)

// #12 item 5: the Link header reader.
func TestHasNextPageReadsTheLinkHeader(t *testing.T) {
	for name, tc := range map[string]struct {
		links []string
		want  bool
	}{
		"none":                {nil, false},
		"next and last":       {[]string{`<https://x/c?page=2>; rel="next", <https://x/c?page=11>; rel="last"`}, true},
		"only prev and first": {[]string{`<https://x/c?page=1>; rel="first", <https://x/c?page=9>; rel="prev"`}, false},
		"two header lines":    {[]string{`<https://x/c?page=9>; rel="prev"`, `<https://x/c?page=11>; rel="next"`}, true},
		"unquoted":            {[]string{`<https://x/c?page=2>; rel=next`}, true},
		"a url holding next":  {[]string{`<https://x/rel="next"?page=1>; rel="first"`}, false},
	} {
		h := http.Header{}
		for _, l := range tc.links {
			h.Add("Link", l)
		}
		if got := hasNextPage(h); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
