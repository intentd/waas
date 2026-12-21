package deliver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/services"
)

const vendor = "quay.io/keycloak/keycloak"

// importing is r imported from vendor:26.1.2, which the registry holds.
func importing(r *Request, f *fakes) {
	r.Import = &Import{Given: policy.Given{Image: vendor + ":26.1.2", Name: vendor, Tag: "26.1.2"}}
	r.Tag = "26.1.2"
	f.images[vendor+":26.1.2"] = digest
}

func entryFor(name string) services.Entry {
	return services.Entry{
		name: "entry",
	}
}

// An import builds nothing: its tests run on the image, then it's copied by
// digest, signed and written with the vendor's tag.
func TestImport(t *testing.T) {
	r, d, f := setup(t, "x")
	importing(&r, f)
	r.Tests = []services.Test{{Name: "smoke", Run: "true", Phase: services.PostBuild}}
	d.Signer = signer{f}
	res, err := Run(context.Background(), nil, r, d, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	src := vendor + "@" + digest
	want := []string{
		"pull " + src + " as " + vendor + ":26.1.2",
		"test post_build " + vendor + ":26.1.2",
		"copy " + src + " " + reg + "/api-production:26.1.2",
		"sign " + reg + "/api-production@" + digest,
		"commit production: Update api-production to 26.1.2",
		"push main",
	}
	if strings.Join(f.log, "\n") != strings.Join(want, "\n") {
		t.Errorf("did:\n%s\nwant:\n%s", strings.Join(f.log, "\n"), strings.Join(want, "\n"))
	}
	if res.Outcome != Imported || res.How != "imported and signed" || !strings.Contains(values(t, d), "tag: 26.1.2") {
		t.Errorf("result %+v\n%s", res, values(t, d))
	}
}

// A digest the Dockerfile pins is what's imported: the tag isn't looked up.
func TestImport_PinnedDigest(t *testing.T) {
	r, d, f := setup(t, "x")
	importing(&r, f)
	delete(f.images, vendor+":26.1.2")
	r.Import.Given.Digest = digest
	if _, err := Run(context.Background(), nil, r, d, nil, nil); err != nil || !strings.Contains(strings.Join(f.log, "\n"), "copy "+vendor+"@"+digest) {
		t.Errorf("%v, did %v", err, f.log)
	}
}

// A signature that doesn't verify, a failed test or a denied scan imports
// nothing.
func TestImport_Refused(t *testing.T) {
	for name, set := range map[string]func(*Request, *Deps, *fakes){
		"signature": func(r *Request, _ *Deps, f *fakes) {
			r.Import.Verifier = signer{f}
			f.verifyErr = errors.New("no signatures")
		},
		"test": func(r *Request, _ *Deps, f *fakes) {
			r.Tests = []services.Test{{Name: "smoke", Run: "false", Phase: services.PostBuild}}
			f.testErr = errors.New("smoke failed")
		},
		"scan": func(r *Request, d *Deps, f *fakes) {
			r.Scan = &policy.Scan{Service: "api", OnViolation: policy.Deny, Severity: policy.DefaultSeverity}
			var ignore, held string
			d.Scanner = scanner{f: f, found: []policy.Vulnerability{{ID: "CVE-1", Package: "openssl", Installed: "3", Severity: "CRITICAL"}},
				ignore: &ignore, held: &held}
		},
	} {
		r, d, f := setup(t, "x")
		importing(&r, f)
		set(&r, &d, f)
		_, err := Run(context.Background(), nil, r, d, nil, nil)
		log := strings.Join(f.log, "\n")
		if err == nil || !strings.Contains(err.Error(), "not imported") || strings.Contains(log, "copy ") || strings.Contains(log, "commit ") {
			t.Errorf("%s: %v, did\n%s", name, err, log)
		}
	}
}

// Promotion compares tags: the environment before running the same tag is
// promoted, any other is imported again.
func TestImport_Promotes(t *testing.T) {
	for staging, want := range map[string]Outcome{"26.1.2": Promoted, "26.1.0": Imported} {
		r, d, f := setup(t, staging)
		importing(&r, f)
		r.Promote = &Source{Service: "api-staging", Environment: "staging", Repository: reg + "/api-staging"}
		r.Promote.Target, _ = gitops.DefaultTarget("api-staging", "staging")
		c, err := Preview(context.Background(), r, d)
		if err != nil {
			t.Fatal(err)
		}
		res, err := Run(context.Background(), nil, r, d, nil, nil)
		if err != nil || res.Outcome != want {
			t.Errorf("staging %s: %v, %+v", staging, err, res)
		}
		action := map[Outcome]string{Promoted: services.Promote, Imported: services.Import}[want]
		if c.Action != action || (want == Imported && c.Reason != "staging runs 26.1.0, not 26.1.2: importing") {
			t.Errorf("staging %s: previewed %+v", staging, c)
		}
	}
}

func TestImportFrom(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(path, []byte("ARG V=26.1.2\nFROM "+vendor+":${V}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	imp, err := ImportFrom(path, [][2]string{{"V", "26.2.0"}}, &services.Verify{Keyless: true, Identity: "^https://github.com/keycloak/", Issuer: "https://token.actions.githubusercontent.com"})
	if err != nil || imp.Given.Tag != "26.2.0" || imp.Verifier == nil {
		t.Errorf("%+v, %v", imp, err)
	}
	if imp, _ := ImportFrom(path, nil, nil); imp.Verifier != nil {
		t.Error("no verify, yet a verifier")
	}
	if err := os.WriteFile(path, []byte("FROM nginx:1.27\nRUN true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportFrom(path, nil, nil); err == nil || !strings.Contains(err.Error(), "Dockerfile: line 2 is RUN") {
		t.Errorf("a build: %v", err)
	}
}
