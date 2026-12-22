package policy

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// ImageScan is the rule that every built image is scanned for known
// vulnerabilities, with Trivy, before it is pushed.
const ImageScan = "image_scan"

// Severities are Trivy's, least to most severe.
var Severities = []string{"UNKNOWN", "LOW", "MEDIUM", "HIGH", "CRITICAL"}

// DefaultSeverity is what counts as a violation when image_scan doesn't say.
var DefaultSeverity = []string{"CRITICAL", "HIGH"}

// ImageScanRule is image_scan.
type ImageScanRule struct {
	Rule
	// Trivy is the Trivy release the deliveries install; "" the latest.
	Trivy string `json:"trivy,omitempty"`
	// Severity are the severities that are violations; empty is
	// DefaultSeverity.
	Severity []string `json:"severity,omitempty"`
	// IgnoreUnfixed leaves out vulnerabilities without a fixed version.
	IgnoreUnfixed bool `json:"ignore_unfixed,omitempty"`
	// IgnoreFiles are each service's Trivy ignore file, a path in the
	// GitOps repository: the platform's, never the service repository's.
	IgnoreFiles map[string]string `json:"ignore_files,omitempty"`
}

// Scan is how one service's image is scanned: what ImageScanRule says for
// it, in its environment.
type Scan struct {
	Service     string
	OnViolation OnViolation
	Severity    []string
	// IgnoreUnfixed leaves out vulnerabilities without a fixed version.
	IgnoreUnfixed bool
	// IgnoreFile is the service's ignore file in the GitOps repository; ""
	// none.
	IgnoreFile string
	// ended is the until of the service's exception that has run out.
	ended string
}

// ScanFor is how service's image is scanned in environment on today; nil
// when the policy has no image_scan, it is off there, or service is excused.
func (p *Policy) ScanFor(repository, service, environment string, today time.Time) *Scan {
	if p == nil || p.ImageScan == nil {
		return nil
	}
	r := p.ImageScan
	on := p.onViolation(r.Rule, service, environment)
	if on == Off {
		return nil
	}
	excused, ended := p.excused(repository, service, environment, ImageScan, today)
	if excused {
		return nil
	}
	severity := r.Severity
	if len(severity) == 0 {
		severity = DefaultSeverity
	}
	return &Scan{Service: service, OnViolation: on, Severity: severity, IgnoreUnfixed: r.IgnoreUnfixed,
		IgnoreFile: r.IgnoreFiles[service], ended: ended}
}

// Vulnerability is one that a scan found.
type Vulnerability struct {
	ID        string `json:"id"`
	Package   string `json:"package"`
	Installed string `json:"installed"`
	// Fixed is the version that fixes it; "" none yet.
	Fixed    string `json:"fixed,omitempty"`
	Severity string `json:"severity"`
	// URL is its advisory; "" none.
	URL string `json:"url,omitempty"`
}

// Findings is the scan's finding for image: none when the scan found
// nothing, else one counting them by severity and carrying them, the most
// severe first.
func (s *Scan) Findings(image string, vs []Vulnerability) Findings {
	if len(vs) == 0 {
		return nil
	}
	vs = slices.Clone(vs)
	rank := func(sev string) int { return slices.Index(Severities, sev) }
	slices.SortStableFunc(vs, func(a, b Vulnerability) int { return rank(b.Severity) - rank(a.Severity) })
	counts := map[string]int{}
	for _, v := range vs {
		counts[v.Severity]++
	}
	var bySeverity []string
	for i := len(Severities) - 1; i >= 0; i-- {
		if n := counts[Severities[i]]; n > 0 {
			bySeverity = append(bySeverity, fmt.Sprintf("%d %s", n, Severities[i]))
		}
	}
	msg := fmt.Sprintf("%s: %s has %d known %s (%s)", s.Service, image, len(vs),
		plural(len(vs), "vulnerability", "vulnerabilities"), strings.Join(bySeverity, ", "))
	if s.ended != "" {
		msg += " (its exception ended " + s.ended + ")"
	}
	return Findings{{Rule: ImageScan, OnViolation: s.OnViolation, Message: msg, Vulnerabilities: vs}}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// CleanIgnoreFile checks an ignore file's path: relative, and inside the
// repository it is read from.
func CleanIgnoreFile(p string) (string, error) {
	clean := path.Clean(p)
	if p == "" || path.IsAbs(p) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%q must be a path in the GitOps repository, relative to its root", p)
	}
	return clean, nil
}
