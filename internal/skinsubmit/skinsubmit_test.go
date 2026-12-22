package skinsubmit

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/oboo/moho/internal/skingallery"
)

// fakeHub is the part of GitHub that Submit uses, behind a fake gh. A tree
// is a map from path to content; hashes are names it makes up.
type fakeHub struct {
	t *testing.T

	login     string
	push      bool
	authFails bool // `gh auth status` fails
	signedOut bool // the API refuses too
	forkName  string
	forkLate  int  // how often the fork's main is missing first
	syncFails bool // merge-upstream is refused
	pullFails bool

	refs    map[string]string            // "owner/repo branch" → commit
	commits map[string]map[string]string // commit → its files
	parents map[string]string
	blobs   map[string]string
	trees   map[string]map[string]string
	pulls   []map[string]any
	files   map[int][]string // pull request → changed files

	writes  []string       // method and path of everything that is not a GET
	entries []any          // the last tree's entries
	pr      map[string]any // the last pull request's body
	message string         // the last commit's message
	n       int
}

func newHub(t *testing.T) *fakeHub {
	h := &fakeHub{
		t: t, login: "ann", forkName: "ann/bowel-fork",
		refs: map[string]string{Repo + " main": "c-main"},
		commits: map[string]map[string]string{
			"c-main": {"README.md": "bowel", "skins/paper/skin.json": "{}"},
		},
		parents: map[string]string{},
		blobs:   map[string]string{},
		trees:   map[string]map[string]string{},
		files:   map[int][]string{},
	}
	return h
}

func (h *fakeHub) id(kind string) string { h.n++; return fmt.Sprintf("%s-%d", kind, h.n) }

func notFound() error { return errors.New("gh: Not Found (HTTP 404)") }

var (
	reTree    = regexp.MustCompile(`^repos/([^/]+/[^/]+)/git/trees/([^?]+)(\?recursive=1)?$`)
	reRef     = regexp.MustCompile(`^repos/([^/]+/[^/]+)/git/ref/heads/(.+)$`)
	rePatch   = regexp.MustCompile(`^repos/([^/]+/[^/]+)/git/refs/heads/(.+)$`)
	reCommit  = regexp.MustCompile(`^repos/([^/]+/[^/]+)/git/commits/(.+)$`)
	reCreate  = regexp.MustCompile(`^repos/([^/]+/[^/]+)/(git/blobs|git/trees|git/commits|git/refs|merge-upstream)$`)
	reFiles   = regexp.MustCompile(`^repos/` + Repo + `/pulls/(\d+)/files\?per_page=100&page=1$`)
	reCompare = regexp.MustCompile(`^repos/` + Repo + `/compare/([^.]+)\.\.\.([^:]+):main\?per_page=1$`)
)

func (h *fakeHub) gh(_ context.Context, stdin []byte, args ...string) ([]byte, error) {
	if args[0] == "auth" {
		if h.authFails {
			return nil, errors.New("X Failed to log in to github.com account old")
		}
		return nil, nil
	}
	if len(args) < 6 || !slices.Equal(args[:4], []string{"api", "--hostname", "github.com", "--method"}) {
		h.t.Fatalf("gh %q", args)
	}
	method, path := args[4], args[5]
	var body map[string]any
	if stdin != nil {
		if !slices.Equal(args[6:], []string{"--input", "-"}) {
			h.t.Fatalf("a body, but gh %q", args)
		}
		if err := json.Unmarshal(stdin, &body); err != nil {
			h.t.Fatal(err)
		}
	}
	if method != "GET" {
		h.writes = append(h.writes, method+" "+path)
	}
	out, err := h.answer(method, path, body)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		h.t.Fatal(err)
	}
	return b, nil
}

type m = map[string]any

