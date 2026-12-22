// Package skinsubmit publishes a skin pack on this computer as a pull
// request to Bowel's repository, without cloning it: the files go up
// through GitHub's API, by the user's own signed-in gh.
package skinsubmit

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/oboo/moho/internal/skingallery"
)

// Repo is the repository the gallery is built from.
const Repo = "21stware/bowel"

// UploadURL is the page to upload a pack's folder by hand.
const UploadURL = "https://github.com/" + Repo + "/upload/main/skins"

// ErrNoGH says gh is missing or not signed in to github.com. The pack can
// still be uploaded by hand, at UploadURL.
var ErrNoGH = errors.New("the GitHub CLI (gh) is not installed or not signed in")

// Submission is what would be published, shown to the user before anything
// is.
type Submission struct {
	ID, Name, Version, Author, License string

	Repo        string   // Repo
	Login       string   // the GitHub account that opens it
	Update      bool     // the gallery already has this id; OldVersion is its version
	OldVersion  string   //
	Files       []string // slash paths inside the pack, sorted
	PullRequest string   // URL of this account's open pull request for this skin, updated instead of opening another; "" for a new one
}

// Options is what Submit needs.
type Options struct {
	Dir        string           // the pack's folder
	Meta       skingallery.Meta // its skin.json, as skingallery.Check read it
	AppVersion string

	// GH runs gh with args and stdin and returns its stdout. Its error must
	// carry gh's stderr. nil runs the real gh.
	GH func(ctx context.Context, stdin []byte, args ...string) ([]byte, error)
	// Confirm shows the user what would be published. When it returns an
	// error, nothing was published and Submit returns that error.
	Confirm func(ctx context.Context, s Submission) error
	// Wait is the time between looks at a new fork that is not ready yet;
	// 0 is 2 seconds.
	Wait time.Duration
}

// forkLooks is how often a new fork is looked at before giving up: a
// minute, at the usual Wait.
const forkLooks = 30

var semver = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// Ready lists what the gallery wants of a pack beyond skingallery.Check,
// one plain line each, "field: message". It is nil when the pack is ready.
func Ready(m skingallery.Meta) []string {
	var out []string
	add := func(field, msg string) { out = append(out, field+": "+msg) }
	blank := func(s string) bool { return strings.TrimSpace(s) == "" }

	switch {
	case blank(m.Author):
		add("author", "say who made the skin")
	case strings.EqualFold(strings.TrimSpace(m.Author), "you"):
		add("author", `"you" is a placeholder; say who made the skin`)
	}
	if blank(m.License) {
		add("license", "name the license the skin and its images are under, such as MIT or CC-BY-4.0")
	}
	if !semver.MatchString(m.Version) {
		add("version", fmt.Sprintf("%q is not a semantic version such as 1.0.0", m.Version))
	}
	for _, lang := range []string{"zh", "en"} {
		switch name := strings.TrimSpace(m.Names[lang]); name {
		case "":
			add("names."+lang, "missing")
		case m.ID:
			add("names."+lang, "is only the id; give the skin a name people read")
		}
	}
	for _, lang := range []string{"zh", "en"} {
		if blank(m.Notes[lang]) {
			add("notes."+lang, "missing; describe the skin in one line")
		}
	}
	if !slices.ContainsFunc(m.Tags, func(t string) bool { return !blank(t) }) {
		add("tags", "add at least one, such as quiet, warm or retro")
	}
	return out
}

// file is one file of the pack, held from before the user is asked, so what
// is published is what was shown.
type file struct {
	path string
	data []byte
}

// readPack reads the files skingallery.Check looks at, sorted. It skips dot
// files and folders as Check does, and reads nothing outside dir.
func readPack(dir string) ([]file, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var files []file
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case p == ".":
			return nil
		case strings.HasPrefix(d.Name(), "."):
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s: not a plain file", p)
		}
		b, err := root.ReadFile(p)
		if err != nil {
			return err
		}
		files = append(files, file{p, b})
		return nil
	})
	slices.SortFunc(files, func(a, b file) int { return strings.Compare(a.path, b.path) })
	return files, err
}

