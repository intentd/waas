package deliver

import (
	"testing"

	"github.com/intentd/waas/internal/ci"
)

// The GitOps repository's forge proposes; a repository on disk has none.
func TestProposerFor(t *testing.T) {
	slug, p, err := ProposerFor(&ci.Plain{}, "acme/gitops", "github.com", "t")
	if err != nil || slug != "acme/gitops" || p == nil {
		t.Errorf("%q %v %v", slug, p, err)
	}
	if _, _, err := ProposerFor(&ci.Plain{}, "/srv/gitops.git", "github.com", "t"); err == nil {
		t.Error("a repository on disk: want an error")
	}
	if _, _, err := ProposerFor(&ci.Plain{}, "acme/gitops", "git.acme.io", "t"); err == nil {
		t.Error("a host of no known forge: want an error")
	}
}
