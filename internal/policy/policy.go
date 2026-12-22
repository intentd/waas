// Package policy is the platform's rules for what may be delivered: the
// services file's "policy", which only the GitOps repository's file may
// carry, and which a service can't override. Each rule warns, denies or is
// off; a service is excused from one only by the policy's own exceptions,
// each with an expiry date.
//
//	policy:
//	  on_violation: warn
//	  base_images:
//	    on_violation: deny
//	    allow:
//	      - { image: mcr.microsoft.com/dotnet/aspnet, version: ">= 8.0, < 11" }
//	      - { image: gcr.io/distroless/* }
//	    environments:
//	      staging: { on_violation: warn }
//	  exceptions:
//	    - { service: legacy-api, rule: base_images, reason: "...", until: 2027-03-31 }
//
// The first rule is base_images: the images a service's Dockerfile may build
// from.
package policy

import (
	"fmt"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
)

// OnViolation is what a violation of a rule does.
type OnViolation string

const (
	// Warn reports the violation; the delivery goes ahead.
	Warn OnViolation = "warn"
	// Deny reports it, and no service of the run delivers.
	Deny OnViolation = "deny"
	// Off doesn't check the rule.
	Off OnViolation = "off"
)

// Values are what on_violation may be.
var Values = []OnViolation{Warn, Deny, Off}

// Valid says v is one of Values.
func (v OnViolation) Valid() bool {
	for _, ok := range Values {
		if v == ok {
			return true
		}
	}
	return false
}

// BaseImages is the rule of the images a Dockerfile may build from.
const BaseImages = "base_images"

// Blackout is the rule that prevents delivery during specified date ranges.
const Blackout = "blackout"

// Windows is the rule that limits delivery to scheduled windows.
const Windows = "delivery_windows"

// Rules are every rule's name, for exceptions to name.
var Rules = []string{BaseImages, ImageScan, Blackout, Windows}

// DateLayout is how until is written: YYYY-MM-DD.
const DateLayout = "2006-01-02"

// Policy is the services file's "policy".
type Policy struct {
	// OnViolation is every rule's, unless the rule sets its own. Default Warn.
	OnViolation     OnViolation         `json:"on_violation,omitempty"`
	BaseImages      *BaseImageRule      `json:"base_images,omitempty"`
	ImageScan       *ImageScanRule      `json:"image_scan,omitempty"`
	Blackout        *BlackoutRule       `json:"blackout,omitempty"`
	DeliveryWindows *DeliveryWindowRule `json:"delivery_windows,omitempty"`
	Exceptions      []Exception         `json:"exceptions,omitempty"`
}

// Rule is what every rule has: its own on_violation, each environment's,
// and each service's.
type Rule struct {
	OnViolation  OnViolation            `json:"on_violation,omitempty"`
	Environments map[string]Environment `json:"environments,omitempty"`
	Services     map[string]Service     `json:"services,omitempty"`
}

// BlackoutRule prevents delivery during specified date ranges.
// Dates are inclusive and use YYYY-MM-DD.
type BlackoutRule struct {
	Rule
	Dates    []DateRange `json:"dates"`
	Timezone string      `json:"timezone"`
	Message  string      `json:"message,omitempty"`
}

// DateRange is a period during which delivery is prohibited.
type DateRange struct {
	From  string `json:"from"`
	Until string `json:"until"`
}

// DeliveryWindowRule limits delivery to one or more scheduled windows.
// Delivery is permitted whenever at least one window is open.
type DeliveryWindowRule struct {
	Rule
	Windows DeliveryWindows `json:"windows"`
}

// DeliveryWindows is a collection of scheduled delivery windows.
type DeliveryWindows []DeliveryWindow

// DeliveryWindow defines a scheduled period during which delivery is permitted.
// Schedule is a cron expression defining when the window opens.
// Duration is how long the window remains open.
// Timezone is the IANA time zone used to evaluate Schedule.
// Message is the explanation reported when delivery is outside the allowed windows.
// Dates limits it to those days.
type DeliveryWindow struct {
	Schedule string `json:"schedule"`
	Duration string `json:"duration"`
	Timezone string `json:"timezone,omitempty"`
	Message  string `json:"message,omitempty"`
	// Dates are the days it applies on, by its time zone, from and until
	// inclusive, as blackout's are: a window that opens on one of them. None:
	// every day its schedule says.
	Dates []DateRange `json:"dates,omitempty"`
}

// Environment is a rule in one environment.
type Environment struct {
	OnViolation OnViolation `json:"on_violation,omitempty"`
}

// Service is a rule for one service, by its name in the file, in every
// environment.
type Service struct {
	OnViolation OnViolation `json:"on_violation,omitempty"`
}

