// Package source compares two commits of a repository: how many files
// differ between them, of all of them or of a service's paths. Promotion
// asks it whether the image another environment runs was built from the
// code being delivered; a service with build.paths, whether the image it
// runs was built from its files as they are.
package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/intentd/waas/internal/command"
)

// Compare counts the files that differ between two commits.
type Compare interface {
	// Changed is how many files differ between from and to: of paths
	// (Match), or, none, of the whole repository.
	Changed(ctx context.Context, from, to string, paths []string) (int, error)
}

// githubFiles is the most files GitHub's compare lists: past it, a path
// that isn't listed may still differ.
const githubFiles = 300

var shaRE = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

func checkSHAs(from, to string) error {
	for _, s := range []string{from, to} {
		if !shaRE.MatchString(s) {
			return fmt.Errorf("%q is not a commit hash", s)
		}
	}
	return nil
}

// ForgeSource describes a repository hosted by a Git forge.
// GitHub and GitLab provide provider-specific implementations.
type ForgeSource struct {
	// Repository is the repository path in owner/name format.
	Repository string

	// Token authenticates requests. Empty means anonymous access.
	Token string

	// API is the API base URL. Empty uses the provider's default.
	API string

	// Client sends requests. Nil uses a client with a 30-second timeout.
	Client *http.Client
}

// GitHub source accesses repositories through the GitHub API.
type GitHub struct {
	ForgeSource
}

// GitLab source accesses repositories through the GitLab API.
type GitLab struct {
	ForgeSource
}

var _ Compare = GitHub{}

func (g GitHub) Changed(ctx context.Context, from, to string, paths []string) (int, error) {
	if err := checkSHAs(from, to); err != nil {
		return 0, err
	}
	if strings.Count(g.Repository, "/") != 1 {
		return 0, fmt.Errorf("repository %q is not owner/name", g.Repository)
	}
	api := g.API
	if api == "" {
		api = "https://api.github.com"
	}
	u := fmt.Sprintf("%s/repos/%s/compare/%s...%s", strings.TrimSuffix(api, "/"), g.Repository, url.PathEscape(from), url.PathEscape(to))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("comparing %s with %s: %w", from, to, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("comparing %s with %s: GitHub answered %s", from, to, resp.Status)
	}
	var body struct {
		Files []struct {
			Filename string `json:"filename"`
		} `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("comparing %s with %s: %w", from, to, err)
	}
	n := 0
	for _, f := range body.Files {
		if Match(f.Filename, paths) {
			n++
		}
	}
	if n == 0 && len(paths) > 0 && len(body.Files) >= githubFiles {
		return 0, fmt.Errorf("comparing %s with %s: GitHub lists only %d of the files that differ, none of %s", from, to, githubFiles, strings.Join(paths, ", "))
	}
	return n, nil
}

// Git compares in a checkout, fetching a commit it lacks from origin.
type Git struct {
	// Dir is the checkout.
	Dir string
}

var _ Compare = Git{}

func (g Git) git(ctx context.Context, args ...string) (command.Result, error) {
	return command.Run(ctx, command.Command{Args: append([]string{"git"}, args...), Dir: g.Dir})
}

func (g Git) Changed(ctx context.Context, from, to string, paths []string) (int, error) {
	if err := checkSHAs(from, to); err != nil {
		return 0, err
	}
	for _, sha := range []string{from, to} {
		r, err := g.git(ctx, "cat-file", "-e", sha+"^{commit}")
		if err != nil {
			return 0, err
		}
		if r.ExitCode == 0 {
			continue
		}
		r, err = g.git(ctx, "fetch", "--quiet", "--depth=1", "origin", sha)
		if err != nil {
			return 0, err
		}
		if err := r.Err(); err != nil {
			return 0, fmt.Errorf("fetching %s: %w", sha, err)
		}
	}
	r, err := g.git(ctx, "diff", "--name-only", from, to)
	if err != nil {
		return 0, err
	}
	if err := r.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, f := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
		if f != "" && Match(f, paths) {
			n++
		}
	}
	return n, nil
}
