package deliver

import (
	"fmt"

	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/source"
)

// ProposerFor is the GitOps repository's path on its forge (repo, on host),
// and what opens and finds its pull requests there, signed in with token,
// the token that pushes: plan and deliver both ask it.
func ProposerFor(c ci.Context, repo, host, token string) (string, source.Proposer, error) {
	slug, onHost, ok := gitops.Slug(repo, host)
	if !ok {
		return "", nil, fmt.Errorf("gitops.repo %q is not a repository on a forge", repo)
	}
	f, err := ci.ForgeFor(c, onHost)
	if err != nil {
		return "", nil, err
	}
	p, err := source.New(f.Name, f.API, token)
	return slug, p, err
}