func (h *fakeHub) answer(method, path string, body m) (any, error) {
	if method == "GET" {
		if g := reTree.FindStringSubmatch(path); g != nil {
			return h.tree(g[2], g[3] != "")
		}
		if g := reRef.FindStringSubmatch(path); g != nil {
			if g[1] == h.forkName && g[2] == "main" && h.forkLate > 0 {
				h.forkLate--
				return nil, notFound()
			}
			sha, ok := h.refs[g[1]+" "+g[2]]
			if !ok {
				return nil, notFound()
			}
			return m{"object": m{"sha": sha}}, nil
		}
		if g := reCommit.FindStringSubmatch(path); g != nil {
			return m{"tree": m{"sha": g[2]}}, nil
		}
		if g := reFiles.FindStringSubmatch(path); g != nil {
			var n int
			fmt.Sscan(g[1], &n)
			out := []m{}
			for _, f := range h.files[n] {
				out = append(out, m{"filename": f})
			}
			return out, nil
		}
		if g := reCompare.FindStringSubmatch(path); g != nil {
			// The nearest commit of main's history that the fork's has.
			for a := g[1]; a != ""; a = h.parents[a] {
				for b := h.refs[h.forkName+" main"]; b != ""; b = h.parents[b] {
					if a == b {
						return m{"merge_base_commit": m{"sha": a}}, nil
					}
				}
			}
			return nil, notFound()
		}
		switch path {
		case "user":
			if h.signedOut {
				return nil, errors.New("To get started with GitHub CLI, please run:  gh auth login")
			}
			return m{"login": h.login}, nil
		case "repos/" + Repo:
			return m{"permissions": m{"push": h.push}}, nil
		case "repos/" + Repo + "/pulls?state=open&per_page=100&page=1":
			if h.pulls == nil {
				return []m{}, nil
			}
			return h.pulls, nil
		}
		if p, ok := strings.CutPrefix(path, "repos/"+Repo+"/contents/"); ok {
			p, _ = strings.CutSuffix(p, "?ref=main")
			c, ok := h.commits[h.refs[Repo+" main"]][p]
			if !ok {
				return nil, notFound()
			}
			return m{"content": base64.StdEncoding.EncodeToString([]byte(c)) + "\n"}, nil
		}
	}
	if method == "PATCH" {
		if g := rePatch.FindStringSubmatch(path); g != nil {
			if h.refs[g[1]+" "+g[2]] == "" || body["force"] != true {
				return nil, errors.New("gh: Reference does not exist (HTTP 422)")
			}
			h.refs[g[1]+" "+g[2]] = body["sha"].(string)
			return m{}, nil
		}
	}
	if method == "POST" {
		switch path {
		case "repos/" + Repo + "/forks":
			if body["default_branch_only"] != true {
				h.t.Error("the fork takes every branch")
			}
			if h.refs[h.forkName+" main"] == "" {
				h.refs[h.forkName+" main"] = h.refs[Repo+" main"]
			}
			return m{"full_name": h.forkName}, nil
		case "repos/" + Repo + "/pulls":
			if h.pullFails {
				return nil, errors.New("gh: Validation Failed (HTTP 422)")
			}
			h.pr = body
			return m{"html_url": "https://github.com/" + Repo + "/pull/900"}, nil
		}
		if g := reCreate.FindStringSubmatch(path); g != nil {
			return h.create(g[1], g[2], body)
		}
	}
	h.t.Fatalf("unexpected %s %s", method, path)
	return nil, nil
}

