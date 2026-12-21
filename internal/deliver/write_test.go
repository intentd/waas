package deliver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
)

// unwrittenRun is r with NoWrite, and d without the GitOps repository: a
// delivery that touches it panics.
func unwrittenRun(r Request, d Deps) (Request, Deps) {
	r.NoWrite, r.Target = true, gitops.Target{}
	d.GitOpsDir, d.Git = "", nil
	return r, d
}

// A build that writes nothing ends once the image is pushed and signed.
func TestRun_NoWriteBuilds(t *testing.T) {
	r, d, f := setup(t, "x")
	r, d = unwrittenRun(r, d)
	d.Signer = signer{f}
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref := reg + "/api-production:" + tag
	want := []string{
		"project nx",
		"image " + ref + " load=no NX_PROJECT=other",
		"sign " + reg + "/api-production@" + digest,
	}
	if strings.Join(f.log, "\n") != strings.Join(want, "\n") {
		t.Errorf("did:\n%s\nwant:\n%s", strings.Join(f.log, "\n"), strings.Join(want, "\n"))
	}
	if res.Outcome != Built || res.File != "" || res.Shown != ref+"@"+digest {
		t.Errorf("result %+v", res)
	}
	if strings.Join(f.checked, ",") != reg+"/api-production" {
		t.Errorf("preflight checked %v", f.checked)
	}
}

// An import that writes nothing is copied and signed; a re-run finds it in
// the registry, and does nothing.
func TestRun_NoWriteImports(t *testing.T) {
	r, d, f := setup(t, "x")
	r, d = unwrittenRun(r, d)
	importing(&r, f)
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Imported || len(f.log) != 1 || !strings.HasPrefix(f.log[0], "copy ") {
		t.Errorf("result %+v, did %v", res, f.log)
	}
	f.log = nil
	res, err = Run(context.Background(), nil, r, d, nil, nil)
	if err != nil || res.Outcome != Unchanged || res.How != "unchanged, the registry holds it already" || len(f.log) != 0 {
		t.Errorf("re-run: %v, %+v, did %v", err, res, f.log)
	}
}

// With signing on, an image pushed but never signed, by a run that failed
// there, is delivered again.
func TestRun_NoWriteUnsigned(t *testing.T) {
	r, d, f := setup(t, "x")
	r, d = unwrittenRun(r, d)
	importing(&r, f)
	f.images[reg+"/api-production:26.1.2"] = digest
	d.Signer, d.Verifier = signer{f}, signer{f}
	f.verifyErr = errors.New("no signature")
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil || res.Outcome != Imported || !strings.Contains(strings.Join(f.log, "\n"), "sign "+reg+"/api-production@"+digest) {
		t.Errorf("%v, %+v, did %v", err, res, f.log)
	}
	f.log, f.verifyErr = nil, nil
	f.images[reg+"/api-production:26.1.2"] = digest // the fake's copy knows no digest
	if res, err := Run(context.Background(), nil, r, d, nil, nil); err != nil || res.Outcome != Unchanged {
		t.Errorf("signed: %v, %+v, did %v", err, res, f.log)
	}
}

func TestRun_NoWriteRefusesPromotion(t *testing.T) {
	r, d, _ := setup(t, "x")
	r, d = unwrittenRun(r, d)
	r.Promote = &Source{Service: "api-staging", Environment: "staging"}
	if _, err := Run(context.Background(), nil, r, d, nil, nil); err == nil || !strings.Contains(err.Error(), "promotes from nowhere") {
		t.Errorf("err: %v", err)
	}
	if _, err := Preview(context.Background(), r, d); err == nil {
		t.Error("a preview promoted what writes nothing")
	}
}

// A plan of services that write nothing doesn't ask the GitOps repository
// whether it takes pushes, and decides from the registry.
func TestPlanOnline_NoWrite(t *testing.T) {
	_, d, f := setup(t, "x")
	f.canPush = errors.New("never asked")
	f.images[reg+"/ui-production:"+tag] = digest // ui was delivered already
	file := filepath.Join(t.TempDir(), "services.yaml")
	doc := `
metadata:
  environments: [{ name: staging, branch: dev, domain: staging }, { name: production, branch: main, domain: production }]
services:
  - { name: ui, write: false }
  - { name: worker, write: false }
`
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := services.PlanPush(services.Request{File: file, Monorepo: true}, "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := PlanOnline(context.Background(), p, Online{Registry: reg, Tag: tag, Commit: commit, Deps: d}); err != nil {
		t.Fatal(err)
	}
	ui, worker := p.Services[0].Change(), p.Services[1].Change()
	if ui.Action != services.Unchanged || ui.Current != reg+"/ui-production:"+tag {
		t.Errorf("ui: %+v", ui)
	}
	if worker.Action != services.Build || worker.Current != "" || worker.Next != reg+"/worker-production:"+tag {
		t.Errorf("worker: %+v", worker)
	}
}
