package deliver

import (
	"context"
	"fmt"
	"io"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/services"
	"github.com/intentd/waas/internal/sign"
	"github.com/intentd/waas/internal/tests"
)

// reuseBuilt takes the image in the registry at img's tag, when there is one:
// an earlier attempt of this delivery built and pushed it, or this is a
// rerun of an old delivery, a rollback. Its tests and scan passed before it
// was pushed, so it isn't built again; build.policy can ask for its post_build
// tests and its scan to run again, since the rules may have changed since.
// It sets img's digest. With signing on, an image whose signature doesn't
// verify is signed now, and its SBOM attested; one that verifies is left as it
// is. Without signing, the tag is trusted as the registry holds it.
func reuseBuilt(ctx context.Context, r Request, d Deps, img *gitops.Image, out io.Writer) (reused, signed bool, findings policy.Findings, err error) {
	held, err := d.Registry.Exists(ctx, img.Ref())
	if err != nil {
		return false, false, nil, fmt.Errorf("asking the registry for %s: %w", img.Ref(), err)
	}
	if !held {
		return false, false, nil, nil
	}
	if img.Digest, err = d.Registry.Digest(ctx, img.Ref()); err != nil {
		return false, false, nil, fmt.Errorf("asking the registry for %s: %w", img.Ref(), err)
	}
	fmt.Fprintf(out, "✅ %s is in the registry already: not built again\n", img.Ref())
	ref, err := sign.ByDigest(img.Ref(), img.Digest)
	if err != nil {
		return false, false, nil, err
	}
	if r.Retest {
		if post := tests.Of(r.Tests, services.PostBuild); len(post) > 0 {
			if err := d.Tests.Check(ctx, r.Tests); err != nil {
				return false, false, nil, err
			}
			if err := d.Builder.Pull(ctx, ref, img.Ref(), out); err != nil {
				return false, false, nil, fmt.Errorf("%s not delivered: pulling it for its tests: %w", img.Ref(), err)
			}
			if err := d.Tests.Run(ctx, post, services.PostBuild, img.Ref()); err != nil {
				return false, false, nil, fmt.Errorf("%s not delivered: %w", img.Ref(), err)
			}
		}
	}
	if r.Rescan && r.Scan != nil {
		if findings, err = scanImage(ctx, r.Scan, ref, d, out); err != nil {
			return false, false, findings, fmt.Errorf("%s not delivered: %w", img.Ref(), err)
		}
	}
	if off(d.Signer) {
		return true, false, findings, nil
	}
	if !off(d.Verifier) && d.Verifier.Verify(ctx, ref) == nil {
		fmt.Fprintln(out, "✅ Signed already")
		return true, true, findings, nil
	}
	if err := signImage(ctx, d, ref, out); err != nil {
		return false, false, findings, err
	}
	return true, true, findings, nil
}
