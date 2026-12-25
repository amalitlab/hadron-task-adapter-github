// Package adapter is the GitHub intake adapter for hadron-cli's task intake
// contract (cor:agt:120:04, contract version 1).
package adapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ConfigEnv names the config file. The CLI removes every HADRON_* variable
// from an adapter's environment, so the adapter's own settings live under its
// own names.
const ConfigEnv = "GITHUB_ADAPTER_CONFIG"

// Team maps a tracker label to the worker who leads that team: the CLI's
// `--for <worker>` asks for the items carrying the label of the team that
// worker leads.
type Team struct {
	Label string `json:"label"`
	Lead  string `json:"lead"`
}

// ReportAction is what `report` does on an issue when a task reaches a state.
type ReportAction struct {
	AddLabels    []string `json:"addLabels"`
	RemoveLabels []string `json:"removeLabels"`
}

// Config is the team's label model: which repositories, which labels exclude
// an item, which label means ready, which labels name a team, how the adapter
// marks a tracked item and what it does on a report. It carries no credential:
// the token is read from GITHUB_TOKEN.
type Config struct {
	// Repositories are the "owner/name" repositories whose open issues are listed.
	Repositories []string `json:"repositories"`
	// ExcludeLabels hide an item that carries any of them (case-insensitive).
	ExcludeLabels []string `json:"excludeLabels"`
	// ReadyLabel is the label that marks an item ready; with RequireReady only
	// items carrying it are listed.
	ReadyLabel   string `json:"readyLabel"`
	RequireReady bool   `json:"requireReady"`
	// Teams map a label to the worker that leads the team.
	Teams []Team `json:"teams"`
	// TrackedLabel, when set, is added by mark-tracked and removed by untrack.
	TrackedLabel string `json:"trackedLabel"`
	// Comment, when true, makes mark-tracked leave one comment naming the task
	// and worker (updated, not repeated, on a re-mark).
	Comment bool `json:"comment"`
	// CommentAuthor is the GitHub login of the account the token acts as. With
	// comment on, the adapter edits only comments carrying its marker AND written
	// by this login, so it never overwrites someone else's text. Unset, the
	// login is read from GET /user, which a personal or fine-grained token
	// answers; an installation token (a GitHub App) cannot, so name the app's
	// bot login here (for example "my-app[bot]").
	CommentAuthor string `json:"commentAuthor"`
	// DefaultRepository lets `normalize` accept "#123".
	DefaultRepository string `json:"defaultRepository"`
	// Report maps a Hadron task state (e.g. "FINISHED", any case) to label changes.
	Report map[string]ReportAction `json:"report"`
	// MaxPagesPerRepository bounds the tracker read (100 issues a page); 0 is
	// the default of 20. A repository past it is refused, never listed in part.
	MaxPagesPerRepository int `json:"maxPagesPerRepository"`
	// OwnerAliases maps a former GitHub owner to its current one (an organization
	// that was renamed): {"old-org": "new-org"}. Every repository the adapter is
	// handed (the config's list, an externalId, a reference) is compared and read
	// under the current owner, so one repository never counts as two. GitHub's API
	// answers 404 for the former owner, so reads always use the current one.
	OwnerAliases map[string]string `json:"ownerAliases"`
	// ExternalIDOwner, when set, is the owner written into the externalIds the
	// adapter issues (list-untracked, changed-since, get, normalize). It must be a
	// current owner or one of the aliases. Hadron matches held tasks by the exact
	// externalId, so after a rename the issued ids keep the owner the stored tasks
	// carry (the former one) until those tasks are re-pointed: a tracked issue is
	// then never listed again. Unset, ids carry the owner GitHub reports.
	ExternalIDOwner string `json:"externalIdOwner"`
	// RepoAliases maps a repository's former "owner/name" to its current one, for a
	// repository that was renamed: {"old-org/old-name": "new-org/new-name"}. The
	// owner part of each side may be a former owner (OwnerAliases is applied
	// first). A repository under either name is the same repository: the config's
	// list, an externalId and a reference are compared, and GitHub is read and
	// written, under the current one. The ids the adapter ISSUES for the renamed
	// repository carry the former "owner/name" exactly as written here, because
	// Hadron matches a held task by its exact externalId: a tracked issue stays
	// tracked and is never listed again, until those tasks are re-pointed.
	RepoAliases map[string]string `json:"repoAliases"`

	repoCanon  map[string]string // former repo (canonical owner, lower case) -> current repo
	repoFormer map[string]string // current repo (canonical, lower case) -> the former "owner/name" as configured
}