// Submit publishes the pack as a pull request and returns its URL. It
// changes nothing on GitHub before Confirm returns nil.
func Submit(ctx context.Context, o Options) (url string, err error) {
	if p := Ready(o.Meta); p != nil {
		return "", errors.New("the skin is not ready for the gallery:\n" + strings.Join(p, "\n"))
	}
	m, found := skingallery.Check(o.Dir, o.Meta.ID, nil, nil)
	if len(found) > 0 {
		return "", found
	}
	if m.Version != o.Meta.Version || m.Author != o.Meta.Author || m.License != o.Meta.License {
		return "", errors.New("skin.json changed since it was checked; run it again")
	}
	files, err := readPack(o.Dir)
	if err != nil {
		return "", err
	}
	if o.GH == nil {
		o.GH = runGH
	}
	if o.Wait <= 0 {
		o.Wait = 2 * time.Second
	}
	s := submitter{client: client{o.GH}, o: o, m: m, files: files}

	if s.login, err = s.signedIn(ctx); err != nil {
		return "", err
	}
	sub := Submission{
		ID: m.ID, Name: m.Names["en"], Version: m.Version, Author: m.Author, License: m.License,
		Repo: Repo, Login: s.login,
	}
	for _, f := range files {
		sub.Files = append(sub.Files, f.path)
	}
	if sub.OldVersion, sub.Update, err = s.published(ctx); err != nil {
		return "", err
	}
	s.update = sub.Update
	mine, err := s.look(ctx)
	if err != nil {
		return "", err
	}
	if mine != nil {
		sub.PullRequest = mine.URL
	}

	if o.Confirm == nil {
		return "", errors.New("nobody was asked to confirm; nothing was published")
	}
	if err := o.Confirm(ctx, sub); err != nil {
		return "", err
	}
	return s.publish(ctx, mine)
}

// submitter is one submission under way.
type submitter struct {
	client
	o      Options
	m      skingallery.Meta
	files  []file
	login  string
	update bool   // the gallery has the skin
	push   bool   // the account can push to Repo
	open   []pull // every open pull request of Repo
}

// signedIn is the account gh acts as. `gh auth status` also fails when some
// other account it knows has expired, so the API has the last word.
func (s *submitter) signedIn(ctx context.Context) (string, error) {
	_, authErr := s.gh(ctx, nil, "auth", "status", "--hostname", "github.com")
	if errors.Is(authErr, ErrNoGH) {
		return "", authErr
	}
	var user struct {
		Login string `json:"login"`
	}
	err := s.get(ctx, "user", &user)
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil && (authErr != nil || status(err) == "401"):
		return "", fmt.Errorf("%w: %v", ErrNoGH, err)
	case err != nil:
		return "", fmt.Errorf("asking GitHub who is signed in: %w", err)
	case user.Login == "":
		return "", errors.New("GitHub did not say who is signed in")
	}
	return user.Login, nil
}

// published looks the id up in the gallery, and refuses when this pack
// cannot take that place.
func (s *submitter) published(ctx context.Context) (version string, ok bool, err error) {
	var c struct {
		Content []byte `json:"content"` // base64, which is how JSON writes bytes
	}
	err = s.get(ctx, "repos/"+Repo+"/contents/skins/"+s.m.ID+"/skin.json?ref=main", &c)
	if status(err) == "404" {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("looking up %s in the gallery: %w", s.m.ID, err)
	}
	var old skingallery.Meta
	if err := json.Unmarshal(c.Content, &old); err != nil {
		return "", false, fmt.Errorf("the gallery's skins/%s/skin.json could not be read: %w", s.m.ID, err)
	}
	if strings.TrimSpace(old.Author) != strings.TrimSpace(s.m.Author) {
		return "", false, fmt.Errorf("the gallery already has a skin with the id %q, by %s; pick another id for this one", s.m.ID, old.Author)
	}
	if skingallery.Compare(s.m.Version, old.Version) <= 0 {
		return "", false, fmt.Errorf("the gallery already has %s %s; raise the version above that (this one is %s)", s.m.ID, old.Version, s.m.Version)
	}
	return old.Version, true, nil
}

