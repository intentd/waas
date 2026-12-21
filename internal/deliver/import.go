package deliver

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/services"
	"github.com/intentd/waas/internal/sign"
	"github.com/intentd/waas/internal/tests"
)

// Import is an imported service's image: what its Dockerfile's one FROM
// names.
type Import struct {
	Given policy.Given
	// Verifier, set, checks the image's own signature before it's imported;
	// nil, it's taken as checked already.
	Verifier sign.Verifier
}

// ImportFrom is the import dockerfile, a Dockerfile of one FROM, names, its
// ARGs filled from args; v, set, checks its signature.
func ImportFrom(dockerfile string, args [][2]string, v *services.Verify) (*Import, error) {
	content, err := os.ReadFile(dockerfile)
	if err != nil {
		return nil, err
	}
	g, err := policy.ImageOnly(content, args)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dockerfile, err)
	}
	return &Import{Given: g, Verifier: VerifierOf(v)}, nil
}

// VerifierOf is the verifier v asks for; nil when v is nil.
func VerifierOf(v *services.Verify) sign.Verifier {
	switch {
	case v == nil:
		return nil
	case v.Keyless:
		return sign.Keyless{Identity: v.Identity, Issuer: v.Issuer}
	}
	return sign.Key{Ref: v.Key}
}

// importImage delivers r.Import's image as it is: by digest, its signature
// checked when asked, its post_build tests and the policy's scan run on it,
// then copied to img, signed and written. A failure before the copy copies
// nothing. The tests get the image as the Dockerfile names it, name:tag,
// pulled by digest and tagged so in the local Docker: what a test gives a
// chart is a repository and a tag, and the tag is the digest's.
func importImage(ctx context.Context, e services.Entry, r Request, d Deps, file string, doc *gitops.Doc, p gitops.Paths, img gitops.Image, res Result, plan *services.Plan, out io.Writer) (Result, error) {
	src, digest, findings, err := checkImport(ctx, r, d, out)
	res.Findings = findings
	if err != nil {
		return res, err
	}
	if err := d.Registry.Copy(ctx, src, img.Ref()); err != nil {
		return res, fmt.Errorf("importing %s: %w", src, err)
	}
	fmt.Fprintf(out, "✅ Imported %s as %s\n", src, img.Ref())
	img.Digest = digest
	res.How = "imported"
	if !off(d.Signer) {
		ref, err := sign.ByDigest(img.Ref(), digest)
		if err != nil {
			return res, err
		}
		if err := signImage(ctx, d, ref, out); err != nil {
			return res, err
		}
		res.How = "imported and signed"
	}
	res.Image, res.Shown = img, img.Shown(p)
	res.Outcome = Imported
	return res, land(ctx, e, r, d, file, doc, p, img, &res, plan)
}

// checkImport is everything an import must pass before it is copied: its
// signature, its post_build tests and the scan. src is the image by digest.
func checkImport(ctx context.Context, r Request, d Deps, out io.Writer) (src, digest string, findings policy.Findings, err error) {
	g := r.Import.Given
	digest = g.Digest
	if digest == "" {
		var err error
		if digest, err = d.Registry.Digest(ctx, g.Image); err != nil {
			return src, digest, findings, fmt.Errorf("importing %s: %w", g.Image, err)
		}
	}
	src, err = sign.ByDigest(g.Image, digest)
	if err != nil {
		return src, digest, findings, err
	}
	if v := r.Import.Verifier; v != nil {
		if err := v.Verify(ctx, src); err != nil {
			return src, digest, findings, fmt.Errorf("%s not imported: its signature: %w", src, err)
		}
		fmt.Fprintln(out, "✅ Verified", src)
	}
	if post := tests.Of(r.Tests, services.PostBuild); len(post) > 0 {
		under := src
		if g.Tag != "" {
			under = g.Name + ":" + g.Tag
			if err := d.Builder.Pull(ctx, src, under, out); err != nil {
				return src, digest, findings, fmt.Errorf("%s not imported: pulling it for its tests: %w", src, err)
			}
		}
		if err := d.Tests.Run(ctx, post, services.PostBuild, under); err != nil {
			return src, digest, findings, fmt.Errorf("%s not imported: %w", src, err)
		}
	}
	if r.Scan != nil {
		if findings, err = scanImage(ctx, r.Scan, src, d, out); err != nil {
			return src, digest, findings, fmt.Errorf("%s not imported: %w", src, err)
		}
	}
	return src, digest, findings, nil
}