func (h *fakeHub) create(repo, what string, body m) (any, error) {
	switch what {
	case "merge-upstream":
		if h.syncFails {
			return nil, errors.New("gh: refusing to allow an OAuth App to update workflow (HTTP 422)")
		}
		h.refs[repo+" main"] = h.refs[Repo+" main"]
		return m{}, nil
	case "git/blobs":
		b, err := base64.StdEncoding.DecodeString(body["content"].(string))
		if err != nil || body["encoding"] != "base64" {
			h.t.Fatalf("blob %v", body)
		}
		id := h.id("b")
		h.blobs[id] = string(b)
		return m{"sha": id}, nil
	case "git/trees":
		files := maps.Clone(h.commits[body["base_tree"].(string)])
		h.entries = body["tree"].([]any)
		for _, e := range h.entries {
			e := e.(m)
			p := e["path"].(string)
			if e["sha"] == nil {
				if _, ok := files[p]; !ok {
					return nil, errors.New("gh: GitRPC::BadObjectState (HTTP 422)")
				}
				delete(files, p)
				continue
			}
			files[p] = h.blobs[e["sha"].(string)]
		}
		id := h.id("t")
		h.trees[id] = files
		return m{"sha": id}, nil
	case "git/commits":
		id := h.id("c")
		h.commits[id] = h.trees[body["tree"].(string)]
		h.parents[id] = body["parents"].([]any)[0].(string)
		h.message = body["message"].(string)
		return m{"sha": id}, nil
	default: // git/refs
		ref := strings.TrimPrefix(body["ref"].(string), "refs/heads/")
		if h.refs[repo+" "+ref] != "" {
			return nil, errors.New("gh: Reference already exists (HTTP 422)")
		}
		h.refs[repo+" "+ref] = body["sha"].(string)
		return m{}, nil
	}
}

// tree lists one level of a commit. A folder's hash is "<commit>@<path>@"
// and what it holds, so equal folders of one commit chain compare by content.
func (h *fakeHub) tree(sha string, recursive bool) (any, error) {
	commit, dir, _ := strings.Cut(sha, "@")
	dir, _, _ = strings.Cut(dir, "@")
	files, ok := h.commits[commit]
	if !ok {
		h.t.Fatalf("no commit %q", sha)
	}
	if dir != "" {
		dir += "/"
	}
	out, seen := []m{}, map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		rest, ok := strings.CutPrefix(p, dir)
		if !ok {
			continue
		}
		name, _, sub := strings.Cut(rest, "/")
		if sub && !seen[name] {
			seen[name] = true
			out = append(out, m{"path": name, "type": "tree", "sha": h.dirSHA(commit, dir+name)})
		}
		if !sub || recursive {
			out = append(out, m{"path": rest, "type": "blob", "sha": "x"})
		}
	}
	return m{"tree": out}, nil
}

// dirSHA names the oldest commit that has the folder with the same content.
func (h *fakeHub) dirSHA(commit, dir string) string {
	at := func(c string) string {
		var b strings.Builder
		for _, p := range slices.Sorted(maps.Keys(h.commits[c])) {
			if strings.HasPrefix(p, dir+"/") {
				fmt.Fprintf(&b, "%s=%s;", p, h.commits[c][p])
			}
		}
		return b.String()
	}
	for p := h.parents[commit]; p != "" && at(p) == at(commit); p = h.parents[commit] {
		commit = p
	}
	return commit + "@" + dir + "@"
}

func (h *fakeHub) addPull(n int, login, repo, branch string, files ...string) string {
	url := fmt.Sprintf("https://github.com/%s/pull/%d", Repo, n)
	h.pulls = append(h.pulls, m{
		"html_url": url, "number": n, "user": m{"login": login}, "base": m{"ref": "main"},
		"head": m{"ref": branch, "repo": m{"full_name": repo}},
	})
	h.files[n] = files
	h.refs[repo+" "+branch] = "c-main"
	return url
}

func skinJSON(version, author string) string {
	return fmt.Sprintf(`{"format":1,"id":"matcha","version":%q,"minApp":"0.5.0","author":%q,"license":"MIT",
		"names":{"zh":"抹茶","en":"Matcha"},"notes":{"zh":"抹茶绿","en":"Matcha green, closes #1 for @bob"},"tags":["quiet"]}`, version, author)
}

const svg = `<svg xmlns="http://www.w3.org/2000/svg"/>`