// branchName is the name of the nth branch tried for the skin, from 1.
func (s *submitter) branchName(n int) string {
	if n == 1 {
		return "skin/" + s.m.ID
	}
	return fmt.Sprintf("skin/%s-%d", s.m.ID, n)
}

// look reads what the account may do and which pull requests are open, and
// returns the account's own for this skin, nil when it has none.
func (s *submitter) look(ctx context.Context) (*pull, error) {
	var repo struct {
		Permissions struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	if err := s.get(ctx, "repos/"+Repo, &repo); err != nil {
		return nil, fmt.Errorf("reading %s: %w", Repo, err)
	}
	s.push = repo.Permissions.Push
	var err error
	if s.open, err = list[pull](ctx, s.client, "repos/"+Repo+"/pulls?state=open"); err != nil {
		return nil, fmt.Errorf("listing the open pull requests: %w", err)
	}
	name := regexp.MustCompile(`^skin/` + regexp.QuoteMeta(s.m.ID) + `(-[0-9]+)?$`)
	for i, p := range s.open {
		if !strings.EqualFold(p.User.Login, s.login) || p.Base.Ref != "main" || !name.MatchString(p.Head.Ref) {
			continue
		}
		owner, _, _ := strings.Cut(p.repo(), "/")
		if inRepo := strings.EqualFold(p.repo(), Repo); inRepo && !s.push || !inRepo && !strings.EqualFold(owner, s.login) {
			continue // its branch is not the account's to change
		}
		// skin/a-2 may be the second branch of skin a or the first of skin
		// a-2, and the branch may hold other work, which would be lost.
		changed, err := list[struct {
			Filename string `json:"filename"`
		}](ctx, s.client, fmt.Sprintf("repos/%s/pulls/%d/files", Repo, p.Number))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", p.URL, err)
		}
		only := len(changed) > 0
		for _, f := range changed {
			only = only && strings.HasPrefix(f.Filename, "skins/"+s.m.ID+"/")
		}
		if only {
			return &s.open[i], nil
		}
	}
	return nil, nil
}

// publish does everything that writes to GitHub. mine is the pull request
// to update, nil to open one.
func (s *submitter) publish(ctx context.Context, mine *pull) (string, error) {
	repo := Repo
	switch {
	case mine != nil:
		repo = mine.repo()
	case !s.push:
		var err error
		if repo, err = s.fork(ctx); err != nil {
			return "", err
		}
	}
	if repo != Repo {
		// Bring the fork's main up to date. A token without the workflow
		// scope may not do this. An older main still makes a clean pull
		// request; parent refuses where it would not.
		_ = s.call(ctx, "POST", "repos/"+repo+"/merge-upstream", map[string]any{"branch": "main"}, nil)
	}
	parent, err := s.parent(ctx, repo)
	if err != nil {
		return "", err
	}
	commit, err := s.commit(ctx, repo, parent)
	if err != nil {
		return "", err
	}
	branch, exists := "", true
	if mine != nil {
		branch = mine.Head.Ref
	} else if branch, exists, err = s.freeBranch(ctx, repo); err != nil {
		return "", err
	}
	if exists {
		err = s.call(ctx, "PATCH", "repos/"+repo+"/git/refs/heads/"+branch, map[string]any{"sha": commit, "force": true}, nil)
	} else {
		err = s.call(ctx, "POST", "repos/"+repo+"/git/refs", map[string]any{"ref": "refs/heads/" + branch, "sha": commit}, nil)
	}
	if err != nil {
		return "", fmt.Errorf("writing the branch %s in %s: %w", branch, repo, err)
	}
	if mine != nil {
		return mine.URL, nil
	}

	head := branch
	body := map[string]any{"title": s.title(), "body": s.body(), "base": "main"}
	if repo != Repo {
		owner, _, _ := strings.Cut(repo, "/")
		head = owner + ":" + branch
		body["maintainer_can_modify"] = true
	}
	body["head"] = head
	var pr pull
	if err := s.call(ctx, "POST", "repos/"+Repo+"/pulls", body, &pr); err != nil {
		return "", fmt.Errorf("the skin was pushed to the branch %s in %s, but the pull request could not be opened: %w\nopen it at https://github.com/%s/compare/main...%s?expand=1", branch, repo, err, Repo, head)
	}
	return pr.URL, nil
}

