// Package deliver delivers one service, start to finish, in this order:
//
//  0. the plan: with an online plan's decision (Planned), the delivery first
//     decides again, only reading, and stops when it differs: the plan is
//     stale, and is made again rather than guessed past;
//  1. promote: the image the environment before runs, when it was built
//     from the code being delivered (verified, copied, signed, written);
//  2. confirm: the values already hold this run's image, so a re-run
//     stops here; or, for a service with Paths, an image built from them
//     as they are at the commit delivered;
//  3. preflight: the registry takes the image and the GitOps repository
//     the tag, before anything is built, unless the plan checked it;
//  4. the pre_build tests, then the project build;
//  5. the image build, its post_build tests, then the push;
//  6. sign it, then write it to the GitOps repository: pushed to its branch,
//     or, for a PullRequest, to a branch of its own, waas/<environment>/
//     <service>, and proposed from there.
//
// A service that writes nothing (NoWrite) has no GitOps step: it promotes
// from nowhere, it is unchanged when the registry holds its image already,
// and it ends once the image is pushed and signed.
//
// An imported service (Import) builds nothing: after the preflight, its
// image is verified when asked, tested and scanned, then copied, signed and
// written (importImage).
//
// Every outside system is an interface in Deps, so the tests run each path
// on fakes. A promotion that can't complete builds instead, as it did
// before; any other failure is the delivery's.
package deliver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/intentd/waas/internal/build"
	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/promote"
	"github.com/intentd/waas/internal/registry"
	"github.com/intentd/waas/internal/scan"
	"github.com/intentd/waas/internal/services"
	"github.com/intentd/waas/internal/sign"
	"github.com/intentd/waas/internal/source"
	"github.com/intentd/waas/internal/tests"
)

// Outcome is how a delivery ended.
type Outcome string

// Recorded says a delivery that ended so is recorded: one that changed
// something or failed, not one that found the image there already.
func (o Outcome) Recorded() bool { return o != Unchanged }

const (
	// Unchanged: the values held this run's image already; for NoWrite, the
	// registry did.
	Unchanged Outcome = "unchanged"
	// Promoted: the source environment's image was promoted.
	Promoted Outcome = "promoted"
	// Built: the image was built, pushed and written (unless NoWrite).
	Built Outcome = "built"
	// Imported: the image the Dockerfile names was imported and written
	// (unless NoWrite).
	Imported Outcome = "imported"
	// Proposed: the image was built, promoted or imported (Result.How
	// says which) and its write proposed in a pull request, not pushed.
	Proposed Outcome = "proposed"
)

// Request is what to deliver.
type Request struct {
	// Service is the service's values key, such as api-staging.
	Service     string
	Environment string
	// Target is where its image is written in the GitOps repository.
	Target gitops.Target
	// NoWrite writes the image nowhere: no Target, no GitOps repository,
	// and no Promote.
	NoWrite bool
	// Reuse takes the image already in the registry at the tag, from an earlier
	// attempt that pushed it and didn't finish, instead of building it again.
	Reuse bool
	// Rescan and Retest run the image scan and the post_build tests on an
	// image it takes, as a build would have before pushing it.
	Rescan, Retest bool
	// Needs are the effective delivery dependencies from the plan.
	Needs *Needs
	// Repository is its image without a tag, registry/name.
	Repository string
	// Tag is this run's image tag.
	Tag string
	// Commit is the commit delivered.
	Commit string
	// Paths are the files the image is built from (build.paths): a built
	// image whose commit differs from Commit in none of them is kept, and
	// promotion compares only them. None: every run builds, and promotion
	// compares the whole repository.
	Paths []string
	// Promote, set, is the environment whose image may be promoted.
	Promote *Source
	// Tests are the service's tests, every phase.
	Tests []services.Test
	// Project is the project build; the zero Project builds nothing.
	Project build.Project
	// Image is the image build: its Dockerfile, target, the build
	// arguments the caller adds (over the project's) and secrets.
	Image build.Image
	// GitRef is the GitOps branch; Attempts how often a push is tried.
	GitRef   string
	Attempts int
	// Preflighted says the plan checked the pushes already (an online
	// plan's "preflight"): the preflight is skipped.
	Preflighted bool
	// Planned, set, is what an online plan decided for the service: the
	// deliver does that, or fails when the plan is stale.
	Planned *services.Change
	// Scan, set, is how the policy's image_scan scans a built image before
	// it is pushed, or an imported one before it is copied.
	Scan *policy.Scan
	// Import, set, imports the image it names instead of building: Tag is
	// the image's own.
	Import *Import
	// PullRequest, set, proposes the write as a pull request into GitRef
	// on GitOpsRepository (owner/name) instead of pushing it there; its
	// placeholders are filled once the values file is known.
	PullRequest      *services.PullRequest
	GitOpsRepository string
	// RunURL is the run's page, for a pull request's body too long to hold
	// the whole summary.
	RunURL string
}

