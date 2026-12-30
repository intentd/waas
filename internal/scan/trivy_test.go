package scan

import (
	"reflect"
	"testing"

	"github.com/intentd/waas/internal/policy"
)

// The ignore file is always given, so Trivy never reads the working
// directory's .trivyignore.
func TestTrivy_Command(t *testing.T) {
	got := Trivy{CacheDir: "/cache"}.Command("reg/api:1", Options{Severity: []string{"CRITICAL", "HIGH"}, IgnoreUnfixed: true, IgnoreFile: "/tmp/ignore"}).Args
	want := []string{"trivy", "image", "--quiet", "--format", "json", "--scanners", "vuln", "--exit-code", "0",
		"--severity", "CRITICAL,HIGH", "--ignorefile", "/tmp/ignore", "--ignore-unfixed", "--cache-dir", "/cache", "reg/api:1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// The SBOM is read from the registry: what was pushed, not the local image.
func TestTrivy_SBOMCommand(t *testing.T) {
	got := Trivy{CacheDir: "/cache"}.SBOMCommand("reg/api@sha256:00").Args
	want := []string{"trivy", "image", "--quiet", "--format", "cyclonedx", "--image-src", "remote", "--cache-dir", "/cache", "reg/api@sha256:00"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

func TestParse(t *testing.T) {
	got, err := Parse([]byte(`{"Results": [
		{"Target": "alpine", "Vulnerabilities": [{"VulnerabilityID": "CVE-1", "PkgName": "openssl", "InstalledVersion": "3.0.1", "FixedVersion": "3.0.2", "Severity": "CRITICAL"}]},
		{"Target": "app"}]}`))
	want := []policy.Vulnerability{{ID: "CVE-1", Package: "openssl", Installed: "3.0.1", Fixed: "3.0.2", Severity: "CRITICAL"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := Parse([]byte("not json")); err == nil {
		t.Error("not JSON: no error")
	}
}