// fork makes the account's fork, or finds the one it has, and waits
// until it can be read.
func (s *submitter) fork(ctx context.Context) (string, error) {
	var f struct {
		FullName string `json:"full_name"` // a fork may have another name
	}
	if err := s.call(ctx, "POST", "repos/"+Repo+"/forks", map[string]any{"default_branch_only": true}, &f); err != nil {
		return "", fmt.Errorf("forking %s: %w", Repo, err)
	}
	if f.FullName == "" {
		return "", errors.New("GitHub did not name the new fork")
	}
	for i := 0; ; i++ {
		sha, err := s.branchSHA(ctx, f.FullName, "main")
		if sha != "" {
			break
		}
		// GitHub answers 409 for a repository that is still being filled.
		if err != nil && status(err) != "409" {
			return "", fmt.Errorf("reading the fork %s: %w", f.FullName, err)
		}
		if i == forkLooks {
			return "", fmt.Errorf("the fork %s has no main branch that can be read yet; try again in a few minutes", f.FullName)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(s.o.Wait):
		}
	}
	return f.FullName, nil
}

// parent is the commit to build on: the newest one of Repo's main that repo
// has too. In a fork that is not the head of its own main, whose extra
// commits would end up in the pull request.
func (s *submitter) parent(ctx context.Context, repo string) (string, error) {
	main, err := s.branchSHA(ctx, Repo, "main")
	if err == nil && main == "" {
		err = errors.New("it has no main branch")
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", Repo, err)
	}
	if strings.EqualFold(repo, Repo) {
		return main, nil
	}
	owner, _, _ := strings.Cut(repo, "/")
	var cmp struct {
		Base struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	if err := s.get(ctx, "repos/"+Repo+"/compare/"+main+"..."+owner+":main?per_page=1", &cmp); err != nil {
		return "", fmt.Errorf("comparing %s with %s: %w", repo, Repo, err)
	}
	if cmp.Base.SHA == "" {
		return "", fmt.Errorf("%s shares no history with %s", repo, Repo)
	}
	if cmp.Base.SHA == main || !s.update {
		return cmp.Base.SHA, nil
	}
	// An update has to start from the pack as it is published, or the pull
	// request would conflict or leave files behind.
	want, _, err := s.packTree(ctx, Repo, main, s.m.ID)
	if err != nil {
		return "", fmt.Errorf("reading the published skin: %w", err)
	}
	have, _, err := s.packTree(ctx, repo, cmp.Base.SHA, s.m.ID)
	if err != nil {
		return "", fmt.Errorf("reading the skin in %s: %w", repo, err)
	}
	if want != have {
		return "", fmt.Errorf("the fork %s has an older copy of this skin and could not be brought up to date; press Sync fork at https://github.com/%s and try again", repo, repo)
	}
	return cmp.Base.SHA, nil
}

// commit makes a commit on parent in which skins/<id>/ is exactly the pack.
// No branch points to it yet.
func (s *submitter) commit(ctx context.Context, repo, parent string) (string, error) {
	var base struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := s.get(ctx, "repos/"+repo+"/git/commits/"+parent, &base); err != nil {
		return "", fmt.Errorf("reading %s: %w", repo, err)
	}
	_, old, err := s.packTree(ctx, repo, parent, s.m.ID)
	if err != nil {
		return "", fmt.Errorf("reading the skin in %s: %w", repo, err)
	}
	type sha struct {
		SHA string `json:"sha"`
	}
	dir := "skins/" + s.m.ID
	var entries []map[string]any
	add := func(p string, sha any) {
		entries = append(entries, map[string]any{"path": path.Join(dir, p), "mode": "100644", "type": "blob", "sha": sha})
	}
	for _, f := range s.files {
		var blob sha
		body := map[string]any{"content": base64.StdEncoding.EncodeToString(f.data), "encoding": "base64"}
		if err := s.call(ctx, "POST", "repos/"+repo+"/git/blobs", body, &blob); err != nil {
			return "", fmt.Errorf("uploading %s: %w", f.path, err)
		}
		add(f.path, blob.SHA)
	}
	for _, p := range old {
		if !slices.ContainsFunc(s.files, func(f file) bool { return f.path == p }) {
			add(p, nil) // null removes it
		}
	}
	var t, c sha
	if err := s.call(ctx, "POST", "repos/"+repo+"/git/trees", map[string]any{"base_tree": base.Tree.SHA, "tree": entries}, &t); err != nil {
		return "", fmt.Errorf("writing the skin's folder: %w", err)
	}
	if err := s.call(ctx, "POST", "repos/"+repo+"/git/commits", map[string]any{"message": s.title(), "tree": t.SHA, "parents": []string{parent}}, &c); err != nil {
		return "", fmt.Errorf("writing the commit: %w", err)
	}
	return c.SHA, nil
}

// freeBranch picks the branch for a new pull request, and says whether it
// exists. A branch left in the account's fork with no open pull request is
// used again; any other that exists is somebody's, and passed over.
func (s *submitter) freeBranch(ctx context.Context, repo string) (branch string, exists bool, err error) {
	for n := 1; n <= 50; n++ {
		branch = s.branchName(n)
		sha, err := s.branchSHA(ctx, repo, branch)
		if err != nil {
			return "", false, fmt.Errorf("looking for the branch %s in %s: %w", branch, repo, err)
		}
		if sha == "" {
			return branch, false, nil
		}
		used := slices.ContainsFunc(s.open, func(p pull) bool {
			return strings.EqualFold(p.repo(), repo) && p.Head.Ref == branch
		})
		if repo != Repo && !used {
			return branch, true, nil
		}
	}
	return "", false, fmt.Errorf("%s has too many branches named %s", repo, s.branchName(1))
}

// title is the commit's message and the pull request's title.
func (s *submitter) title() string {
	name := inert(s.m.Names["en"])
	if s.update {
		return "Update the " + name + " skin to " + s.m.Version
	}
	return "Add the " + name + " skin to the gallery"
}

func (s *submitter) body() string {
	return fmt.Sprintf(`%s

- Skin: %s
- Version: %s
- Author: %s
- License: %s

Only files in %s change. CI posts previews of the skin here.

Made with `+"`bowel skin submit`"+` in Bowel %s.
`, code(s.m.Notes["en"]), code(s.m.ID), code(s.m.Version), code(s.m.Author), code(s.m.License),
		code("skins/"+s.m.ID+"/"), inert(s.o.AppVersion))
}

// oneLine puts text on one line, without control characters.
func oneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

var active = regexp.MustCompile(`(?i)[@#\[]|://|\bgh-`)

// inert is the pack's text with a zero-width space after whatever GitHub
// would act on: a mention, a reference that links or closes an issue, and
// [skip ci]. Titles and commit messages have no code spans to do it.
func inert(text string) string {
	return active.ReplaceAllString(oneLine(text), "$0\u200b")
}

var backticks = regexp.MustCompile("`+")

// code is the pack's text as a Markdown code span, in which GitHub acts on
// nothing.
func code(text string) string {
	text = oneLine(text)
	fence := "`"
	for _, run := range backticks.FindAllString(text, -1) {
		if len(run) >= len(fence) {
			fence = run + "`"
		}
	}
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		text = " " + text + " "
	}
	return fence + text + fence
}