// Source is the environment an image is promoted from.
type Source struct {
	Service     string
	Environment string
	Target      gitops.Target
	// Repository is its image without a tag, when its values don't say.
	Repository string
	// MaxAge is the maximum age of the image that may be promoted;
	// zero means no maximum.
	MaxAge time.Duration
}

// Git is the GitOps checkout's git.
type Git interface {
	Commit(ctx context.Context, file, message string) (changed bool, err error)
	Push(ctx context.Context, ref string, attempts int) error
	Pull(ctx context.Context, ref string) error
	// PushBranch pushes to branch on origin, over what it held: a branch
	// of the delivery's own.
	PushBranch(ctx context.Context, branch string) error
	// ReadBranch is file as branch on origin holds it; ok false when it
	// holds no such file, or there is no such branch.
	ReadBranch(ctx context.Context, branch, file string) (raw []byte, ok bool, err error)
	CanPush(ctx context.Context) error
}

var (
	_ Git     = gitops.Git{}
	_ Builder = build.Docker{}
)

// Builder builds the project and the image.
type Builder interface {
	Project(ctx context.Context, p build.Project, out io.Writer) error
	// Image builds img, and pushes it unless img.Load.
	Image(ctx context.Context, img build.Image, out io.Writer) error
	Push(ctx context.Context, img build.Image, out io.Writer) error
	// Pull pulls ref into the local Docker and tags it as.
	Pull(ctx context.Context, ref, as string, out io.Writer) error
}

// Scanner scans an image, as the local Docker holds it, for known
// vulnerabilities.
type Scanner interface {
	Scan(ctx context.Context, image string, o scan.Options) ([]policy.Vulnerability, error)
}

var _ Scanner = scan.Trivy{}

// SBOMer reads a pushed image's SBOM, CycloneDX JSON.
type SBOMer interface {
	SBOM(ctx context.Context, image string) ([]byte, error)
}

var _ SBOMer = scan.Trivy{}

// Tester runs the service's tests.
type Tester interface {
	// Check clones the repositories the tests check out and checks every
	// path the tests name, before any runs.
	Check(ctx context.Context, all []services.Test) error
	// Run runs one phase's tests; image is the built image, or "".
	Run(ctx context.Context, phase []services.Test, p services.Phase, image string) error
}