// BaseImageRule is base_images: the images a Dockerfile may build from.
type BaseImageRule struct {
	Rule
	Allow []Allowed `json:"allow"`
	// Block is the images a Dockerfile may not build from; not with Allow.
	Block []Blocked `json:"block,omitempty"`
	// ByDigest requires every base image to be pinned by digest.
	ByDigest bool `json:"by_digest,omitempty"`
}

// Allowed is an image a Dockerfile may build from: Image, a reference
// without a tag, or a prefix ending in "/*"; Version, a constraint on the
// tag's version ("" any tag).
type Allowed struct {
	Image   string `json:"image"`
	Version string `json:"version,omitempty"`
	// ByDigest, set, wins over the rule's for this image.
	ByDigest *bool `json:"by_digest,omitempty"`
}

// Blocked is an image a Dockerfile may not build from: Image as in Allowed;
// Version, the versions blocked ("" every one).
type Blocked struct {
	Image   string `json:"image"`
	Version string `json:"version,omitempty"`
}

// Exception excuses Service from Rule until the end of Until's day.
type Exception struct {
	Repository  string `json:"repository"`
	Service     string `json:"service"`
	Environment string `json:"environment,omitempty"`
	Rule        string `json:"rule"`
	Reason      string `json:"reason"`
	Until       string `json:"until"`
}

// Finding is a violation of a rule, as one service's delivery would make it.
type Finding struct {
	Rule        string      `json:"rule"`
	OnViolation OnViolation `json:"on_violation"`
	Message     string      `json:"message"`
	// Vulnerabilities are what an image scan found, the most severe first.
	Vulnerabilities []Vulnerability `json:"vulnerabilities,omitempty"`
}

type Findings []Finding

// Denied reports whether any finding denies the run.
func (fs Findings) Denied() bool {
	for _, f := range fs {
		if f.OnViolation == Deny {
			return true
		}
	}
	return false
}

// Count is how many findings have on.
func Count(fs Findings, on OnViolation) int {
	n := 0
	for _, f := range fs {
		if f.OnViolation == on {
			n++
		}
	}
	return n
}

// ConfiguredRules returns the policy rules that are configured.
func (p *Policy) ConfiguredRules() []string {
	var rules []string
	if p.BaseImages != nil {
		rules = append(rules, BaseImages)
	}
	if p.ImageScan != nil {
		rules = append(rules, ImageScan)
	}
	if p.Blackout != nil {
		rules = append(rules, Blackout)
	}
	if p.DeliveryWindows != nil {
		rules = append(rules, Windows)
	}
	return rules
}

// onViolation is what service breaking r does in environment: the
// service's, else the environment's, else the rule's, else the policy's,
// else Warn.
func (p *Policy) onViolation(r Rule, service, environment string) OnViolation {
	if s, ok := r.Services[service]; ok && s.OnViolation != "" {
		return s.OnViolation
	}
	if e, ok := r.Environments[environment]; ok && e.OnViolation != "" {
		return e.OnViolation
	}
	if r.OnViolation != "" {
		return r.OnViolation
	}
	if p.OnViolation != "" {
		return p.OnViolation
	}
	return Warn
}

// excused says whether a repository's service is excused from a rule in the
// given environment on today; ended is the latest until date of an expired
// matching exception, for the finding to report.
func (p *Policy) excused(repository, service, environment, rule string, today time.Time) (ok bool, ended string) {
	for _, e := range p.Exceptions {
		if e.Repository != repository || e.Service != service || e.Rule != rule {
			continue
		}
		if e.Environment != "" && e.Environment != environment {
			continue
		}

		// Until's day included: dates as YYYY-MM-DD compare as text.
		if today.Format(DateLayout) <= e.Until {
			return true, ""
		}
		if e.Until > ended {
			ended = e.Until
		}
	}
	return false, ended
}

// ParseDate reads a date, YYYY-MM-DD.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		return t, fmt.Errorf("%q is not a date: YYYY-MM-DD", s)
	}
	return t, nil
}

// ParseConstraint reads a version constraint, Masterminds semver's: ^1.27,
// ~1.27, ">= 8.0, < 11", "= 1.27.3". Terraform's ~> is refused: Masterminds
// reads it as ~ (patches only), Terraform as "up to the next major".
func ParseConstraint(s string) (*semver.Constraints, error) {
	if strings.Contains(s, "~>") {
		return nil, fmt.Errorf("%q: ~> is not used here; write ^ (^1.27: 1.27 or later, under 2) or ~ (~1.27: patches of 1.27)", s)
	}
	c, err := semver.NewConstraint(s)
	if err != nil {
		return nil, fmt.Errorf("%q is not a version constraint: %v", s, err)
	}
	return c, nil
}
