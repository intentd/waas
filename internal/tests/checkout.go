package tests

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
)

// Checkouts are the repositories tests run in: each test with a checkout,
// by name, to its clone.
type Checkouts map[string]string

// Git is how Clone reaches the repositories: the CI's git host for an
// owner/name, the user a token signs in as, and where a token's variable
// is read.
type Git struct {
	Host, User string
	Getenv     func(string) string
}

// Clone clones the repository each test checks out, once for each
// repository and ref, into a directory of its own; done removes them all.
// A checkout's token is read from its token_env, which must then be set.
func Clone(ctx context.Context, all []services.Test, g Git) (Checkouts, func(), error) {
	out := Checkouts{}
	var dirs []string
	done := func() {
		for _, d := range dirs {
			_ = os.RemoveAll(d)
		}
	}
	cloned := map[services.Checkout]string{}
	for _, t := range all {
		c := t.Checkout
		if c == nil {
			continue
		}
		if dir, ok := cloned[*c]; ok {
			out[t.Name] = dir
			continue
		}
		var token string
		if c.TokenEnv != "" {
			if token = g.Getenv(c.TokenEnv); token == "" {
				done()
				return nil, nil, fmt.Errorf("test %s checks out %s with the token in %s, which is not set", t.Name, c.Repository, c.TokenEnv)
			}
		}
		tmp, err := os.MkdirTemp("", "waas-test-")
		if err != nil {
			done()
			return nil, nil, err
		}
		dirs = append(dirs, tmp)
		dir := filepath.Join(tmp, "repo"+strconv.Itoa(len(dirs)))
		if _, err := gitops.Clone(ctx, c.Repository, g.Host, c.Ref, dir, g.User, token); err != nil {
			done()
			return nil, nil, fmt.Errorf("test %s: %w", t.Name, err)
		}
		cloned[*c] = dir
		out[t.Name] = dir
	}
	return out, done, nil
}
