package adapter

import (
	"encoding/json"
	"strings"
	"testing"
)

// The GitHub organization was renamed: GitHub answers for the current owner
// ("neworg"), the stored task externalIds still carry the former one
// ("oldorg"). The adapter treats them as one owner.

func renameConfig(t *testing.T, extra string) *Config {
	t.Helper()
	c, err := LoadConfig(writeConfig(t, `{"repositories":["oldorg/app","NewOrg/lib"],"ownerAliases":{"OldOrg":"neworg"},`+extra+`"trackedLabel":"hadron-tracked"}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func renameFake(t *testing.T) *fakeGitHub {
	f := newFake(t)
	f.repos = map[string][]*fakeIssue{"neworg/app": nil, "neworg/lib": nil}
	f.add("neworg/app", &fakeIssue{Number: 64, Title: "tracked already", CreatedAt: "2026-01-01T00:00:00Z"})
	return f
}

func TestRenameConfigNormalizesBothOwnersToTheCurrentOne(t *testing.T) {
	c := renameConfig(t, "")
	if c.Repositories[0] != "neworg/app" || c.Repositories[1] != "neworg/lib" {
		t.Fatalf("%v", c.Repositories)
	}
	if !c.inRepositories("oldorg/app") || !c.inRepositories("NEWORG/app") || c.inRepositories("other/app") {
		t.Fatal("inRepositories must match either owner of a listed repository and no other")
	}
}

func TestRenameConfigRefusesWhatWouldMakeOneRepositoryTwoOrLoop(t *testing.T) {
	for name, body := range map[string]string{
		"both owners of one repo":   `{"repositories":["oldorg/app","neworg/app"],"ownerAliases":{"oldorg":"neworg"}}`,
		"an alias to itself":        `{"repositories":["a/b"],"ownerAliases":{"a":"A"}}`,
		"a chained alias":           `{"repositories":["a/b"],"ownerAliases":{"a":"b","b":"c"}}`,
		"an alias twice":            `{"repositories":["a/b"],"ownerAliases":{"a":"b","A":"c"}}`,
		"a bad alias owner":         `{"repositories":["a/b"],"ownerAliases":{"a/x":"b"}}`,
		"an id owner outside group": `{"repositories":["a/b"],"ownerAliases":{"a":"b"},"externalIdOwner":"zzz"}`,
		"an id owner with no alias": `{"repositories":["a/b"],"externalIdOwner":"a"}`,
	} {
		if _, err := LoadConfig(writeConfig(t, body)); err == nil {
			t.Errorf("%s: the config was accepted", name)
		}
	}
}

func TestRenameAnIdUnderTheFormerOwnerReadsAndWritesTheSameIssue(t *testing.T) {
	f := renameFake(t)
	a := newAdapter(t, f, renameConfig(t, ""))
	for _, id := range []string{issueURL("oldorg/app", 64), issueURL("neworg/app", 64)} {
		m := mustCall(t, a, "get", `{"externalId":"`+id+`"}`)
		if m["title"] != "tracked already" {
			t.Fatalf("%s: %v", id, m)
		}
	}
	if _, r := call(t, a, "mark-tracked", markRequest(issueURL("oldorg/app", 64))); r != nil {
		t.Fatalf("a write under the former owner: %v", r)
	}
	if w := f.writes(); len(w) == 0 || !strings.Contains(strings.Join(w, " "), "neworg/app") {
		t.Fatalf("the write must go to the current owner: %v", w)
	}
	for _, r := range f.Requests {
		if strings.Contains(r, "oldorg") {
			t.Fatalf("GitHub was asked under the former owner: %s", r)
		}
	}
}

func TestRenameWithoutAnIdOwnerIssuesTheOwnerGitHubReports(t *testing.T) {
	f := renameFake(t)
	got := ids(mustCall(t, newAdapter(t, f, renameConfig(t, "")), "list-untracked", `{"limit":100}`))
	if len(got) != 1 || got[0] != issueURL("neworg/app", 64) {
		t.Fatalf("%v", got)
	}
}

// Hadron matches a held task by the exact externalId. With the id owner kept at
// the former owner, list-untracked issues the id the stored task carries, so a
// tracked issue is never listed again; every other call answers the same id.
func TestRenameWithAnIdOwnerTheIssuedIdsMatchTheStoredOnes(t *testing.T) {
	f := renameFake(t)
	a := newAdapter(t, f, renameConfig(t, `"externalIdOwner":"OldOrg",`))
	stored := issueURL("OldOrg/app", 64)
	if got := ids(mustCall(t, a, "list-untracked", `{"limit":100}`)); len(got) != 1 || got[0] != stored {
		t.Fatalf("list-untracked: %v", got)
	}
	if m := mustCall(t, a, "changed-since", `{"since":"2025-01-01T00:00:00Z","limit":100}`); !strings.Contains(toJSON(m), stored) || strings.Contains(toJSON(m), "neworg") {
		t.Fatalf("changed-since: %v", m)
	}
	if m := mustCall(t, a, "get", `{"externalId":"`+issueURL("neworg/app", 64)+`"}`); m["externalId"] != stored {
		t.Fatalf("get: %v", m)
	}
	if m := mustCall(t, a, "normalize", `{"reference":"`+issueURL("neworg/app", 64)+`"}`); m["externalId"] != stored {
		t.Fatalf("normalize: %v", m)
	}
}

func TestRenameAForeignOwnerIsStillOutsideTheConfig(t *testing.T) {
	f := renameFake(t)
	a := newAdapter(t, f, renameConfig(t, `"externalIdOwner":"oldorg",`))
	if _, r := call(t, a, "get", `{"externalId":"`+issueURL("other/app", 64)+`"}`); r == nil {
		t.Fatal("a foreign owner's id was read")
	}
	if !a.noTrackerItem(issueURL("other/app", 64)) {
		t.Fatal("a foreign owner's id is no tracker item of this adapter")
	}
	if a.noTrackerItem(issueURL("oldorg/app", 64)) {
		t.Fatal("the former owner's id is a tracker item")
	}
	if got := a.Config.issuedURL(issueURL("other/app", 64)); got != issueURL("other/app", 64) {
		t.Fatalf("an owner outside the alias group keeps its URL: %s", got)
	}
}

func TestRenameAMovedRepositoryIsStillRefused(t *testing.T) {
	f := renameFake(t)
	f.Moved = map[string]string{"neworg/app": "elsewhere/app"}
	a := newAdapter(t, f, renameConfig(t, ""))
	if _, r := call(t, a, "mark-tracked", markRequest(issueURL("oldorg/app", 64))); r == nil {
		t.Fatal("a repository moved to a foreign owner was written")
	}
	if len(f.writes()) != 0 {
		t.Fatalf("writes: %v", f.writes())
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestRenameTheIssuedOwnerKeepsItsConfiguredSpelling(t *testing.T) { // blind F1
	f := renameFake(t)
	a := newAdapter(t, f, renameConfig(t, `"externalIdOwner":"OldOrg",`))
	if a.Config.ExternalIDOwner != "OldOrg" {
		t.Fatalf("%q", a.Config.ExternalIDOwner)
	}
	want := issueURL("OldOrg/app", 64)
	if got := ids(mustCall(t, a, "list-untracked", `{"limit":100}`)); len(got) != 1 || got[0] != want {
		t.Fatalf("%v, want %s", got, want)
	}
}

func TestRenameAnIdOwnerNeedsASingleRenamedOrganization(t *testing.T) { // blind F2
	body := `{"repositories":["a/x"],"ownerAliases":{"old1":"new1","old2":"new2"},"externalIdOwner":"old1"}`
	_, err := LoadConfig(writeConfig(t, body))
	if err == nil || !strings.Contains(err.Error(), "more than one renamed organization") {
		t.Fatalf("%v", err)
	}
	if _, err := LoadConfig(writeConfig(t, `{"repositories":["a/x"],"ownerAliases":{"old1":"new1","old2":"new2"}}`)); err != nil {
		t.Fatalf("several groups without an id owner are fine: %v", err)
	}
}

func TestRenameConfigRefusalsNameTheirCause(t *testing.T) {
	for want, body := range map[string]string{
		"which is itself an alias":  `{"repositories":["a/b"],"ownerAliases":{"a":"b","b":"c"}}`,
		"to itself":                 `{"repositories":["a/b"],"ownerAliases":{"a":"A"}}`,
		"not named in ownerAliases": `{"repositories":["a/b"],"ownerAliases":{"a":"b"},"externalIdOwner":"zzz"}`,
		"the same repository":       `{"repositories":["oldorg/app","neworg/app"],"ownerAliases":{"oldorg":"neworg"}}`,
	} {
		_, err := LoadConfig(writeConfig(t, body))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func TestRenameReferencesAndFragmentsUnderTheFormerOwner(t *testing.T) { // blind F3, F8
	f := renameFake(t)
	c := renameConfig(t, `"externalIdOwner":"oldorg",`)
	c.DefaultRepository = c.canonRepo("OldOrg/app")
	a := newAdapter(t, f, c)
	want := issueURL("oldorg/app", 64)
	for _, ref := range []string{"OldOrg/App#64", "#64", issueURL("OLDORG/app", 64)} {
		if m := mustCall(t, a, "normalize", `{"reference":"`+ref+`"}`); m["externalId"] != want {
			t.Errorf("%s: %v", ref, m)
		}
	}
	if !a.noTrackerItem(issueURL("oldorg/app", 64) + "#build") {
		t.Fatal("a sub-claim under the former owner is no tracker item")
	}
}

func TestRenameIssuedURLLeavesWhatIsNotAnIssueURL(t *testing.T) {
	c := renameConfig(t, `"externalIdOwner":"oldorg",`)
	for _, u := range []string{"", "http://github.com/neworg/app/issues/1", "https://github.com/neworg", "fit:123"} {
		if got := c.issuedURL(u); got != u {
			t.Errorf("%q became %q", u, got)
		}
	}
}
