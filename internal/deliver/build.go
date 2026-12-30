package deliver

import (
	"context"
	"fmt"
	"io"

	"github.com/intentd/waas/internal/build"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/services"
	"github.com/intentd/waas/internal/tests"
)

// Build checks what Run would deliver for r, and publishes nothing: tests,
// build and scan, with no push, signature or write. An imported image is
// verified, tested and scanned where it is.
func Build(ctx context.Context, r Request, d Deps) (res Result, err error) {
	out := d.out()
	if err := d.Tests.Check(ctx, r.Tests); err != nil {
		return res, err
	}
	if r.Import != nil {
		var src string
		src, _, res.Findings, err = checkImport(ctx, r, d, out)
		if err == nil {
			res.Outcome, res.Shown = Built, src
		}
		return res, err
	}
	im := r.Image
	im.Ref = r.Repository + ":" + r.Tag
	im.Load = true // unloaded, a build pushes
	if res.Findings, err = buildImage(ctx, r, d, im, out); err != nil {
		return res, err
	}
	fmt.Fprintln(out, "✅ Built, not pushed:", im.Ref)
	res.Outcome, res.Shown = Built, im.Ref
	return res, nil
}

// buildImage runs pre_build tests, builds im, then, when it is loaded, runs
// post_build tests and the scan. It pushes only an image not loaded.
func buildImage(ctx context.Context, r Request, d Deps, im build.Image, out io.Writer) (policy.Findings, error) {
	if pre := tests.Of(r.Tests, services.PreBuild); len(pre) > 0 {
		if err := d.Tests.Run(ctx, pre, services.PreBuild, ""); err != nil {
			return nil, err
		}
	}
	if err := d.Builder.Project(ctx, r.Project, out); err != nil {
		return nil, err
	}
	if err := d.Builder.Image(ctx, im, out); err != nil {
		return nil, err
	}
	if !im.Load {
		return nil, nil
	}
	if post := tests.Of(r.Tests, services.PostBuild); len(post) > 0 {
		if err := d.Tests.Run(ctx, post, services.PostBuild, im.Ref); err != nil {
			return nil, fmt.Errorf("%s not pushed: %w", im.Ref, err)
		}
	}
	if r.Scan == nil {
		return nil, nil
	}
	findings, err := scanImage(ctx, r.Scan, im.Ref, d, out)
	if err != nil {
		return findings, fmt.Errorf("%s not pushed: %w", im.Ref, err)
	}
	return findings, nil
}