// Deps are the systems a delivery uses.
type Deps struct {
	// GitOpsDir is the GitOps checkout; Git its git.
	GitOpsDir string
	Git       Git
	Registry  registry.Registry
	// Compare compares commits, for promotion.
	Compare  source.Compare
	Signer   sign.Signer
	Verifier sign.Verifier
	Builder  Builder
	Tests    Tester
	// Scanner scans a built image when the request asks.
	Scanner Scanner
	// SBOM, with a Signer, attests each signed image's SBOM; nil, none.
	SBOM SBOMer
	// Proposer opens a request's PullRequest.
	Proposer source.Proposer
	// Out gets the log.
	Out io.Writer
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Result is how a delivery went.
type Result struct {
	Outcome Outcome
	// Image is what the values hold now; Shown it as the target writes it.
	Image gitops.Image
	Shown string
	// File is the values file, in the GitOps repository; "" for NoWrite.
	File string
	// How is how the image got there: built, built and signed, promoted
	// from staging, or unchanged.
	How string
	// Reason is why a promotion didn't happen, when one was asked.
	Reason   string
	Duration time.Duration
	// Findings are the policy's, of the delivery: its image scan's.
	Findings policy.Findings
	// PullRequest is the page of the pull request the write was proposed
	// in; "" when it was pushed, or nothing was written.
	PullRequest string
}

// Run delivers r. The Result says how far it got, failing too.
func Run(ctx context.Context, e services.Entry, r Request, d Deps, plan *services.Plan) (res Result, err error) {
	now := d.Now
	if now == nil {
		now = time.Now
	}
	out := d.Out
	if out == nil {
		out = io.Discard
	}
	start := now()
	defer func() { res.Duration = now().Sub(start) }()

	if err := r.checkNoWrite(); err != nil {
		return res, err
	}
	if r.PullRequest != nil && (d.Proposer == nil || r.GitOpsRepository == "") {
		return res, fmt.Errorf("%s is proposed as a pull request: it needs the GitOps repository's forge", r.Service)
	}
	p, file, doc := unwritten, "", (*gitops.Doc)(nil)
	if !r.NoWrite {
		p, file, doc, err = gitops.Open(d.GitOpsDir, r.Target)
		res.File = file
		if err != nil {
			return res, err
		}
	}
	img := gitops.Image{Tag: r.Tag, Repository: r.Repository}
	res.Image, res.Shown = img, img.Shown(p)

	if r.Planned != nil {
		if err := followsPlan(ctx, r, d); err != nil {
			return res, err
		}
		fmt.Fprintln(out, "✅ Plan:", r.Planned)
	}

	if r.PullRequest != nil {
		held, u, err := proposedAlready(ctx, r, d, file, p, img)
		if err != nil {
			return res, err
		}
		if held != nil {
			res.Outcome, res.How, res.PullRequest = Unchanged, "unchanged, proposed already", u
			res.Image, res.Shown = *held, held.Shown(p)
			fmt.Fprintf(out, "✅ %s is proposed already: %s\n", res.Shown, u)
			return res, nil
		}
	}

	if r.Promote != nil {
		promoted, reason, err := promoteFrom(ctx, r, d, doc, p, out)
		if err != nil {
			return res, err
		}
		if promoted != nil {
			res.Image, res.Shown = *promoted, promoted.Shown(p)
			if promoted.Digest == "" { // the values hold it already
				res.Outcome, res.How = Unchanged, "unchanged, the tag is already set"
				fmt.Fprintf(out, "✅ %s already holds %s\n", file, res.Shown)
				return res, nil
			}
			res.Outcome, res.How = Promoted, "promoted from "+r.Promote.Environment
			if !off(d.Signer) {
				res.How += " and signed"
			}
			return res, land(ctx, e, r, d, file, doc, p, *promoted, &res, plan)
		}
		res.Reason = reason
		fmt.Fprintln(out, "ℹ️", reason)
	}

	if built, reason := builtAlready(ctx, r, d, doc, p); built != nil {
		res.Outcome, res.How = Unchanged, "unchanged, its paths haven't changed"
		res.Image, res.Shown = *built, built.Shown(p)
		fmt.Fprintln(out, "✅", reason)
		return res, nil
	}

	same, err := holds(ctx, r, d, file, doc, p, img)
	if err != nil {
		return res, err
	}
	if same {
		res.Outcome, res.How = Unchanged, "unchanged, the tag is already set"
		where := file
		if r.NoWrite {
			res.How, where = "unchanged, the registry holds it already", "The registry"
		}
		fmt.Fprintf(out, "✅ %s already holds %s\n", where, res.Shown)
		return res, nil
	}

	switch {
	case r.Preflighted:
		fmt.Fprintln(out, "✅ Preflight: checked by the plan")
	case r.NoWrite:
		if err := d.Registry.CheckPush(ctx, r.Repository); err != nil {
			return res, fmt.Errorf("preflight: %w", err)
		}
		fmt.Fprintln(out, "✅ Preflight: the registry takes pushes")
	default:
		if err := errors.Join(d.Registry.CheckPush(ctx, r.Repository), d.Git.CanPush(ctx)); err != nil {
			return res, fmt.Errorf("preflight: %w", err)
		}
		fmt.Fprintln(out, "✅ Preflight: the registry and the GitOps repository take pushes")
	}

	if r.Reuse && r.Import == nil && !r.NoWrite {
		reused, signed, findings, err := reuseBuilt(ctx, r, d, &img, out)
		res.Findings = findings
		if err != nil {
			return res, err
		}
		if reused {
			res.How = "reused, built by an earlier attempt"
			var again []string
			if r.Retest {
				again = append(again, "retested")
			}
			if r.Rescan && r.Scan != nil {
				again = append(again, "rescanned")
			}
			if signed {
				again = append(again, "signed")
			}
			if n := len(again); n > 1 {
				res.How += ", " + strings.Join(again[:n-1], ", ") + " and " + again[n-1]
			} else if n == 1 {
				res.How += " and " + again[0]
			}
			res.Image, res.Shown = img, img.Shown(p)
			res.Outcome = Built
			return res, land(ctx, e, r, d, file, doc, p, img, &res, plan)
		}
	}

	if err := d.Tests.Check(ctx, r.Tests); err != nil {
		return res, err
	}
	if r.Import != nil {
		return importImage(ctx, e, r, d, file, doc, p, img, res, plan, out)
	}
	im := r.Image
	im.Ref = img.Ref()
	// Tests and the scan need the image local before it is pushed.
	im.Load = len(tests.Of(r.Tests, services.PostBuild)) > 0 || r.Scan != nil
	if res.Findings, err = buildImage(ctx, r, d, im, out); err != nil {
		return res, err
	}
	if im.Load {
		if err := d.Builder.Push(ctx, im, out); err != nil {
			return res, err
		}
	}
	fmt.Fprintln(out, "✅ Built and pushed", im.Ref)

	res.How = "built"
	if img.Digest, err = d.Registry.Digest(ctx, im.Ref); err != nil {
		return res, err
	}
	if !off(d.Signer) {
		ref, err := sign.ByDigest(im.Ref, img.Digest)
		if err != nil {
			return res, err
		}
		if err := signImage(ctx, d, ref, out); err != nil {
			return res, err
		}
		res.How = "built and signed"
	}
	res.Image, res.Shown = img, img.Shown(p)
	res.Outcome = Built
	return res, land(ctx, e, r, d, file, doc, p, img, &res, plan)
}

// followsPlan says whether r's delivery still does what the plan decided:
// decided again, only reading, the action and the images match. Else the
// plan is stale: the values or the environment before changed since.
func followsPlan(ctx context.Context, r Request, d Deps) error {
	now, err := Preview(ctx, r, d)
	if err != nil {
		return err
	}
	planned := *r.Planned
	if now.Action == planned.Action && now.Current == planned.Current && now.Next == planned.Next {
		return nil
	}
	return fmt.Errorf("the plan is stale for %s: it planned %s, and now it would %s: plan again", r.Service, planned, now.Change)
}

// promoteFrom is the image promoted from r.Promote, or nil with the reason
// it builds instead; without a digest, the values (doc, at p) hold it
// already and nothing was done. Nothing here fails the delivery: what can't
// be promoted is built.
func promoteFrom(ctx context.Context, r Request, d Deps, doc *gitops.Doc, p gitops.Paths, out io.Writer) (*gitops.Image, string, error) {
	from, reason := promotable(ctx, r, d)
	if from == nil {
		return nil, reason, nil
	}
	fmt.Fprintln(out, "ℹ️", reason)
	to := gitops.Image{Tag: from.Tag, Repository: r.Repository}
	if same, err := gitops.Holds(doc, p, to); err == nil && same {
		return &to, "", nil
	}
	srcRef := from.Repository + ":" + from.Tag
	digest, err := d.Registry.Digest(ctx, srcRef)
	if err != nil {
		return nil, fmt.Sprintf("not promoting %s: %v: %s", srcRef, err, r.instead()), nil
	}
	if !off(d.Verifier) {
		ref, err := sign.ByDigest(srcRef, digest)
		if err == nil {
			err = d.Verifier.Verify(ctx, ref)
		}
		if err != nil {
			return nil, fmt.Sprintf("not promoting %s: no valid signature (%v): %s it again, signed", srcRef, err, r.instead()), nil
		}
	}
	to.Digest = digest
	if err := d.Registry.Copy(ctx, srcRef, to.Ref()); err != nil {
		return nil, fmt.Sprintf("not promoting: copying %s: %v: %s", srcRef, err, r.instead()), nil
	}
	fmt.Fprintf(out, "✅ Copied %s to %s\n", srcRef, to.Ref())
	if !off(d.Signer) {
		ref, _ := sign.ByDigest(to.Ref(), digest)
		if err := signImage(ctx, d, ref, out); err != nil {
			return nil, fmt.Sprintf("not promoting: %v: %s", err, r.instead()), nil
		}
	}
	return &to, "", nil
}

// promotable is the image r.Promote's environment runs when it was built
// from r.Commit, with why; else nil, with why not. It reads the source
// values, commits, and (when configured) image creation time.
func promotable(ctx context.Context, r Request, d Deps) (*gitops.Image, string) {
	src := r.Promote
	sp, file, sdoc, err := gitops.Open(d.GitOpsDir, src.Target)
	if err != nil {
		return nil, fmt.Sprintf("not promoting from %s: %v: %s", src.Environment, err, r.instead())
	}
	from, err := gitops.Read(sdoc, sp)
	if err != nil {
		return nil, fmt.Sprintf("not promoting: %s: %v: %s", file, err, r.instead())
	}
	if from.Repository == "" {
		from.Repository = src.Repository
	}
	if r.Import != nil {
		if from.Tag != r.Tag {
			return nil, fmt.Sprintf("%s runs %s, not %s: importing", src.Environment, from.Tag, r.Tag)
		}
		return &from, fmt.Sprintf("%s runs %s already: promoting", src.Environment, from.Tag)
	}

	dec := promote.Decide(ctx, from.Repository, from.Tag, r.Commit, r.Paths, d.Compare)
	if !dec.Promote {
		return nil, dec.Reason
	}

	if reason := promotionAgeReason(ctx, d.Registry, from, src.MaxAge); reason != "" {
		return nil, fmt.Sprintf("%s: %s", reason, r.instead())
	}
	return &from, dec.Reason
}

// promotionAgeReason reports why the source image cannot be promoted due to
// its age, or returns an empty string if the age check passes.
func promotionAgeReason(ctx context.Context, registry registry.Registry, from gitops.Image, maxAge time.Duration) string {
	if maxAge <= 0 {
		return ""
	}

	ref := from.Repository + ":" + from.Tag
	created, err := registry.ImageCreated(ctx, ref)
	if err != nil {
		return fmt.Sprintf("not promoting %s: reading image creation time: %v", ref, err)
	}

	if created.IsZero() {
		return fmt.Sprintf("not promoting %s: image creation time is unavailable", ref)
	}

	if age := time.Since(created); age > maxAge {
		return fmt.Sprintf("not promoting %s: image is too old (%s; maximum %s)", ref, age.Round(time.Second), maxAge)
	}

	return ""
}

// builtAlready is the image the values (doc, at p) hold, when r is a build
// with Paths and that image was built here from them as they are at
// r.Commit: its repository is r's, its tag names a commit, and none of the
// paths differ between the two. Else nil, and the image is built; a
// comparison that fails builds too. The reason says why it's kept.
func builtAlready(ctx context.Context, r Request, d Deps, doc *gitops.Doc, p gitops.Paths) (*gitops.Image, string) {
	if len(r.Paths) == 0 || r.Import != nil || r.NoWrite || doc == nil || d.Compare == nil {
		return nil, ""
	}
	cur, err := gitops.Read(doc, p)
	if err != nil || cur.Tag == "" || (cur.Repository != "" && cur.Repository != r.Repository) {
		return nil, ""
	}
	commit := promote.Commit(cur.Tag)
	if commit == "" {
		return nil, ""
	}
	if n, err := d.Compare.Changed(ctx, commit, r.Commit, r.Paths); err != nil || n > 0 {
		return nil, ""
	}
	img := gitops.Image{Tag: cur.Tag, Repository: r.Repository}
	return &img, fmt.Sprintf("%s was built from %s as they are at %s: unchanged", cur.Tag, strings.Join(r.Paths, ", "), short(r.Commit))
}

// short is a commit's first 7 characters.
func short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// Compares says delivering r compares commits: it promotes, or has Paths.
// Deps.Compare must be set then.
func (r Request) Compares() bool { return r.Promote != nil || len(r.Paths) > 0 }

// checkNoWrite refuses a NoWrite request that promotes: nothing of it is
// written to promote from.
func (r Request) checkNoWrite() error {
	if r.NoWrite && r.Promote != nil {
		return fmt.Errorf("%s writes nothing, so it promotes from nowhere", r.Service)
	}
	return nil
}

// instead is what a delivery that doesn't promote does: imports, or
// builds.
func (r Request) instead() string {
	if r.Import != nil {
		return "importing"
	}
	return "building"
}

// unwritten is how the image of a service that writes nothing is shown:
// its whole reference, with its digest.
var unwritten = gitops.Paths{Ref: gitops.Path{"ref"}, Digest: gitops.Path{"digest"}}

// holds says img is there already: in the values file (file, doc, at p),
// or, for NoWrite, in the registry, signed when signing is on: a run that
// pushed it and failed to sign it delivers it again.
func holds(ctx context.Context, r Request, d Deps, file string, doc *gitops.Doc, p gitops.Paths, img gitops.Image) (bool, error) {
	if r.NoWrite {
		held, err := d.Registry.Exists(ctx, img.Ref())
		if err != nil {
			return false, fmt.Errorf("asking the registry for %s: %w", img.Ref(), err)
		}
		if !held || off(d.Verifier) {
			return held, nil
		}
		digest, err := d.Registry.Digest(ctx, img.Ref())
		if err != nil {
			return false, fmt.Errorf("asking the registry for %s: %w", img.Ref(), err)
		}
		ref, err := sign.ByDigest(img.Ref(), digest)
		if err != nil {
			return false, err
		}
		return d.Verifier.Verify(ctx, ref) == nil, nil
	}
	held, err := gitops.Holds(doc, p, img)
	if err != nil {
		return false, fmt.Errorf("%s: %w", file, err)
	}
	return held, nil
}

// land writes img into the values file, then commits and pushes it, or for
// a PullRequest, proposes it (res.PullRequest); for NoWrite, nothing. res
// is the delivery so far, for the pull request's body.
func land(ctx context.Context,
	e services.Entry, r Request, d Deps, file string,
	doc *gitops.Doc, paths gitops.Paths,
	img gitops.Image, res *Result,
	plan *services.Plan,
) error {
	if r.NoWrite {
		return nil
	}
	if r.Needs.HasDeps() {
		if err := waitForNeeds(ctx, r, d); err != nil {
			return err
		}

		// The wait pulled, so what was read before it is stale.
		var err error
		paths, file, doc, err = gitops.Open(d.GitOpsDir, r.Target)
		if err != nil {
			return err
		}
	}
	if err := gitops.Write(doc, paths, img); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if err := os.WriteFile(filepath.Join(d.GitOpsDir, file), doc.Bytes(), 0o644); err != nil {
		return err
	}
	msg := fmt.Sprintf("%s: Update %s to %s", r.Environment, r.Service, img.Tag)
	changed, err := d.Git.Commit(ctx, file, msg)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	if plan != nil {
		if err := RecheckTime(plan, e, time.Now()); err != nil {
			return err
		}
	}
	if r.PullRequest != nil {
		return propose(ctx, r, d, file, img, res)
	}
	if err := d.Git.Push(ctx, r.GitRef, r.Attempts); err != nil {
		return fmt.Errorf("writing %s to %s: %w", img.Tag, file, err)
	}
	return nil
}

// proposedAlready is the image an open pull request of the delivery's own
// branch proposes already, with its page: this run's (img), the one it
// would promote, or, for a build with Paths, one built from them as they
// are at r.Commit. nil when the branch holds none of them, or no pull
// request from it is open (merged or closed: this run proposes again).
func proposedAlready(ctx context.Context, r Request, d Deps, file string, p gitops.Paths, img gitops.Image) (*gitops.Image, string, error) {
	raw, ok, err := d.Git.ReadBranch(ctx, r.branch(), file)
	if err != nil || !ok {
		return nil, "", err
	}
	doc, err := gitops.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("%s on %s: %w", file, r.branch(), err)
	}
	candidates := []gitops.Image{img}
	if r.Promote != nil {
		if from, _ := promotable(ctx, r, d); from != nil {
			candidates = append(candidates, gitops.Image{Tag: from.Tag, Repository: r.Repository})
		}
	}
	if built, _ := builtAlready(ctx, r, d, doc, p); built != nil {
		candidates = append(candidates, *built)
	}
	for _, c := range candidates {
		if held, err := gitops.Holds(doc, p, c); err != nil || !held {
			continue
		}
		u, err := d.Proposer.Find(ctx, source.PullRequest{Repository: r.GitOpsRepository, Head: r.branch(), Base: r.GitRef})
		if err != nil || u == "" {
			return nil, "", err
		}
		return &c, u, nil
	}
	return nil, "", nil
}

