package adapter

import (
	"fmt"
	"strings"
	"testing"
)

// A repository was renamed as well as its organization (hadron-memory/hadron-cli is now
// amalitlab/amalit-cli). GitHub reports the current name; the stored task externalIds
// carry the former one. RepoAliases makes them one repository, and the ids the adapter
// issues for it keep the stored spelling, so a tracked issue is never listed again.

func repoRenameConfig(t *testing.T, extra string) *Config {
	t.Helper()
	c, err := LoadConfig(writeConfig(t, `{"repositories":["Old-Org/Old-Name","neworg/lib"],"ownerAliases":{"old-org":"neworg"},`+extra+`"repoAliases":{"Old-Org/Old-Name":"neworg/new-name"},"trackedLabel":"hadron-tracked"}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func repoRenameFake(t *testing.T) *fakeGitHub {
	f := newFake(t)
	f.repos = map[string][]*fakeIssue{"neworg/new-name": nil, "neworg/lib": nil}
	f.add("neworg/new-name", &fakeIssue{Number: 64, Title: "tracked already", CreatedAt: "2026-01-01T00:00:00Z"})
	f.add("neworg/new-name", &fakeIssue{Number: 70, Title: "not tracked yet", CreatedAt: "2026-01-02T00:00:00Z"})
	f.add("neworg/lib", &fakeIssue{Number: 5, Title: "a library issue", CreatedAt: "2026-01-03T00:00:00Z"})
	return f
}

func TestRepoRenameConfigReadsBothNamesAsTheCurrentRepository(t *testing.T) {
	c := repoRenameConfig(t, "")
	if c.Repositories[0] != "neworg/new-name" || c.Repositories[1] != "neworg/lib" {
		t.Fatalf("%v", c.Repositories)
	}
	for _, r := range []string{"old-org/old-name", "OLD-ORG/Old-Name", "neworg/old-name", "neworg/new-name", "NewOrg/New-Name"} {
		if !c.inRepositories(r) {
			t.Errorf("%s is the renamed repository", r)
		}
	}
	for _, r := range []string{"other/old-name", "neworg/other", "old-org/new-name2"} {
		if c.inRepositories(r) {
			t.Errorf("%s is not listed", r)
		}
	}
}

// The reported failure: GitHub reports the current name and the issue was refused as outside the configured repositories.
func TestRepoRenameListsTheRenamedRepositoryWithTheStoredIds(t *testing.T) {
	a := newAdapter(t, repoRenameFake(t), repoRenameConfig(t, ""))
	got := ids(mustCall(t, a, "list-untracked", `{"limit":100}`))
	want := []string{issueURL("Old-Org/Old-Name", 64), issueURL("Old-Org/Old-Name", 70), issueURL("neworg/lib", 5)}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Tracked stays tracked: Hadron compares the issued id with the held one exactly, so the issued id for an already-held issue is the held one.
// An issue not held yet is still listed, under the same spelling.
func TestRepoRenameATrackedIssueKeepsItsStoredIdAndAnUntrackedOneStillLists(t *testing.T) {
	a := newAdapter(t, repoRenameFake(t), repoRenameConfig(t, ""))
	held := map[string]bool{issueURL("Old-Org/Old-Name", 64): true}
	var untracked []string
	for _, id := range ids(mustCall(t, a, "list-untracked", `{"limit":100}`)) {
		if !held[id] {
			untracked = append(untracked, id)
		}
	}
	want := []string{issueURL("Old-Org/Old-Name", 70), issueURL("neworg/lib", 5)}
	if strings.Join(untracked, " ") != strings.Join(want, " ") {
		t.Fatalf("untracked %v, want %v", untracked, want)
	}
}

func TestRepoRenameEveryCallAnswersTheStoredIdAndAsksGitHubUnderTheCurrentName(t *testing.T) {
	f := repoRenameFake(t)
	a := newAdapter(t, f, repoRenameConfig(t, ""))
	stored := issueURL("Old-Org/Old-Name", 64)
	for _, id := range []string{stored, issueURL("neworg/new-name", 64), issueURL("neworg/old-name", 64)} {
		if m := mustCall(t, a, "get", `{"externalId":"`+id+`"}`); m["externalId"] != stored || m["title"] != "tracked already" {
			t.Fatalf("get %s: %v", id, m)
		}
	}
	for _, ref := range []string{"Old-Org/Old-Name#64", issueURL("neworg/new-name", 64)} {
		if m := mustCall(t, a, "normalize", `{"reference":"`+ref+`"}`); m["externalId"] != stored {
			t.Errorf("normalize %s: %v", ref, m)
		}
	}
	if m := mustCall(t, a, "changed-since", `{"since":"2025-01-01T00:00:00Z","limit":100}`); !strings.Contains(toJSON(m), stored) || strings.Contains(toJSON(m), "new-name") {
		t.Fatalf("changed-since: %v", m)
	}
	if _, r := call(t, a, "mark-tracked", markRequest(stored)); r != nil {
		t.Fatalf("a write under the former name: %v", r)
	}
	if w := f.writes(); len(w) == 0 || !strings.Contains(strings.Join(w, " "), "neworg/new-name") {
		t.Fatalf("the write must go to the current name: %v", w)
	}
	for _, r := range f.Requests {
		if strings.Contains(strings.ToLower(r), "old-name") || strings.Contains(strings.ToLower(r), "old-org") {
			t.Fatalf("GitHub was asked under the former name: %s", r)
		}
	}
}

func TestRepoRenameOnlyTheNamedRepositoryChangesItsId(t *testing.T) {
	c := repoRenameConfig(t, `"externalIdOwner":"Old-Org",`)
	if got := c.issuedURL(issueURL("neworg/lib", 5)); got != issueURL("Old-Org/lib", 5) {
		t.Fatalf("a sibling keeps the owner rule only: %s", got)
	}
	if got := c.issuedURL(issueURL("neworg/new-name", 9) + "#build"); got != issueURL("Old-Org/Old-Name", 9)+"#build" {
		t.Fatalf("the sub-claim keeps its tail: %s", got)
	}
	if got := c.issuedURL(issueURL("other/new-name", 9)); got != issueURL("other/new-name", 9) {
		t.Fatalf("a foreign owner's repository of that name is not the renamed one: %s", got)
	}
}

func TestRepoRenameForeignOwnerIsStillRefused(t *testing.T) {
	a := newAdapter(t, repoRenameFake(t), repoRenameConfig(t, ""))
	if _, r := call(t, a, "get", `{"externalId":"`+issueURL("other/old-name", 64)+`"}`); r == nil {
		t.Fatal("a foreign owner's repository of the former name was read")
	}
}

func TestRepoRenameConfigRefusalsNameTheirCause(t *testing.T) {
	for want, body := range map[string]string{
		"is not owner/name":      `{"repositories":["a/b"],"repoAliases":{"x":"a/b"}}`,
		"to itself":              `{"repositories":["a/b"],"repoAliases":{"a/b":"A/B"}}`,
		"itself an alias":        `{"repositories":["a/c"],"repoAliases":{"a/b":"a/c","a/c":"a/d"}}`,
		"to the same repository": `{"repositories":["a/c"],"repoAliases":{"a/b":"a/c","a/x":"a/c"}}`,
		"twice":                  `{"repositories":["a/c"],"repoAliases":{"a/b":"a/c","A/B":"a/d"}}`,
		"lists \"a/c\" twice":    `{"repositories":["a/b","a/c"],"repoAliases":{"a/b":"a/c"}}`,
		"the same repository under a renamed owner": `{"repositories":["n/b"],"ownerAliases":{"o":"n"},"repoAliases":{"o/b":"n/b"}}`,
	} {
		_, err := LoadConfig(writeConfig(t, body))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if _, err := LoadConfig(writeConfig(t, `{"repositories":["a/c"],"repoAliases":{"a/b":"a/c"}}`)); err != nil {
		t.Fatalf("a plain repository rename is fine: %v", err)
	}
}

// A repository literally named "x" in repoAliases must not skew the owner mapping: issuedURL maps an owner only,
// through canonOwner, never through the repository aliases. Here "other/x" is aliased to "neworg/x"; the old
// dummy-name lookup (owner + "/x") read every repository under "other" as the renamed owner's.
func TestRepoRenameARepositoryNamedXDoesNotSkewTheOwnerMapping(t *testing.T) {
	c, err := LoadConfig(writeConfig(t, `{"repositories":["neworg/lib","neworg/x"],"ownerAliases":{"old-org":"neworg"},"externalIdOwner":"Old-Org","repoAliases":{"other/x":"neworg/x"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.issuedURL(issueURL("other/zzz", 9)); got != issueURL("other/zzz", 9) {
		t.Fatalf("a foreign owner's repository took the renamed owner: %s", got)
	}
	if got := c.issuedURL(issueURL("neworg/lib", 5)); got != issueURL("Old-Org/lib", 5) {
		t.Fatalf("the owner rule no longer applies: %s", got)
	}
}

// The chain check names the same alias on every run, from the sorted list, and the messages carry the trimmed values.
func TestRepoRenameChainRefusalIsDeterministicAndTrimmed(t *testing.T) {
	body := `{"repositories":["a/d","a/g"],"repoAliases":{" a/e ":" a/f ","a/f":"a/g","a/b":" a/c ","a/c":"a/d"}}`
	const want = `repoAliases maps "a/b" to "a/c", which is itself an alias: point it at the current repository`
	for i := 0; i < 50; i++ {
		_, err := LoadConfig(writeConfig(t, body))
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Fatalf("run %d: got %v, want %q", i, err, want)
		}
	}
	_, err := LoadConfig(writeConfig(t, `{"repositories":["a/b"],"repoAliases":{" a/x ":" nope "}}`))
	if err == nil || !strings.Contains(err.Error(), `repoAliases "a/x": "nope" is not owner/name`) {
		t.Fatalf("not trimmed: %v", err)
	}
	_, err = LoadConfig(writeConfig(t, `{"repositories":["a/b"],"repoAliases":{" a/b ":" A/B "}}`))
	if err == nil || !strings.Contains(err.Error(), `maps "a/b" to itself`) {
		t.Fatalf("not trimmed: %v", err)
	}
}

// A former owner on either side of an alias, and stray whitespace, read as the same renamed repository.
func TestRepoRenameFormerOwnerOnEitherSideAndWhitespace(t *testing.T) {
	for name, aliases := range map[string]string{
		"former owner on the old side": `{"Old-Org/Old-Name":"neworg/new-name"}`,
		"former owner on the new side": `{"neworg/old-name":"old-org/new-name"}`,
		"former owner on both sides":   `{"old-org/old-name":"old-org/new-name"}`,
		"whitespace around both names": `{"  Old-Org/Old-Name  ":"\tneworg/new-name "}`,
		"current owner on both sides":  `{"neworg/old-name":"neworg/new-name"}`,
	} {
		c, err := LoadConfig(writeConfig(t, `{"repositories":["neworg/new-name"],"ownerAliases":{"old-org":"neworg"},"externalIdOwner":"old-org","repoAliases":`+aliases+`}`))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, r := range []string{"neworg/new-name", "old-org/new-name", "neworg/old-name", "old-org/old-name"} {
			if !c.inRepositories(r) {
				t.Errorf("%s: %s is the renamed repository", name, r)
			}
		}
		if c.inRepositories("other/old-name") {
			t.Errorf("%s: a foreign owner's repository of that name is not the renamed one", name)
		}
		a := newAdapter(t, repoRenameFake(t), c)
		if m := mustCall(t, a, "get", `{"externalId":"`+issueURL("neworg/new-name", 64)+`"}`); m["title"] != "tracked already" {
			t.Errorf("%s: get: %v", name, m)
		}
	}
}

// untrack under the stored (former) name writes to the current name, and asks GitHub under no former name.
func TestRepoRenameUntrackWritesUnderTheCurrentName(t *testing.T) {
	f := repoRenameFake(t)
	a := newAdapter(t, f, repoRenameConfig(t, ""))
	mustCall(t, a, "mark-tracked", markRequest(issueURL("Old-Org/Old-Name", 64)))
	before := len(f.writes())
	mustCall(t, a, "untrack", fmt.Sprintf(`{"externalId":%q}`, issueURL("Old-Org/Old-Name", 64)))
	w := f.writes()
	if len(w) <= before || !strings.Contains(strings.Join(w[before:], " "), "neworg/new-name") {
		t.Fatalf("untrack wrote %v", w[before:])
	}
	for _, r := range f.Requests {
		if strings.Contains(strings.ToLower(r), "old-name") || strings.Contains(strings.ToLower(r), "old-org") {
			t.Fatalf("GitHub was asked under the former name: %s", r)
		}
	}
}

// With externalIdOwner, get and normalize answer the stored id for the renamed repository (its former owner/name as
// written) and the owner rule for a sibling, for a renamed repository as for any other.
func TestRepoRenameExternalIdOwnerInGetAndNormalize(t *testing.T) {
	a := newAdapter(t, repoRenameFake(t), repoRenameConfig(t, `"externalIdOwner":"Old-Org",`))
	stored, sibling := issueURL("Old-Org/Old-Name", 64), issueURL("Old-Org/lib", 5)
	for _, id := range []string{issueURL("neworg/new-name", 64), stored, issueURL("neworg/old-name", 64)} {
		if m := mustCall(t, a, "get", `{"externalId":"`+id+`"}`); m["externalId"] != stored {
			t.Errorf("get %s: %v", id, m)
		}
	}
	if m := mustCall(t, a, "get", `{"externalId":"`+issueURL("neworg/lib", 5)+`"}`); m["externalId"] != sibling {
		t.Errorf("get sibling: %v", m)
	}
	for ref, want := range map[string]string{
		"neworg/new-name#64": stored, "Old-Org/Old-Name#64": stored, issueURL("neworg/new-name", 64): stored,
		"neworg/lib#5": sibling, issueURL("neworg/lib", 5): sibling,
	} {
		if m := mustCall(t, a, "normalize", `{"reference":"`+ref+`"}`); m["externalId"] != want {
			t.Errorf("normalize %s: %v, want %s", ref, m, want)
		}
	}
}
