package deliver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	ggcr "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/intentd/waas/internal/metrics"
	"github.com/intentd/waas/internal/policy"
)

// A delivery's record carries what the image scan found, whether the policy
// warns or denies, and leaves the field out when it found nothing. The image
// is imported, so no Docker is needed; trivy is a script.
func TestDeliver_RecordsVulnerabilities(t *testing.T) {
	const found = `{"Results":[{"Vulnerabilities":[{"VulnerabilityID":"CVE-2026-12345","PkgName":"example-library",` +
		`"InstalledVersion":"1.2.0","FixedVersion":"1.2.5","Severity":"CRITICAL","PrimaryURL":"https://example.com/advisory"}]}]}`
	for _, tc := range []struct {
		name, onViolation, report, status string
		findings                          int
	}{
		{"warn", "warn", found, "success", 1},
		{"deny", "deny", found, "failure", 1},
		{"clean", "warn", `{}`, "success", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origin := gitopsOrigin(t, "1.0.0")

			bin := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(bin, "trivy"), []byte("#!/bin/sh\ncat <<'END'\n"+tc.report+"\nEND\n"), 0o755))
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

			reg := httptest.NewServer(ggcr.New())
			defer reg.Close()
			host := strings.TrimPrefix(reg.URL, "http://")
			ref, err := name.ParseReference(host+"/vendor/app:1.2.3", name.Insecure)
			require.NoError(t, err)
			img, err := random.Image(64, 1)
			require.NoError(t, err)
			require.NoError(t, remote.Write(ref, img))
			digest, err := img.Digest()
			require.NoError(t, err)
			dockerfile := filepath.Join(t.TempDir(), "Dockerfile")
			require.NoError(t, os.WriteFile(dockerfile, []byte("FROM "+ref.Name()+"@"+digest.String()+"\n"), 0o644))

			var posted []byte
			api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				posted, _ = io.ReadAll(r.Body)
			}))
			defer api.Close()
			t.Setenv("WAAS_API_KEY", "k")

			file := writePlan(t, `{"deliver": true, "name": "staging", "branch": "dev", "domain": "staging",
				"policy": {"image_scan": {"on_violation": "`+tc.onViolation+`"}},
				"services": [{"name": "api", "delivery_name": "api-staging", "import": true, "build": {"dockerfile": "`+dockerfile+`"}}]}`)
			cmd := newCmd(gh(filepath.Join(t.TempDir(), "out")))
			cmd.SetArgs([]string{"--plan", file, "--service", "api", "--insecure", "--set", "registry=" + host + "/shop",
				"--set", "gitops.repo=" + origin, "--set", "dashboards.deliveries.url=" + api.URL})
			var log strings.Builder
			cmd.SetOut(&log)
			cmd.SetErr(&log)
			err = cmd.Execute()
			assert.Equal(t, tc.status == "failure", err != nil, "%v\n%s", err, log.String())

			var got metrics.Delivery
			require.NoError(t, json.Unmarshal(posted, &got), log.String())
			assert.Equal(t, tc.status, got.Status)
			require.Len(t, got.Vulnerabilities, tc.findings)
			if tc.findings == 0 {
				assert.NotContains(t, string(posted), "vulnerabilities")
				return
			}
			f := got.Vulnerabilities[0]
			assert.Equal(t, policy.ImageScan, f.Rule)
			assert.Equal(t, policy.OnViolation(tc.onViolation), f.OnViolation)
			assert.Equal(t, []policy.Vulnerability{{ID: "CVE-2026-12345", Package: "example-library", Installed: "1.2.0",
				Fixed: "1.2.5", Severity: "CRITICAL", URL: "https://example.com/advisory"}}, f.Vulnerabilities)
		})
	}
}
