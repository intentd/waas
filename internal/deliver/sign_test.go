package deliver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/gitops"
)

// sbomer gives each image an SBOM naming it, or fails.
type sbomer struct{ err error }

func (s sbomer) SBOM(_ context.Context, image string) ([]byte, error) {
	return []byte(`{"bomFormat":"CycloneDX","image":"` + image + `"}`), s.err
}

// A signed image carries its SBOM, attested after the signature, whether
// built or promoted.
func TestSignImage_AttestsSBOM(t *testing.T) {
	ref := reg + "/api-production@" + digest
	attest := "attest " + ref + ` {"bomFormat":"CycloneDX","image":"` + ref + `"}`

	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	d.Signer, d.SBOM = signer{f}, sbomer{}
	if _, err := Run(context.Background(), nil, r, d, nil, nil); err != nil {
		t.Fatal(err)
	}
	if log := strings.Join(f.log, "\n"); !strings.Contains(log, "sign "+ref+"\n"+attest+"\ncommit ") {
		t.Errorf("built:\n%s", log)
	}

	r, d, f = setup(t, "build-5-sha-bbbbbbb")
	r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
	r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
	d.Signer, d.Verifier, d.SBOM = signer{f}, signer{f}, sbomer{}
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil || res.Outcome != Promoted {
		t.Fatalf("%v, %+v", err, res)
	}
	if log := strings.Join(f.log, "\n"); !strings.Contains(log, "sign "+ref+"\n"+attest+"\ncommit ") {
		t.Errorf("promoted:\n%s", log)
	}

	// Unsigned, nothing is attested.
	r, d, f = setup(t, "x")
	d.SBOM = sbomer{}
	if _, err := Run(context.Background(), nil, r, d, nil, nil); err != nil || strings.Contains(strings.Join(f.log, "\n"), "attest") {
		t.Errorf("unsigned: %v, %v", err, f.log)
	}
}

// Without its SBOM the image isn't delivered: the values aren't written.
func TestSignImage_SBOMFailures(t *testing.T) {
	for name, set := range map[string]func(*fakes, *Deps){
		"no SBOM":       func(f *fakes, d *Deps) { d.SBOM = sbomer{err: errors.New("trivy: unauthorized")} },
		"attest failed": func(f *fakes, d *Deps) { d.SBOM = sbomer{}; f.attestErr = errors.New("kms down") },
	} {
		r, d, f := setup(t, "x")
		d.Signer = signer{f}
		set(f, &d)
		_, err := Run(context.Background(), nil, r, d, nil, nil)
		if err == nil || strings.Contains(strings.Join(f.log, "\n"), "commit ") {
			t.Errorf("%s: %v, did %v", name, err, f.log)
		}
	}
}
