package deliver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/policy"
	"github.com/intentd/waas/internal/services"
)

// build.policy: if_not_present takes the image an earlier attempt pushed, and
// doesn't build, test or scan it again; the write to GitOps is what's left.
func TestReuse_Pushed(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Reuse = true
	f.images[reg+"/api-production:"+tag] = digest
	d.Signer, d.Verifier = signer{f}, signer{f}
	res, err := Run(context.Background(), nil, r, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	log := strings.Join(f.log, "\n")
	if strings.Contains(log, "image ") || strings.Contains(log, "project ") || strings.Contains(log, "test ") {
		t.Errorf("it built again:\n%s", log)
	}
	if res.Outcome != Built || !strings.Contains(res.How, "reused") || !strings.Contains(values(t, d), tag) {
		t.Errorf("outcome %v, how %q, values:\n%s", res.Outcome, res.How, values(t, d))
	}
	// Its signature verifies: not signed again.
	if strings.Contains(log, "sign ") {
		t.Errorf("signed again:\n%s", log)
	}
}

// An earlier attempt that pushed and failed to sign: the image is signed now,
// not built again.
func TestReuse_NotSigned(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Reuse = true
	f.images[reg+"/api-production:"+tag] = digest
	d.Signer, d.Verifier = signer{f}, signer{f}
	f.verifyErr = errors.New("no signature")
	res, err := Run(context.Background(), nil, r, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	log := strings.Join(f.log, "\n")
	if strings.Contains(log, "image ") || !strings.Contains(log, "sign "+reg+"/api-production@"+digest) {
		t.Errorf("wanted it signed, not built:\n%s", log)
	}
	if !strings.Contains(res.How, "and signed") {
		t.Errorf("how: %q", res.How)
	}
}

// Nothing in the registry yet: it builds, as it would.
func TestReuse_NothingYet(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	r.Reuse = true
	res, err := Run(context.Background(), nil, r, d, nil)
	if err != nil || res.Outcome != Built || !strings.Contains(strings.Join(f.log, "\n"), "image ") {
		t.Errorf("%v %v\n%s", err, res.Outcome, strings.Join(f.log, "\n"))
	}
	if strings.Contains(res.How, "reused") {
		t.Errorf("how: %q", res.How)
	}
}

// Without the policy, an image at the tag is built again.
func TestReuse_Always(t *testing.T) {
	r, d, f := setup(t, "build-5-sha-bbbbbbb")
	f.images[reg+"/api-production:"+tag] = digest
	if _, err := Run(context.Background(), nil, r, d, nil); err != nil || !strings.Contains(strings.Join(f.log, "\n"), "image ") {
		t.Errorf("%v\n%s", err, strings.Join(f.log, "\n"))
	}
}

// A rollback: an old image taken from the registry, with the rules of today
// run on it again when build.policy asks: its post_build tests, and its scan.
func TestReuse_RetestAndRescan(t *testing.T) {
	vulnerable := []policy.Vulnerability{{ID: "CVE-1", Package: "openssl", Installed: "3", Severity: "CRITICAL"}}
	for name, tc := range map[string]struct {
		retest, rescan bool
		found          []policy.Vulnerability
		want           []string // in the log
		not            []string
		fails          string
	}{
		"nothing again":     {false, false, vulnerable, nil, []string{"pull ", "test ", "scan "}, ""},
		"tests again":       {true, false, vulnerable, []string{"pull " + reg + "/api-production@" + digest, "test post_build " + reg + "/api-production:" + tag}, []string{"scan "}, ""},
		"a scan again":      {false, true, nil, []string{"scan " + reg + "/api-production@" + digest}, []string{"test "}, ""},
		"a scan that fails": {false, true, vulnerable, nil, []string{"commit "}, "not delivered"},
		"a test that fails": {true, false, nil, nil, []string{"commit "}, "smoke failed"},
	} {
		r, d, f := setup(t, "build-5-sha-bbbbbbb")
		r.Reuse, r.Retest, r.Rescan = true, tc.retest, tc.rescan
		r.Tests = []services.Test{{Name: "smoke", Run: "true", Phase: services.PostBuild}}
		r.Scan = &policy.Scan{Service: "api", OnViolation: policy.Deny, Severity: policy.DefaultSeverity}
		var ignore, held string
		d.Scanner = scanner{f: f, found: tc.found, ignore: &ignore, held: &held}
		f.images[reg+"/api-production:"+tag] = digest
		if tc.fails == "smoke failed" {
			f.testErr = errors.New("smoke failed")
		}
		_, err := Run(context.Background(), nil, r, d, nil)
		log := strings.Join(f.log, "\n")
		if tc.fails == "" && err != nil || tc.fails != "" && (err == nil || !strings.Contains(err.Error(), tc.fails)) {
			t.Errorf("%s: %v\n%s", name, err, log)
		}
		for _, w := range tc.want {
			if !strings.Contains(log, w) {
				t.Errorf("%s: no %q in\n%s", name, w, log)
			}
		}
		for _, n := range tc.not {
			if strings.Contains(log, n) {
				t.Errorf("%s: %q in\n%s", name, n, log)
			}
		}
		if strings.Contains(log, "image ") {
			t.Errorf("%s: it built again\n%s", name, log)
		}
	}
}
