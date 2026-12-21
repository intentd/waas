package policy

import (
	"fmt"
	"strings"
	"time"
)

// Subject is one service's delivery, as the policy checks it.
type Subject struct {
	// Service is its name in the services file, which exceptions name.
	Service string
	// Environment is where it delivers.
	Environment string
	// Dockerfile is what its image builds from.
	Dockerfile Dockerfile
	// Signed says its image is signed; SBOM that its SBOM is attested.
	Signed, SBOM bool
	// Digest looks a reference's digest up, for a finding to suggest; nil,
	// none is suggested.
	Digest func(ref string) (string, error)
}

// Dockerfile is a service's Dockerfile and how it is built.
type Dockerfile struct {
	// Path is where it is, for the findings to name.
	Path string
	// Content is the file; Err why it couldn't be read.
	Content []byte
	Err     error
	// Target is the stage built; "" the last.
	Target string
	// Args are the build arguments, in order.
	Args [][2]string
}

// Check is every finding of s's delivery under p, at now: none when p is
// nil, or each rule is off or s excused from it.
func (p *Policy) Check(s Subject, now time.Time) Findings {
	if p == nil {
		return nil
	}
	var out Findings
	if r := p.BaseImages; r != nil {
		out = append(out, p.rule(BaseImages, r.Rule, s, now, func() []string {
			return r.check(s.Dockerfile, s.Digest)
		})...)
	}
	if r := p.Signing; r != nil {
		out = append(out, p.rule(Signing, r.Rule, s, now, func() []string {
			return r.check(s)
		})...)
	}
	return append(out, p.CheckTime(s, now)...)
}

// check is what of s's signing r requires and s doesn't do.
func (r *SigningRule) check(s Subject) []string {
	switch {
	case !s.Signed:
		return []string{"its image isn't signed: set waas.yaml's deliver.signing"}
	case r.SBOM && !s.SBOM:
		return []string{"its image is signed without its SBOM: deliver.signing.sbom is false"}
	}
	return nil
}

// rule is the findings of one rule: violations finds them, unless the rule
// is off for s in its environment or s is excused.
func (p *Policy) rule(name string, r Rule, s Subject, now time.Time, violations func() []string) Findings {
	on := p.onViolation(r, s.Service, s.Environment)
	if on == Off {
		return nil
	}
	excused, ended := p.excused(s.Service, name, now)
	if excused {
		return nil
	}
	var out Findings
	for _, v := range violations() {
		if ended != "" {
			v += " (its exception ended " + ended + ")"
		}
		out = append(out, Finding{Rule: name, OnViolation: on, Message: s.Service + ": " + v})
	}
	return out
}

// check is every base image of d that r doesn't allow.
func (r *BaseImageRule) check(d Dockerfile, digest func(string) (string, error)) []string {
	if d.Err != nil {
		return []string{fmt.Sprintf("%s can't be read: %v", d.Path, d.Err)}
	}
	bases, err := Bases(d.Content, d.Target, d.Args)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", d.Path, err)}
	}
	var out []string
	for _, b := range bases {
		why := r.refuses(b.Image)
		if why == "" && r.wantsDigest(b.Image) && parseRef(b.Image).digest == "" {
			why = unpinned(b.Image, digest)
		}
		if why != "" {
			out = append(out, fmt.Sprintf("%s:%d FROM %s: %s", d.Path, b.Line, b.Image, why))
		}
	}
	return out
}

// refuses says why image isn't allowed; "" when it is.
func (r *BaseImageRule) refuses(image string) string {
	if image == "" || strings.Contains(image, "$") {
		return "its image is empty once the build arguments are filled in"
	}
	ref := parseRef(image)
	if len(r.Allow) == 0 {
		return r.blocks(ref) // neither list: any image
	}
	var versionsWanted []string
	for _, a := range r.Allow {
		if !a.matches(ref.name) {
			continue
		}
		if a.Version == "" {
			return ""
		}
		c, err := ParseConstraint(a.Version)
		if err != nil {
			continue // refused when the file was read
		}
		if v := versionOf(ref.tag); v != nil && c.Check(v) {
			return ""
		}
		versionsWanted = append(versionsWanted, a.Version)
	}
	if len(versionsWanted) == 0 {
		return ref.name + " is not an allowed base image"
	}
	wanted := strings.Join(versionsWanted, " or ")
	switch v := versionOf(ref.tag); {
	case ref.tag == "" && ref.digest != "":
		return "pinned by digest alone, its version can't be told; " + ref.name + " is allowed at " + wanted
	case v == nil:
		tag := ref.tag
		if tag == "" {
			tag = "latest"
		}
		return fmt.Sprintf("its tag %s has no version; %s is allowed at %s", tag, ref.name, wanted)
	default:
		return fmt.Sprintf("version %s is outside %s", v.Original(), wanted)
	}
}

// wantsDigest says image must be pinned: what the first entry naming it with
// its own by_digest says, else the rule.
func (r *BaseImageRule) wantsDigest(image string) bool {
	name := parseRef(image).name
	for _, a := range r.Allow {
		if a.ByDigest != nil && a.matches(name) {
			return *a.ByDigest
		}
	}
	return r.ByDigest
}

// unpinned says image has no digest, and what to write when it can be told.
// A lookup that fails still leaves the violation.
func unpinned(image string, digest func(string) (string, error)) string {
	const why = "not pinned by digest"
	if digest == nil {
		return why
	}
	d, err := digest(image)
	if err != nil {
		return fmt.Sprintf("%s, and its digest couldn't be read: %v", why, err)
	}
	return why + ": write " + image + "@" + d
}

// blocks says why ref is blocked; "" when it isn't. A version that can't be
// told is blocked: it could be one of those the entry names.
func (r *BaseImageRule) blocks(ref ref) string {
	for _, b := range r.Block {
		if !(Allowed{Image: b.Image}).matches(ref.name) {
			continue
		}
		if b.Version == "" {
			return ref.name + " is a blocked base image"
		}
		c, err := ParseConstraint(b.Version)
		if err != nil {
			continue // refused when the file was read
		}
		switch v := versionOf(ref.tag); {
		case v == nil:
			return fmt.Sprintf("its version can't be told, and %s is blocked at %s", ref.name, b.Version)
		case c.Check(v):
			return fmt.Sprintf("version %s is blocked: %s at %s", v.Original(), ref.name, b.Version)
		}
	}
	return ""
}