// options is a pack on disk and the options to submit it, confirmed.
func options(t *testing.T, h *fakeHub, version, author string) (Options, *Submission) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "matcha")
	write(t, dir, "skin.json", skinJSON(version, author))
	write(t, dir, "images/leaf.svg", svg)
	meta, found := skingallery.Check(dir, "", nil, nil)
	if len(found) > 0 {
		t.Fatal(found)
	}
	shown := &Submission{}
	return Options{
		Dir: dir, Meta: meta, AppVersion: "0.5.9", GH: h.gh, Wait: time.Millisecond,
		Confirm: func(_ context.Context, s Submission) error {
			if len(h.writes) > 0 {
				t.Errorf("written before the user confirmed: %q", h.writes)
			}
			*shown = s
			return nil
		},
	}, shown
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// publish puts matcha 1.0.0 by Ann into the gallery, with an old image.
func (h *fakeHub) publish() {
	files := maps.Clone(h.commits["c-main"])
	files["skins/matcha/skin.json"] = skinJSON("1.0.0", "Ann")
	files["skins/matcha/old.svg"] = svg
	h.commits["c-pub"], h.parents["c-pub"] = files, "c-main"
	h.refs[Repo+" main"] = "c-pub"
}

func wantErr(t *testing.T, h *fakeHub, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not say %q", err, p)
		}
	}
	if len(h.writes) > 0 {
		t.Errorf("wrote %q", h.writes)
	}
}

func TestNewSkinFromAFork(t *testing.T) {
	h := newHub(t)
	h.forkLate = 2
	o, shown := options(t, h, "1.0.0", "Ann")
	write(t, o.Dir, ".DS_Store", "x")
	write(t, o.Dir, ".git/config", "x")
	url, err := Submit(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://github.com/"+Repo+"/pull/900" {
		t.Errorf("url %q", url)
	}
	files := []string{"images/leaf.svg", "skin.json"}
	if shown.Login != "ann" || shown.Update || shown.PullRequest != "" || shown.Name != "Matcha" || !slices.Equal(shown.Files, files) {
		t.Errorf("shown %+v", *shown)
	}
	var paths []string
	for _, e := range h.entries {
		e := e.(m)
		if e["mode"] != "100644" || e["type"] != "blob" || e["sha"] == nil {
			t.Errorf("entry %v", e)
		}
		paths = append(paths, e["path"].(string))
	}
	if want := []string{"skins/matcha/images/leaf.svg", "skins/matcha/skin.json"}; !slices.Equal(paths, want) {
		t.Errorf("tree entries %q, want %q", paths, want)
	}
	got := h.commits[h.refs["ann/bowel-fork skin/matcha"]]
	if got["README.md"] != "bowel" || got["skins/matcha/images/leaf.svg"] != svg {
		t.Errorf("committed %v", got)
	}
	if h.pr["head"] != "ann:skin/matcha" || h.pr["base"] != "main" || h.pr["title"] != "Add the Matcha skin to the gallery" || h.message != h.pr["title"] {
		t.Errorf("pull request %v, message %q", h.pr, h.message)
	}
	if b := h.pr["body"].(string); !strings.Contains(b, "`Matcha green, closes #1 for @bob`") || !strings.Contains(b, "Bowel 0.5.9") {
		t.Errorf("body %s", b)
	}
	for _, w := range h.writes {
		if strings.HasPrefix(w, "POST repos/"+Repo+"/git") {
			t.Errorf("wrote to the upstream repository: %s", w)
		}
	}
}

func TestNotConfirmed(t *testing.T) {
	h := newHub(t)
	o, _ := options(t, h, "1.0.0", "Ann")
	no := errors.New("no")
	o.Confirm = func(context.Context, Submission) error { return no }
	_, err := Submit(context.Background(), o)
	if !errors.Is(err, no) {
		t.Errorf("error %v", err)
	}
	wantErr(t, h, err)
	o.Confirm = nil
	_, err = Submit(context.Background(), o)
	wantErr(t, h, err, "confirm")
}

