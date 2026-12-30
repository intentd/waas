package source

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// PullRequest is what is proposed: Head into Base, on Repository
// (owner/name; in GitLab, the project's path).
type PullRequest struct {
	Repository, Head, Base string
	Title, Body            string
}

// Proposer opens a pull request, or updates the one open from its head;
// either way, its page. Find is the page of the one open from pr's head
// into its base, changing nothing; "" when none is.
type Proposer interface {
	Propose(ctx context.Context, pr PullRequest) (url string, err error)
	Find(ctx context.Context, pr PullRequest) (url string, err error)
}

var (
	_ Proposer = GitHub{}
	_ Proposer = GitLab{}
)

// New is the proposer of the forge named name, github or gitlab, at api,
// signed in with token.
func New(name, api, token string) (Proposer, error) {
	switch name {
	case "github":
		return GitHub{API: api, Token: token}, nil
	case "gitlab":
		return GitLab{API: api, Token: token}, nil
	}
	return nil, fmt.Errorf("no forge %q: github or gitlab", name)
}

// GitHub proposes through GitHub's REST API.
func (g GitHub) Propose(ctx context.Context, pr PullRequest) (string, error) {
	n, _, err := g.open(ctx, pr)
	if err != nil {
		return "", err
	}
	var got struct {
		HTMLURL string `json:"html_url"`
	}
	fields := map[string]string{"title": pr.Title, "body": pr.Body}
	if n > 0 {
		err := g.client().do(ctx, http.MethodPatch, fmt.Sprintf("%s/%d", g.pulls(pr), n), fields, &got)
		return got.HTMLURL, err
	}
	fields["head"], fields["base"] = pr.Head, pr.Base
	err = g.client().do(ctx, http.MethodPost, g.pulls(pr), fields, &got)
	return got.HTMLURL, err
}

func (g GitHub) Find(ctx context.Context, pr PullRequest) (string, error) {
	_, u, err := g.open(ctx, pr)
	return u, err
}

// open is the number and page of the pull request open from pr's head
// into its base; 0 and "" when none is.
func (g GitHub) open(ctx context.Context, pr PullRequest) (int, string, error) {
	owner, _, ok := strings.Cut(pr.Repository, "/")
	if !ok {
		return 0, "", fmt.Errorf("repository %q is not owner/name", pr.Repository)
	}
	var open []struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	q := url.Values{"head": {owner + ":" + pr.Head}, "base": {pr.Base}, "state": {"open"}}
	if err := g.client().do(ctx, http.MethodGet, g.pulls(pr)+"?"+q.Encode(), nil, &open); err != nil {
		return 0, "", err
	}
	if len(open) == 0 {
		return 0, "", nil
	}
	return open[0].Number, open[0].HTMLURL, nil
}

func (g GitHub) pulls(pr PullRequest) string {
	return strings.TrimSuffix(g.API, "/") + "/repos/" + pr.Repository + "/pulls"
}

func (g GitHub) client() client {
	return client{http: g.Client, auth: "Bearer " + g.Token, forge: "GitHub",
		header: map[string]string{"Accept": "application/vnd.github+json"}}
}

// GitLab proposes merge requests through GitLab's REST API.
// api is https://gitlab.com/api/v4
func (g GitLab) Propose(ctx context.Context, pr PullRequest) (string, error) {
	iid, _, err := g.open(ctx, pr)
	if err != nil {
		return "", err
	}
	var got struct {
		WebURL string `json:"web_url"`
	}
	fields := map[string]string{"title": pr.Title, "description": pr.Body}
	if iid > 0 {
		err := g.client().do(ctx, http.MethodPut, fmt.Sprintf("%s/%d", g.requests(pr), iid), fields, &got)
		return got.WebURL, err
	}
	fields["source_branch"], fields["target_branch"] = pr.Head, pr.Base
	err = g.client().do(ctx, http.MethodPost, g.requests(pr), fields, &got)
	return got.WebURL, err
}

func (g GitLab) Find(ctx context.Context, pr PullRequest) (string, error) {
	_, u, err := g.open(ctx, pr)
	return u, err
}

// open is the iid and page of the merge request open from pr's head into
// its base; 0 and "" when none is.
func (g GitLab) open(ctx context.Context, pr PullRequest) (int, string, error) {
	var open []struct {
		IID    int    `json:"iid"`
		WebURL string `json:"web_url"`
	}
	q := url.Values{"source_branch": {pr.Head}, "target_branch": {pr.Base}, "state": {"opened"}}
	if err := g.client().do(ctx, http.MethodGet, g.requests(pr)+"?"+q.Encode(), nil, &open); err != nil {
		return 0, "", err
	}
	if len(open) == 0 {
		return 0, "", nil
	}
	return open[0].IID, open[0].WebURL, nil
}

func (g GitLab) requests(pr PullRequest) string {
	return strings.TrimSuffix(g.API, "/") + "/projects/" + url.PathEscape(pr.Repository) + "/merge_requests"
}

func (g GitLab) client() client {
	return client{http: g.Client, forge: "GitLab", header: map[string]string{"PRIVATE-TOKEN": g.Token}}
}

// client sends a forge's requests, JSON both ways.
type client struct {
	http   *http.Client
	auth   string
	header map[string]string
	forge  string
}

func (c client) do(ctx context.Context, method, u string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.auth != "" {
		req.Header.Set("Authorization", c.auth)
	}
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	h := c.http
	if h == nil {
		h = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := h.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", c.forge, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s answered %s to %s: %s", c.forge, resp.Status, method, strings.TrimSpace(string(msg)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
