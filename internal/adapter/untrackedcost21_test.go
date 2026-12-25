package adapter

import (
	"fmt"
	"strings"
	"testing"
)

// graphqlReads counts the issue reads the fake served (every one is a POST to /graphql).
func graphqlReads(f *fakeGitHub) int {
	n := 0
	for _, r := range f.Requests {
		if r == "POST /graphql" {
			n++
		}
	}
	return n
}

// manyRepos is a config of n repositories (r01..) with per issues each, created in an interleaved order so that a global
// oldest-first order and a repository-by-repository order differ.
func manyRepos(t *testing.T, n, per int) (*fakeGitHub, *Config) {
	t.Helper()
	f := newFake(t)
	cfg := &Config{}
	for r := 1; r <= n; r++ {
		repo := fmt.Sprintf("acme/r%02d", r)
		cfg.Repositories = append(cfg.Repositories, repo)
		f.repos[repo] = nil
		for i := 1; i <= per; i++ {
			f.add(repo, &fakeIssue{Number: i, Title: fmt.Sprintf("%s-%d", repo, i), CreatedAt: fmt.Sprintf("2026-01-%02dT%02d:00:00Z", i, r%24)})
		}
	}
	if err := cfg.normalize(); err != nil {
		t.Fatal(err)
	}
	return f, cfg
}

func TestListUntrackedPageCostIsTheRepositoriesItDrawsFrom(t *testing.T) {
	f, cfg := manyRepos(t, 51, 30)
	a := newAdapter(t, f, cfg)
	// The first page draws from one repository: it must cost no more than today's 51 reads, and here one read is enough.
	p := mustCall(t, a, "list-untracked", `{"limit":20}`)
	if got := graphqlReads(f); got > 1 {
		t.Fatalf("the first page of 20 read %d times, want 1 (the first repository holds 30 issues)", got)
	}
	pages, items := 1, len(ids(p))
	for {
		cur, _ := p["nextCursor"].(string)
		if cur == "" {
			break
		}
		if pages > 200 { // a cursor that does not advance would loop for ever
			t.Fatalf("still paging after %d pages: the cursor does not advance", pages)
		}
		before := graphqlReads(f)
		p = mustCall(t, a, "list-untracked", fmt.Sprintf(`{"limit":20,"cursor":%q}`, cur))
		if cost := graphqlReads(f) - before; cost > 2 {
			t.Fatalf("page %d read %d times; a page of 20 spans at most two repositories of 30", pages+1, cost)
		}
		pages++
		items += len(ids(p))
	}
	if items != 51*30 {
		t.Fatalf("paged %d items, want %d", items, 51*30)
	}
	// 1530 items in 77 pages: today 51 reads a page (3927 in all). Now a page reads the cursor's repository and, at most, the
	// next one (to tell whether anything follows), so the traversal costs at most two reads a page.
	if got := graphqlReads(f); got > 2*pages {
		t.Fatalf("the whole traversal read %d times in %d pages, want at most %d", got, pages, 2*pages)
	}
}

