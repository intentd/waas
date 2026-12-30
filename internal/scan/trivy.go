// Package scan reads images with Trivy: their known vulnerabilities, for
// the policy's image_scan, and their SBOM, attested with the signature.
// Trivy must be on the PATH: the delivery workflows install it when the plan
// needs it, the release the policy names.
package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/intentd/waas/internal/command"
	"github.com/intentd/waas/internal/policy"
)

// Options are how one image is scanned.
type Options struct {
	Severity      []string
	IgnoreUnfixed bool
	// IgnoreFile is Trivy's ignore file, always given: a file the platform
	// wrote, or an empty one. Without it Trivy would read a .trivyignore in
	// the working directory, the service repository's.
	IgnoreFile string
}

// Trivy scans with the trivy on the PATH, the image as the local Docker
// holds it.
type Trivy struct {
	// CacheDir is Trivy's cache, its vulnerability database; "" Trivy's own.
	CacheDir string
}

// Command is the scan of image.
func (t Trivy) Command(image string, o Options) command.Command {
	args := []string{"image", "--quiet", "--format", "json", "--scanners", "vuln", "--exit-code", "0",
		"--severity", strings.Join(o.Severity, ","), "--ignorefile", o.IgnoreFile}
	if o.IgnoreUnfixed {
		args = append(args, "--ignore-unfixed")
	}
	if t.CacheDir != "" {
		args = append(args, "--cache-dir", t.CacheDir)
	}
	return command.Args("trivy", append(args, image)...)
}

// Scan scans image: the vulnerabilities Trivy reports.
func (t Trivy) Scan(ctx context.Context, image string, o Options) ([]policy.Vulnerability, error) {
	out, err := command.Output(ctx, t.Command(image, o))
	if err != nil {
		return nil, fmt.Errorf("scanning %s: %w", image, err)
	}
	return Parse([]byte(out))
}

// SBOMCommand is image's SBOM, in CycloneDX, read from the registry: what
// was pushed, by digest, not what the local Docker holds.
func (t Trivy) SBOMCommand(image string) command.Command {
	args := []string{"image", "--quiet", "--format", "cyclonedx", "--image-src", "remote"}
	if t.CacheDir != "" {
		args = append(args, "--cache-dir", t.CacheDir)
	}
	return command.Args("trivy", append(args, image)...)
}

// SBOM is image's SBOM, CycloneDX JSON.
func (t Trivy) SBOM(ctx context.Context, image string) ([]byte, error) {
	out, err := command.Output(ctx, t.SBOMCommand(image))
	if err != nil {
		return nil, fmt.Errorf("the SBOM of %s: %w", image, err)
	}
	return []byte(out), nil
}

// report is the part of Trivy's JSON report a scan reads.
type report struct {
	Results []struct {
		Vulnerabilities []struct {
			VulnerabilityID  string
			PkgName          string
			InstalledVersion string
			FixedVersion     string
			Severity         string
			PrimaryURL       string
		}
	}
}

// Parse reads Trivy's JSON report.
func Parse(raw []byte) ([]policy.Vulnerability, error) {
	var r report
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("reading Trivy's report: %w", err)
	}
	var out []policy.Vulnerability
	for _, res := range r.Results {
		for _, v := range res.Vulnerabilities {
			out = append(out, policy.Vulnerability{ID: v.VulnerabilityID, Package: v.PkgName,
				Installed: v.InstalledVersion, Fixed: v.FixedVersion, Severity: v.Severity, URL: v.PrimaryURL})
		}
	}
	return out, nil
}