// DefaultMaxPages is the read bound per repository when the config sets none.
const DefaultMaxPages = 20

// ConfigPath is where the config is read from: $GITHUB_ADAPTER_CONFIG, else
// $XDG_CONFIG_HOME/hadron-task-adapter-github/config.json, else
// ~/.config/hadron-task-adapter-github/config.json.
func ConfigPath(getenv func(string) string, home func() (string, error)) (string, error) {
	if p := getenv(ConfigEnv); p != "" {
		return p, nil
	}
	if x := getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "hadron-task-adapter-github", "config.json"), nil
	}
	h, err := home()
	if err != nil || h == "" {
		return "", errors.New("no config: set " + ConfigEnv + " (the home directory is unknown)")
	}
	return filepath.Join(h, ".config", "hadron-task-adapter-github", "config.json"), nil
}

// LoadConfig reads and validates the config file. An unknown key is an error,
// so a typo cannot silently disable a filter.
func LoadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the config %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("the config %s is not valid: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("the config %s has text after its JSON object", path)
	}
	if err := c.normalize(); err != nil {
		return nil, fmt.Errorf("the config %s is not valid: %w", path, err)
	}
	return &c, nil
}

func (c *Config) normalize() error {
	if err := c.normalizeOwners(); err != nil {
		return err
	}
	if err := c.normalizeRepoAliases(); err != nil {
		return err
	}
	if len(c.Repositories) == 0 {
		return errors.New("repositories is empty: name at least one owner/name")
	}
	seen := map[string]bool{}
	for i, r := range c.Repositories {
		r = strings.ToLower(strings.TrimSpace(r))
		if !validRepo(r) {
			return fmt.Errorf("repositories[%d] %q is not owner/name", i, c.Repositories[i])
		}
		r = c.canonRepo(r) // a former owner is read under the current one
		if seen[r] {
			return fmt.Errorf("repositories lists %q twice (a former owner and its current one are the same repository)", r)
		}
		seen[r] = true
		c.Repositories[i] = r
	}
	for i, l := range c.ExcludeLabels {
		if strings.TrimSpace(l) == "" {
			return fmt.Errorf("excludeLabels[%d] is blank", i)
		}
		c.ExcludeLabels[i] = strings.TrimSpace(l) // a stray space would silently never match
	}
	c.ReadyLabel, c.TrackedLabel = strings.TrimSpace(c.ReadyLabel), strings.TrimSpace(c.TrackedLabel)
	if c.RequireReady && strings.TrimSpace(c.ReadyLabel) == "" {
		return errors.New("requireReady needs a readyLabel")
	}
	teamLabels := map[string]bool{}
	teamLeads := map[string]bool{}
	for i, t := range c.Teams {
		if strings.TrimSpace(t.Label) == "" || strings.TrimSpace(t.Lead) == "" {
			return fmt.Errorf("teams[%d] needs a label and a lead", i)
		}
		c.Teams[i].Label, c.Teams[i].Lead = strings.TrimSpace(t.Label), strings.TrimSpace(t.Lead) // the request value is trimmed, so the config's is too
		l, w := strings.ToLower(c.Teams[i].Label), strings.ToLower(c.Teams[i].Lead)
		if teamLabels[l] || teamLeads[w] {
			return fmt.Errorf("teams[%d] repeats a label or a lead", i)
		}
		teamLabels[l], teamLeads[w] = true, true
	}
	if c.DefaultRepository != "" {
		d := strings.ToLower(strings.TrimSpace(c.DefaultRepository))
		if !validRepo(d) {
			return fmt.Errorf("defaultRepository %q is not owner/name", c.DefaultRepository)
		}
		c.DefaultRepository = c.canonRepo(d)
	}
	if c.MaxPagesPerRepository < 0 {
		return errors.New("maxPagesPerRepository cannot be negative")
	}
	normalized := map[string]ReportAction{}
	for state, a := range c.Report {
		key := strings.ToUpper(strings.TrimSpace(state))
		if key == "" {
			return errors.New("report has a blank state")
		}
		if _, dup := normalized[key]; dup {
			return fmt.Errorf("report names the state %q twice (states are compared without regard to case)", key)
		}
		for _, l := range append(append([]string{}, a.AddLabels...), a.RemoveLabels...) {
			if strings.TrimSpace(l) == "" {
				return fmt.Errorf("report[%s] has a blank label", state)
			}
		}
		normalized[key] = a
	}
	if c.Report != nil {
		c.Report = normalized
	}
	return nil
}