func TestUpdateRemovesFiles(t *testing.T) {
	h := newHub(t)
	h.publish()
	h.refs[h.forkName+" main"] = "c-main" // behind, until it is synced
	h.refs[h.forkName+" skin/matcha"] = "c-main"
	o, shown := options(t, h, "1.1.0", "Ann")
	if _, err := Submit(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !shown.Update || shown.OldVersion != "1.0.0" {
		t.Errorf("shown %+v", *shown)
	}
	commit := h.refs[h.forkName+" skin/matcha"] // the branch left behind is used again
	got := h.commits[commit]
	if _, ok := got["skins/matcha/old.svg"]; ok || got["skins/matcha/skin.json"] != skinJSON("1.1.0", "Ann") || got["skins/paper/skin.json"] == "" {
		t.Errorf("committed %v", got)
	}
	if h.parents[commit] != "c-pub" || h.pr["title"] != "Update the Matcha skin to 1.1.0" {
		t.Errorf("parent %q, title %q", h.parents[commit], h.pr["title"])
	}
}

func TestStaleFork(t *testing.T) {
	// A new skin is fine on an old main, and the fork's own commits stay out.
	h := newHub(t)
	h.syncFails = true
	h.commits["c-new"], h.parents["c-new"] = h.commits["c-main"], "c-main"
	h.refs[Repo+" main"] = "c-new"
	h.commits["c-own"], h.parents["c-own"] = map[string]string{"mine": "x"}, "c-main"
	h.refs[h.forkName+" main"] = "c-own"
	o, _ := options(t, h, "1.0.0", "Ann")
	if _, err := Submit(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if p := h.parents[h.refs[h.forkName+" skin/matcha"]]; p != "c-main" {
		t.Errorf("built on %q", p)
	}

	// An update needs the pack as it is published.
	h = newHub(t)
	h.syncFails = true
	h.publish()
	h.refs[h.forkName+" main"] = "c-main"
	o, _ = options(t, h, "1.1.0", "Ann")
	if _, err := Submit(context.Background(), o); err == nil || !strings.Contains(err.Error(), "Sync fork") {
		t.Errorf("error %v", err)
	}
	if h.pr != nil || h.refs[h.forkName+" skin/matcha"] != "" {
		t.Error("published from a stale fork")
	}
}

func TestVersionNotRaised(t *testing.T) {
	h := newHub(t)
	h.publish()
	o, _ := options(t, h, "1.0.0", "Ann")
	_, err := Submit(context.Background(), o)
	wantErr(t, h, err, "1.0.0", "raise the version")
}

func TestSomebodyElsesID(t *testing.T) {
	h := newHub(t)
	h.publish()
	o, _ := options(t, h, "2.0.0", "Bob")
	_, err := Submit(context.Background(), o)
	wantErr(t, h, err, "by Ann", "another id")
}

func TestOpenPullRequestIsUpdated(t *testing.T) {
	h := newHub(t)
	h.refs[h.forkName+" main"] = "c-main"
	h.addPull(1, "bob", "bob/bowel", "skin/matcha", "skins/matcha/skin.json")
	h.addPull(2, "ann", h.forkName, "skin/matcha-2", "skins/matcha-2/skin.json") // another skin's
	want := h.addPull(3, "Ann", h.forkName, "skin/matcha", "skins/matcha/skin.json")
	o, shown := options(t, h, "1.0.0", "Ann")
	url, err := Submit(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if url != want || shown.PullRequest != want || h.pr != nil {
		t.Errorf("url %q, shown %q, opened %v", url, shown.PullRequest, h.pr)
	}
	if h.commits[h.refs[h.forkName+" skin/matcha"]]["skins/matcha/skin.json"] == "" {
		t.Error("the branch was not updated")
	}
	if h.refs[h.forkName+" skin/matcha-2"] != "c-main" || h.refs["bob/bowel skin/matcha"] != "c-main" {
		t.Error("another branch was changed")
	}
}

// A pull request that holds more than the skin is left as it is.
func TestOpenPullRequestWithOtherWork(t *testing.T) {
	h := newHub(t)
	h.refs[h.forkName+" main"] = "c-main"
	h.addPull(3, "ann", h.forkName, "skin/matcha", "skins/matcha/skin.json", "README.md")
	o, shown := options(t, h, "1.0.0", "Ann")
	if _, err := Submit(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if shown.PullRequest != "" || h.pr["head"] != "ann:skin/matcha-2" || h.refs[h.forkName+" skin/matcha"] != "c-main" {
		t.Errorf("shown %q, head %v", shown.PullRequest, h.pr["head"])
	}
}

func TestPusherWithABranchClash(t *testing.T) {
	h := newHub(t)
	h.push = true
	h.refs[Repo+" skin/matcha"] = "c-main"
	o, _ := options(t, h, "1.0.0", "Ann")
	if _, err := Submit(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if h.pr["head"] != "skin/matcha-2" || h.refs[Repo+" skin/matcha"] != "c-main" || h.refs[Repo+" skin/matcha-2"] == "" {
		t.Errorf("head %v, refs %v", h.pr["head"], h.refs)
	}
	if slices.Contains(h.writes, "POST repos/"+Repo+"/forks") {
		t.Error("forked a repository the account can push to")
	}
}

func TestPullRequestFails(t *testing.T) {
	h := newHub(t)
	h.pullFails = true
	o, _ := options(t, h, "1.0.0", "Ann")
	_, err := Submit(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "branch skin/matcha in "+h.forkName) {
		t.Errorf("error %v", err)
	}
}

func TestNoGH(t *testing.T) {
	h := newHub(t)
	h.authFails, h.signedOut = true, true
	o, _ := options(t, h, "1.0.0", "Ann")
	_, err := Submit(context.Background(), o)
	if !errors.Is(err, ErrNoGH) {
		t.Errorf("signed out: %v", err)
	}
	wantErr(t, h, err)

	// Another account that expired does not matter.
	h.signedOut = false
	if _, err := Submit(context.Background(), o); err != nil {
		t.Errorf("one expired account: %v", err)
	}

	t.Setenv("PATH", t.TempDir())
	o.GH = nil
	if _, err := Submit(context.Background(), o); !errors.Is(err, ErrNoGH) {
		t.Errorf("no gh: %v", err)
	}
}

func TestFilesRefused(t *testing.T) {
	h := newHub(t)
	o, _ := options(t, h, "1.0.0", "Ann")
	write(t, o.Dir, "run.sh", "x")
	_, err := Submit(context.Background(), o)
	wantErr(t, h, err, "run.sh")
	os.Remove(filepath.Join(o.Dir, "run.sh"))

	secret := filepath.Join(t.TempDir(), "secret.svg")
	write(t, filepath.Dir(secret), "secret.svg", svg)
	if err := os.Symlink(secret, filepath.Join(o.Dir, "link.svg")); err != nil {
		t.Skip(err)
	}
	_, err = Submit(context.Background(), o)
	wantErr(t, h, err, "link.svg")
	if _, err := readPack(o.Dir); err == nil {
		t.Error("readPack took a link")
	}
}

func TestReady(t *testing.T) {
	h := newHub(t)
	o, _ := options(t, h, "1.0.0", "Ann")
	if got := Ready(o.Meta); got != nil {
		t.Errorf("a good pack: %q", got)
	}
	bad := skingallery.Meta{ID: "matcha", Version: "1.0", Author: "you", Names: map[string]string{"zh": "matcha"}, Notes: map[string]string{"en": "x"}}
	var fields []string
	for _, l := range Ready(bad) {
		f, _, _ := strings.Cut(l, ": ")
		fields = append(fields, f)
	}
	if want := []string{"author", "license", "version", "names.zh", "names.en", "notes.zh", "tags"}; !slices.Equal(fields, want) {
		t.Errorf("fields %q, want %q", fields, want)
	}
	o.Meta = bad
	_, err := Submit(context.Background(), o)
	wantErr(t, h, err, "author: ", "tags: ")
}

func TestTextIsInert(t *testing.T) {
	if got, want := inert("A\n@bob #1 [skip ci] GH-2 https://x"), "A @\u200bbob #\u200b1 [\u200bskip ci] GH-\u200b2 https://\u200bx"; got != want {
		t.Errorf("inert = %q, want %q", got, want)
	}
	for in, want := range map[string]string{
		"a @bob\n\n#1": "`a @bob #1`",
		"a `` b":       "```a `` b```",
		"`@bob":        "`` `@bob ``",
	} {
		if got := code(in); got != want {
			t.Errorf("code(%q) = %q, want %q", in, got, want)
		}
	}
}