// branch is the delivery's own branch, which its pull request is from:
// waas/<environment>/<service>.
func (r Request) branch() string { return "waas/" + r.Environment + "/" + r.Service }

// propose pushes the write to the delivery's own branch and proposes it
// into r.GitRef: a pull request opened, or the one open from that branch
// updated.
func propose(ctx context.Context, r Request, d Deps, file string, img gitops.Image, res *Result) error {
	branch := r.branch()
	if err := d.Git.PushBranch(ctx, branch); err != nil {
		return fmt.Errorf("writing %s to %s: %w", img.Tag, branch, err)
	}
	pr := r.PullRequest.Fill(App(file), r.Environment, r.Service, img.Tag)
	body := PullRequestBody(pr.Description, Row{Service: r.Service, Environment: r.Environment, Image: res.Shown,
		Commit: r.Commit, Result: res.How, File: file}, res.Findings, r.RunURL)
	u, err := d.Proposer.Propose(ctx, source.PullRequest{Repository: r.GitOpsRepository, Head: branch, Base: r.GitRef,
		Title: pr.Title, Body: body})
	if err != nil {
		return fmt.Errorf("proposing %s in %s: %w", img.Tag, file, err)
	}
	res.Outcome, res.PullRequest = Proposed, u
	fmt.Fprintf(d.out(), "✅ Proposed %s: %s\n", img.Tag, u)
	return nil
}

// App is the values file's name without its extension, as {app} names it:
// backend for environment/staging/backend.yaml.
func App(file string) string {
	return strings.TrimSuffix(strings.TrimSuffix(filepath.Base(file), ".yaml"), ".yml")
}

// out is where d logs: Out, else nowhere.
func (d Deps) out() io.Writer {
	if d.Out == nil {
		return io.Discard
	}
	return d.Out
}

// off reports whether s signs or verifies nothing: nil or sign.None.
func off(s any) bool {
	if s == nil {
		return true
	}
	_, none := s.(sign.None)
	return none
}