func (c *Config) maxPages() int {
	if c.MaxPagesPerRepository > 0 {
		return c.MaxPagesPerRepository
	}
	return DefaultMaxPages
}

func (c *Config) inRepositories(repo string) bool {
	repo = c.canonRepo(repo)
	for _, r := range c.Repositories {
		if r == repo {
			return true
		}
	}
	return false
}

func validRepo(r string) bool {
	owner, name, ok := strings.Cut(r, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") || owner == "." || owner == ".." || name == "." || name == ".." {
		return false
	}
	for _, s := range []string{owner, name} {
		for _, c := range s {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return false
			}
		}
	}
	return true
}

// normalizeOwners lower-cases and validates OwnerAliases and ExternalIDOwner.
// An alias must point at a current owner, never at another alias, so the mapping
// is one step and cannot loop. Keys are walked in sorted order so a refusal
// names the same entry every run.
func (c *Config) normalizeOwners() error {
	aliases := map[string]string{}
	froms := make([]string, 0, len(c.OwnerAliases))
	for from := range c.OwnerAliases {
		froms = append(froms, from)
	}
	sort.Strings(froms)
	for _, from := range froms {
		to := c.OwnerAliases[from]
		f, t := strings.ToLower(strings.TrimSpace(from)), strings.ToLower(strings.TrimSpace(to))
		if !validRepo(f+"/x") || !validRepo(t+"/x") {
			return fmt.Errorf("ownerAliases %q: %q is not an owner name", from, to)
		}
		if f == t {
			return fmt.Errorf("ownerAliases maps %q to itself", from)
		}
		if _, dup := aliases[f]; dup {
			return fmt.Errorf("ownerAliases names %q twice (owners are compared without regard to case)", f)
		}
		aliases[f] = t
	}
	current := map[string]bool{}
	for f, t := range aliases {
		if _, chained := aliases[t]; chained {
			return fmt.Errorf("ownerAliases maps %q to %q, which is itself an alias: point it at the current owner", f, t)
		}
		current[t] = true
	}
	if c.OwnerAliases != nil {
		c.OwnerAliases = aliases
	}
	if c.ExternalIDOwner != "" {
		// The spelling is kept as configured: Hadron matches a stored externalId
		// exactly, so the issued id must carry the stored owner's own case.
		o := strings.TrimSpace(c.ExternalIDOwner)
		lo := strings.ToLower(o)
		if !validRepo(lo + "/x") {
			return fmt.Errorf("externalIdOwner %q is not an owner name", c.ExternalIDOwner)
		}
		if len(current) > 1 {
			return errors.New("externalIdOwner is one owner, but ownerAliases names more than one renamed organization: issued ids would not match the stored ones for the others")
		}
		known := current[lo]
		for f := range aliases {
			known = known || f == lo
		}
		if !known {
			return fmt.Errorf("externalIdOwner %q is not named in ownerAliases (it must be a former owner or its current one)", c.ExternalIDOwner)
		}
		c.ExternalIDOwner = o
	}
	return nil
}