func TestListUntrackedPagesRepositoryByRepositoryInConfigOrder(t *testing.T) {
	f := newFake(t)
	f.add("acme/app", &fakeIssue{Number: 5, Title: "five", CreatedAt: "2026-01-03T00:00:00Z"})
	f.add("acme/lib", &fakeIssue{Number: 1, Title: "lib one", CreatedAt: "2026-01-01T00:00:00Z"})
	f.add("acme/app", &fakeIssue{Number: 2, Title: "two", CreatedAt: "2026-01-02T00:00:00Z"})
	got := ids(mustCall(t, newAdapter(t, f, baseConfig()), "list-untracked", `{"limit":100}`))
	want := []string{issueURL("acme/app", 2), issueURL("acme/app", 5), issueURL("acme/lib", 1)}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestDescribeDeclaresTheRepositoryOrder(t *testing.T) {
	m := mustCall(t, &Adapter{}, "describe", `{"contractVersion":1}`)
	o, _ := m["order"].(string)
	if !strings.Contains(o, "repository") || !strings.Contains(o, "oldest-first") {
		t.Fatalf("describe order %q does not declare the repository-by-repository order", o)
	}
}

func TestListUntrackedCursorSurvivesClaimsAndClosesAcrossARepositoryBoundary(t *testing.T) {
	f := newFake(t)
	for i := 1; i <= 3; i++ {
		f.add("acme/app", &fakeIssue{Number: i, Title: "a", CreatedAt: fmt.Sprintf("2026-01-%02dT00:00:00Z", i)})
		f.add("acme/lib", &fakeIssue{Number: i, Title: "l", CreatedAt: fmt.Sprintf("2026-01-%02dT00:00:00Z", i)})
	}
	a := newAdapter(t, f, baseConfig())
	p1 := mustCall(t, a, "list-untracked", `{"limit":3}`) // exactly acme/app's three: the page ends on the repository boundary
	if got := ids(p1); len(got) != 3 || got[2] != issueURL("acme/app", 3) {
		t.Fatalf("page 1: %v", got)
	}
	cur, _ := p1["nextCursor"].(string)
	if cur == "" {
		t.Fatal("acme/lib still holds items: page 1 must carry a cursor")
	}
	f.find("acme/app", 3).State = "CLOSED" // the cursor's own item leaves
	f.find("acme/lib", 1).State = "CLOSED"
	p2 := mustCall(t, a, "list-untracked", fmt.Sprintf(`{"limit":3,"cursor":%q}`, cur))
	if got := ids(p2); fmt.Sprint(got) != fmt.Sprint([]string{issueURL("acme/lib", 2), issueURL("acme/lib", 3)}) {
		t.Fatalf("page 2: %v", got)
	}
	if p2["nextCursor"] != nil {
		t.Fatalf("the last page has no cursor: %v", p2["nextCursor"])
	}
}

func TestListUntrackedFullPageEndingTheLastRepositoryHasNoCursor(t *testing.T) {
	f := newFake(t)
	f.add("acme/app", &fakeIssue{Number: 1, Title: "a", CreatedAt: "2026-01-01T00:00:00Z"})
	f.add("acme/lib", &fakeIssue{Number: 1, Title: "l", CreatedAt: "2026-01-01T00:00:00Z"})
	m := mustCall(t, newAdapter(t, f, baseConfig()), "list-untracked", `{"limit":2}`)
	if m["nextCursor"] != nil {
		t.Fatalf("nothing follows the second item: %v", m["nextCursor"])
	}
	// An empty repository after a full page must not leave a cursor that leads to an empty page.
	f2 := newFake(t)
	f2.add("acme/app", &fakeIssue{Number: 1, Title: "a", CreatedAt: "2026-01-01T00:00:00Z"})
	if m := mustCall(t, newAdapter(t, f2, baseConfig()), "list-untracked", `{"limit":1}`); m["nextCursor"] != nil {
		t.Fatalf("acme/lib is empty: %v", m["nextCursor"])
	}
}

func TestListUntrackedRefusesACursorNamingARepositoryOutsideTheConfig(t *testing.T) {
	f := newFake(t)
	f.add("acme/app", &fakeIssue{Number: 1, Title: "a", CreatedAt: "2026-01-01T00:00:00Z"})
	f.add("acme/app", &fakeIssue{Number: 2, Title: "a", CreatedAt: "2026-01-02T00:00:00Z"})
	cur := encodeCursor("list-untracked", cursorKey{Time: "2026-01-01T00:00:00Z", Repo: "acme/gone", Number: 1})
	if _, r := call(t, newAdapter(t, f, baseConfig()), "list-untracked", fmt.Sprintf(`{"cursor":%q}`, cur)); r == nil || r.Code != ExitUsage {
		t.Fatalf("a cursor naming a repository outside the config must be refused as not issued: %v", r)
	}
	if n := graphqlReads(f); n != 0 {
		t.Fatalf("a refused cursor must cost no read, got %d", n)
	}
}
