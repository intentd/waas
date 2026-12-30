package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/command"
)

func TestGitHub(t *testing.T) {
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		if strings.Contains(r.URL.Path, "0000000") {
			http.Error(w, "nope", http.StatusNotFound)
			return
		}
		if strings.Contains(r.URL.Path, "1111111") { // as many files as GitHub lists
			files := make([]string, 300)
			for i := range files {
				files[i] = `{"filename": "web/f"}`
			}
			_, _ = w.Write([]byte(`{"files": [` + strings.Join(files, ",") + `]}`))
			return
		}
		_, _ = w.Write([]byte(`{"files": [{"filename": "api/main.go"}, {"filename": "apiary/x"}, {"filename": "README.md"}]}`))
	}))
	defer srv.Close()
	g := GitHub{Repository: "acme/shop", Token: "t", API: srv.URL}
	n, err := g.Changed(context.Background(), "abc1234", "def5678", nil)
	if err != nil || n != 3 {
		t.Fatalf("%d, %v", n, err)
	}
	if path != "/repos/acme/shop/compare/abc1234...def5678" || auth != "Bearer t" {
		t.Errorf("asked %s with %q", path, auth)
	}
	// A directory holds what's under it, not a sibling that starts alike.
	if n, err := g.Changed(context.Background(), "abc1234", "def5678", []string{"api"}); err != nil || n != 1 {
		t.Errorf("api: %d, %v", n, err)
	}
	if n, err := g.Changed(context.Background(), "abc1234", "def5678", []string{"README.md", "web"}); err != nil || n != 1 {
		t.Errorf("README.md, web: %d, %v", n, err)
	}
	if n, err := g.Changed(context.Background(), "abc1234", "def5678", []string{".", "!**/*.md", "!apiary"}); err != nil || n != 1 {
		t.Errorf("all but docs and apiary: %d, %v", n, err)
	}
	// GitHub lists 300 files at most: none of the paths among them can't say.
	if _, err := g.Changed(context.Background(), "1111111", "def5678", []string{"api"}); err == nil || !strings.Contains(err.Error(), "only 300") {
		t.Errorf("past GitHub's list: %v", err)
	}
	if n, err := g.Changed(context.Background(), "1111111", "def5678", []string{"web"}); err != nil || n != 300 {
		t.Errorf("web in GitHub's list: %d, %v", n, err)
	}
	if _, err := g.Changed(context.Background(), "0000000", "def5678", nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("not found: %v", err)
	}
	if _, err := g.Changed(context.Background(), "main", "def5678", nil); err == nil {
		t.Error("a branch name is not a commit")
	}
	if _, err := (GitHub{Repository: "shop", API: srv.URL}).Changed(context.Background(), "abc1234", "def5678", nil); err == nil {
		t.Error("repository without owner")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	r, err := command.Run(context.Background(), command.Command{Args: append([]string{"git"}, args...), Dir: dir,
		Env: map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"}})
	if err == nil {
		err = r.Err()
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(r.Stdout)
}

func TestGit(t *testing.T) {
	if !command.Succeeds(context.Background(), command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := t.TempDir()
	origin, clone := filepath.Join(dir, "origin"), filepath.Join(dir, "clone")
	git(t, dir, "init", "-q", "-b", "main", origin)
	commit := func(file, text string) string {
		if err := os.WriteFile(filepath.Join(origin, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, origin, "add", ".")
		git(t, origin, "commit", "-qm", file)
		return git(t, origin, "rev-parse", "HEAD")
	}
	a := commit("a", "1")
	b := commit("README", "docs")
	git(t, dir, "clone", "-q", "--depth=1", "file://"+origin, clone)
	c := commit("a", "2")
	// Allow fetching any commit by hash, as GitHub does.
	git(t, origin, "config", "uploadpack.allowAnySHA1InWant", "true")

	g := Git{Dir: clone}
	if n, err := g.Changed(context.Background(), b, b, nil); err != nil || n != 0 {
		t.Errorf("same: %d, %v", n, err)
	}
	// a is not in the shallow clone, nor c: both are fetched.
	if n, err := g.Changed(context.Background(), a, b, nil); err != nil || n != 1 {
		t.Errorf("a..b: %d, %v", n, err)
	}
	if n, err := g.Changed(context.Background(), a, c, nil); err != nil || n != 2 {
		t.Errorf("a..c: %d, %v", n, err)
	}
	// Of paths: only README changed between a and b, only a between b and c.
	if n, err := g.Changed(context.Background(), a, b, []string{"a"}); err != nil || n != 0 {
		t.Errorf("a..b of a: %d, %v", n, err)
	}
	if n, err := g.Changed(context.Background(), b, c, []string{"a", "README"}); err != nil || n != 1 {
		t.Errorf("b..c of a, README: %d, %v", n, err)
	}
	if n, err := g.Changed(context.Background(), a, c, []string{".", "!README"}); err != nil || n != 1 {
		t.Errorf("a..c but README: %d, %v", n, err)
	}
	if _, err := g.Changed(context.Background(), strings.Repeat("f", 40), b, nil); err == nil {
		t.Error("an unknown commit: no error")
	}
}