// normalizeRepoAliases validates RepoAliases and builds the two lookups. Both
// sides are read under the current owner first. An alias must point at a current
// repository, never at another alias, and no two aliases may share a target, so
// the mapping is one step, cannot loop and never merges two repositories.
func (c *Config) normalizeRepoAliases() error {
	c.repoCanon, c.repoFormer = nil, nil
	if len(c.RepoAliases) == 0 {
		return nil
	}
	froms := make([]string, 0, len(c.RepoAliases))
	for from := range c.RepoAliases {
		froms = append(froms, from)
	}
	sort.Strings(froms)
	canon, former := map[string]string{}, map[string]string{}
	// What the operator wrote for each alias, trimmed, for the messages; cfs is the canonical keys in sorted order.
	wrote := map[string][2]string{}
	cfs := make([]string, 0, len(froms))
	for _, from := range froms {
		to := c.RepoAliases[from]
		f, t := strings.TrimSpace(from), strings.TrimSpace(to)
		lf, lt := strings.ToLower(f), strings.ToLower(t)
		if !validRepo(lf) || !validRepo(lt) {
			return fmt.Errorf("repoAliases %q: %q is not owner/name", f, t)
		}
		cf, ct := c.canonOwner(lf), c.canonOwner(lt)
		if cf == ct {
			return fmt.Errorf("repoAliases maps %q to itself (or to the same repository under a renamed owner)", f)
		}
		if _, dup := canon[cf]; dup {
			return fmt.Errorf("repoAliases names %q twice (repositories are compared without regard to case or a renamed owner)", cf)
		}
		if other, dup := former[ct]; dup {
			return fmt.Errorf("repoAliases maps %q and %q to the same repository %q", other, f, ct)
		}
		canon[cf], former[ct] = ct, f
		wrote[cf] = [2]string{f, t}
		cfs = append(cfs, cf)
	}
	// In sorted order of the canonical names (not the raw keys, whose padding would reorder them), so the alias an error names is the same on every run.
	sort.Strings(cfs)
	for _, cf := range cfs {
		if _, chained := canon[canon[cf]]; chained {
			return fmt.Errorf("repoAliases maps %q to %q, which is itself an alias: point it at the current repository", wrote[cf][0], wrote[cf][1])
		}
	}
	c.repoCanon, c.repoFormer = canon, former
	return nil
}

// canonOwner returns repo, lower-cased, under the current owner (OwnerAliases only).
func (c *Config) canonOwner(repo string) string {
	repo = strings.ToLower(repo)
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return repo
	}
	if to, aliased := c.OwnerAliases[owner]; aliased {
		return to + "/" + name
	}
	return repo
}

// canonRepo returns repo, lower-cased, under the current owner and the current name.
func (c *Config) canonRepo(repo string) string {
	repo = c.canonOwner(repo)
	if to, renamed := c.repoCanon[repo]; renamed {
		return to
	}
	return repo
}

// issuedURL (github.com-style https://host/owner/name/... URLs; the host is not checked) is the externalId the adapter issues for an issue GitHub knows at
// url: the URL itself, with its owner swapped for ExternalIDOwner when the
// issue's repository is one the alias mapping covers.
func (c *Config) issuedURL(url string) string {
	if c.ExternalIDOwner == "" && len(c.repoFormer) == 0 {
		return url
	}
	const pre = "https://"
	rest, ok := strings.CutPrefix(url, pre)
	if !ok {
		return url
	}
	parts := strings.SplitN(rest, "/", 4) // host, owner, name, tail
	if len(parts) != 4 {
		return url
	}
	// A renamed repository keeps the "owner/name" its stored tasks carry (RepoAliases).
	if was, renamed := c.repoFormer[c.canonRepo(parts[1]+"/"+parts[2])]; renamed {
		o, n, _ := strings.Cut(was, "/")
		parts[1], parts[2] = o, n
		return pre + strings.Join(parts, "/")
	}
	if c.ExternalIDOwner == "" {
		return url
	}
	cur := c.canonOwner(parts[1] + "/x") // only the owner is mapped here, so the dummy name is never looked up in RepoAliases
	idCur := c.canonOwner(c.ExternalIDOwner + "/x")
	if cur != idCur { // an owner outside the alias group keeps its own
		return url
	}
	parts[1] = c.ExternalIDOwner
	return pre + strings.Join(parts, "/")
}
