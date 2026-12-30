package deliver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/intentd/waas/internal/command"
	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
	"github.com/stretchr/testify/require"
)

// Two jobs, each with its own checkout, writing one values file.
func TestNeedsAcrossClones(t *testing.T) {
	const file = "environment/staging/backend.yaml"
	root := t.TempDir()
	git := func(dir string, args ...string) string {
		c := command.Args("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		out, err := command.Output(context.Background(), c)
		require.NoError(t, err)
		return out
	}
	bare, seed := filepath.Join(root, "bare"), filepath.Join(root, "seed")
	git(root, "init", "-q", "--bare", "-b", "main", bare)
	git(root, "clone", "-q", bare, seed)
	require.NoError(t, os.MkdirAll(filepath.Join(seed, "environment/staging"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seed, file),
		[]byte("services:\n  api-staging:\n    tag: old\n  web-staging:\n    tag: old\n"), 0o644))
	git(seed, "add", ".")
	git(seed, "commit", "-qm", "seed")
	git(seed, "push", "-q", "origin", "HEAD:main")

	job := func(name string, needs *Needs) func() error {
		dir := filepath.Join(root, name)
		git(root, "clone", "-q", bare, dir)
		target, err := gitops.DefaultTarget(name, "staging")
		require.NoError(t, err)
		paths, f, doc, err := gitops.Open(dir, target)
		require.NoError(t, err)
		r := Request{Service: name, Environment: "staging", Target: target, GitRef: "main", Attempts: 3, Needs: needs}
		d := Deps{GitOpsDir: dir, Git: gitops.Git{Dir: dir, Author: gitops.Author{Name: "w", Email: "w@w"}}}
		return func() error {
			return land(context.Background(), services.Entry{}, r, d, f, doc, paths, gitops.Image{Tag: "new"}, &Result{}, nil)
		}
	}
	target, err := gitops.DefaultTarget("api-staging", "staging")
	require.NoError(t, err)
	web := job("web-staging", &Needs{Timeout: "30s", Dependencies: []Dependency{{Service: "api-staging", Tag: "new", Target: target}}})
	api := job("api-staging", nil)

	apiErr := make(chan error, 1)
	go func() { time.Sleep(time.Second); apiErr <- api() }()
	webErr := web()
	require.NoError(t, <-apiErr)
	require.NoError(t, webErr)

	require.Equal(t, "services:\n  api-staging:\n    tag: new\n  web-staging:\n    tag: new", strings.TrimSpace(git(bare, "show", "main:"+file)))
}
