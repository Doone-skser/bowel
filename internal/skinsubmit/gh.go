package skinsubmit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/oboo/moho/internal/nowindow"
)

// runGH runs the real gh. Its error carries what gh wrote to stderr, which
// is where the HTTP status of a refused call is ("gh: Not Found (HTTP 404)").
func runGH(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	exe, err := exec.LookPath("gh")
	if err != nil {
		return nil, fmt.Errorf("%w: gh was not found", ErrNoGH)
	}
	cmd := nowindow.CommandContext(ctx, exe, args...)
	for _, kv := range os.Environ() {
		// These two make gh color its output or log into stderr.
		if !strings.HasPrefix(kv, "GH_FORCE_TTY=") && !strings.HasPrefix(kv, "GH_DEBUG=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%s", msg)
		}
		return nil, fmt.Errorf("gh %s: %w", args[0], err)
	}
	return stdout.Bytes(), nil
}

var httpStatus = regexp.MustCompile(`\(HTTP (\d{3})\)`)

// status is the HTTP status in an error from gh, "" when it has none.
func status(err error) string {
	if err == nil {
		return ""
	}
	if m := httpStatus.FindStringSubmatch(err.Error()); m != nil {
		return m[1]
	}
	return ""
}

// client calls the GitHub API through gh.
type client struct {
	gh func(ctx context.Context, stdin []byte, args ...string) ([]byte, error)
}

// call sends body, when there is one, and decodes the answer into out, when
// it is not nil. The host is named because GH_HOST may point gh elsewhere.
func (c client) call(ctx context.Context, method, path string, body, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	args := []string{"api", "--hostname", "github.com", "--method", method, path}
	var stdin []byte
	if body != nil {
		var err error
		if stdin, err = json.Marshal(body); err != nil {
			return err
		}
		args = append(args, "--input", "-")
	}
	b, err := c.gh(ctx, stdin, args...)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("GitHub's answer to %s could not be read: %w", path, err)
	}
	return nil
}

func (c client) get(ctx context.Context, path string, out any) error {
	return c.call(ctx, "GET", path, nil, out)
}

// list gets every page of a list. path has no query, or ends in one.
func list[T any](ctx context.Context, c client, path string) ([]T, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	var all []T
	for page := 1; ; page++ {
		var some []T
		if err := c.get(ctx, fmt.Sprintf("%s%sper_page=100&page=%d", path, sep, page), &some); err != nil {
			return nil, err
		}
		all = append(all, some...)
		if len(some) < 100 {
			return all, nil
		}
	}
}

type pull struct {
	URL    string `json:"html_url"`
	Number int    `json:"number"`
	User   struct {
		Login string `json:"login"`
	} `json:"user"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Head struct {
		Ref  string `json:"ref"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"` // null once the fork is deleted
	} `json:"head"`
}

// repo is the repository the pull request's branch is in, "" when gone.
func (p pull) repo() string {
	if p.Head.Repo == nil {
		return ""
	}
	return p.Head.Repo.FullName
}

type entry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
}

type tree struct {
	Tree      []entry `json:"tree"`
	Truncated bool    `json:"truncated"`
}

// packTree finds skins/<id> in a commit: the folder's own hash and the
// paths of the files inside it, "" and none when the commit has no such
// folder.
func (c client) packTree(ctx context.Context, repo, commit, id string) (sha string, files []string, err error) {
	sha = commit
	for _, name := range []string{"skins", id} {
		var t tree
		if err := c.get(ctx, "repos/"+repo+"/git/trees/"+sha, &t); err != nil {
			return "", nil, err
		}
		sha = ""
		for _, e := range t.Tree {
			if e.Path == name && e.Type == "tree" {
				sha = e.SHA
			}
		}
		if sha == "" {
			return "", nil, nil
		}
	}
	var t tree
	if err := c.get(ctx, "repos/"+repo+"/git/trees/"+sha+"?recursive=1", &t); err != nil {
		return "", nil, err
	}
	if t.Truncated {
		return "", nil, fmt.Errorf("skins/%s is too large to list", id)
	}
	for _, e := range t.Tree {
		if e.Type != "tree" {
			files = append(files, e.Path)
		}
	}
	return sha, files, nil
}

// branchSHA is the commit repo's branch is at, "" when there is no such
// branch.
func (c client) branchSHA(ctx context.Context, repo, branch string) (string, error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	err := c.get(ctx, "repos/"+repo+"/git/ref/heads/"+branch, &ref)
	if status(err) == "404" {
		return "", nil
	}
	return ref.Object.SHA, err
}
