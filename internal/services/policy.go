package services

import (
	"regexp"
	"slices"
	"strings"

	"github.com/intentd/waas/internal/policy"
)

// parsePolicy reads "policy", the platform's rules (package policy): each
// on_violation one of policy.Values, each allowed image a reference without
// a tag, each version a constraint, each environment and service an existing
// name in this file, each exception naming a configured rule, with a reason
// and an until date. nil when unset.
func parsePolicy(root object, f *File) *policy.Policy {
	po, ok := root.Object("policy", "an object of rules")
	if !ok {
		return nil
	}

	environments, services := f.EnvironmentNames(), f.ServiceNames()
	p := &policy.Policy{OnViolation: onViolation(po, "on_violation")}

	if bo, ok := po.Object(policy.BaseImages, "an object: {allow: [...]} or {block: [...]}"); ok {
		r := &policy.BaseImageRule{Rule: parseRule(bo, environments, services), ByDigest: bo.Bool("by_digest")}
		for _, a := range bo.Objects("allow", "a list of images", "an object: {image: ..., version: ...}") {
			allowed := policy.Allowed{Image: a.Text("image"), Version: a.Text("version")}
			checkAllowedImage(a, allowed.Image)
			if a.Has("version") {
				if _, err := policy.ParseConstraint(allowed.Version); err != nil {
					a.add("%s: %v", a.path("version"), err)
				}
			}
			if a.Has("by_digest") {
				v := a.Bool("by_digest")
				allowed.ByDigest = &v
			}
			r.Allow = append(r.Allow, allowed)
		}
		for _, b := range bo.Objects("block", "a list of images", "an object: {image: ..., version: ...}") {
			blocked := policy.Blocked{Image: b.Text("image"), Version: b.Text("version")}
			checkAllowedImage(b, blocked.Image)
			if b.Has("version") {
				if _, err := policy.ParseConstraint(blocked.Version); err != nil {
					b.add("%s: %v", b.path("version"), err)
				}
			}
			r.Block = append(r.Block, blocked)
		}
		if bo.Has("allow") && bo.Has("block") {
			bo.add("%s: set allow or block, not both", bo.path("allow"))
		}
		if len(r.Allow) == 0 && len(r.Block) == 0 && !r.ByDigest {
			bo.add("%s or block must list at least one image, unless by_digest is true", bo.path("allow"))
		}
		p.BaseImages = r
	}

	if so, ok := po.Object(policy.ImageScan, "an object: {on_violation: ...}"); ok {
		p.ImageScan = parseImageScan(so, environments, services)
	}
	if bo, ok := po.Object(policy.Blackout, "an object: {dates, timezone, message, ...}"); ok {
		p.Blackout = parseBlackout(bo, environments, services)
	}
	if dwo, ok := po.Object(policy.Windows, "an object: {windows: [...], on_violation: ..., environments: ..., services: ...}"); ok {
		p.DeliveryWindows = parseDeliveryWindow(dwo, environments, services)
	}

	p.Exceptions = parseExceptions(po, f, p.ConfiguredRules())
	return p
}

// parseBlackout parses and validates a blackout policy rule.
func parseBlackout(o object, environments, services []string) *policy.BlackoutRule {
	r := &policy.BlackoutRule{
		Rule:     parseRule(o, environments, services),
		Timezone: o.Text("timezone"),
		Message:  o.Text("message"),
	}

	for _, d := range o.Objects("dates", "a list", "an object: {from, until}") {
		r.Dates = append(r.Dates, policy.DateRange{
			From:  d.Text("from"),
			Until: d.Text("until"),
		})
	}

	if err := r.Validate(); err != nil {
		o.add("%s: %v", o.At, err)
	}

	r.PrintWarnings()
	return r
}

// parseDeliveryWindow parses and validates a windows policy rule.
func parseDeliveryWindow(o object, environments, services []string) *policy.DeliveryWindowRule {
	r := &policy.DeliveryWindowRule{
		Rule: parseRule(o, environments, services),
	}

	for _, w := range o.Objects("windows", "a list", "an object: {schedule, duration, timezone, message}") {
		window := policy.DeliveryWindow{
			Schedule: w.Text("schedule"),
			Duration: w.Text("duration"),
			Timezone: w.Text("timezone"),
			Message:  w.Text("message"),
		}
		for _, d := range w.Objects("dates", "a list", "an object: {from, until}") {
			window.Dates = append(window.Dates, policy.DateRange{From: d.Text("from"), Until: d.Text("until")})
		}
		r.Windows = append(r.Windows, window)
	}

	if err := r.Validate(); err != nil {
		o.add("%s: %v", o.At, err)
	}
	r.PrintWarnings()

	return r
}

// parseImageScan reads image_scan: a Trivy release (vX.Y.Z), severities
// Trivy knows, and ignore files inside the GitOps repository.
func parseImageScan(o object, environments, services []string) *policy.ImageScanRule {
	r := &policy.ImageScanRule{
		Rule:          parseRule(o, environments, services),
		Trivy:         o.Text("trivy"),
		IgnoreUnfixed: o.Bool("ignore_unfixed"),
	}
	if r.Trivy != "" && !trivyRelease.MatchString(r.Trivy) {
		o.add("%s: %q must be a Trivy release, such as v0.77.0", o.path("trivy"), r.Trivy)
	}
	for _, sev := range o.Texts("severity", "a list: [CRITICAL, HIGH]") {
		if !slices.Contains(policy.Severities, sev) {
			o.add("%s: %q must be one of %s", o.path("severity"), sev, strings.Join(policy.Severities, ", "))
			continue
		}
		r.Severity = append(r.Severity, sev)
	}
	files := o.TextMap("ignore_files", "an object of each service's ignore file")
	for _, service := range sortedKeys(files) {
		if !slices.Contains(services, service) {
			o.add("%s.%s is not a service: %v", o.path("ignore_files"), service, services)
			continue
		}
		clean, err := policy.CleanIgnoreFile(files[service])
		if err != nil {
			o.add("%s.%s: %v", o.path("ignore_files"), service, err)
			continue
		}
		if r.IgnoreFiles == nil {
			r.IgnoreFiles = map[string]string{}
		}
		r.IgnoreFiles[service] = clean
	}
	return r
}

// trivyRelease is a Trivy release's tag.
var trivyRelease = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// parseRule reads what every rule has: on_violation, each environment's,
// and each service's.
func parseRule(o object, environments, services []string) policy.Rule {
	r := policy.Rule{OnViolation: onViolation(o, "on_violation")}
	if envs, ok := o.Object("environments", "an object of environments"); ok {
		r.Environments = map[string]policy.Environment{}
		for _, name := range envs.Keys() {
			if !slices.Contains(environments, name) {
				envs.add("%s is not an environment: %v", envs.path(name), environments)
				continue
			}
			if e, ok := envs.Object(name, "an object: {on_violation: ...}"); ok {
				r.Environments[name] = policy.Environment{OnViolation: onViolation(e, "on_violation")}
			}
		}
	}
	if svcs, ok := o.Object("services", "an object of services, by their names in this file"); ok {
		r.Services = map[string]policy.Service{}
		for _, name := range svcs.Keys() {
			if !slices.Contains(services, name) {
				svcs.add("%s is not a service: %v", svcs.path(name), services)
				continue
			}
			if s, ok := svcs.Object(name, "an object: {on_violation: ...}"); ok {
				r.Services[name] = policy.Service{OnViolation: onViolation(s, "on_violation")}
			}
		}
	}
	return r
}

// parseExceptions parses and validates policy exceptions.
func parseExceptions(po object, f *File, configuredRules []string) []policy.Exception {
	var exceptions []policy.Exception

	environments := f.EnvironmentNames()
	repositories := f.RepositoryNames()

	for _, e := range po.Objects("exceptions", "a list", "an object: {repository, service, environment, rule, reason, until}") {
		x := policy.Exception{
			Repository:  e.Text("repository"),
			Service:     e.Text("service"),
			Environment: e.Text("environment"),
			Rule:        e.Text("rule"),
			Reason:      e.Text("reason"),
			Until:       e.Text("until"),
		}

		if x.Repository == "" {
			e.add("%s is missing its repository", e.At)
		} else if !slices.Contains(repositories, x.Repository) {
			e.add("%s: %q is not a repository: %v", e.path("repository"), x.Repository, repositories)
		}

		if x.Service == "" {
			e.add("%s is missing its service", e.At)
		} else if !f.HasService(x.Repository, x.Service) {
			e.add("%s: %q is not a service in repository %q", e.path("service"), x.Service, x.Repository)
		}

		if x.Environment == "" {
			e.add("%s is missing its environment", e.At)
		} else if !slices.Contains(environments, x.Environment) {
			e.add("%s: %q is not an environment: %v", e.path("environment"), x.Environment, environments)
		}

		if !slices.Contains(policy.Rules, x.Rule) {
			e.add("%s must be a rule: %s", e.path("rule"), strings.Join(policy.Rules, ", "))
		} else if !slices.Contains(configuredRules, x.Rule) {
			e.add("%s: %q is not configured in policy", e.path("rule"), x.Rule)
		}

		if x.Reason == "" {
			e.add("%s is missing its reason: why the service is excused", e.At)
		}

		if _, err := policy.ParseDate(x.Until); err != nil {
			e.add("%s: %v; an exception ends", e.path("until"), err)
		}

		exceptions = append(exceptions, x)
	}

	validateExceptionDuplicates(po, exceptions)
	return exceptions
}

// exceptionIdentity uniquely identifies an exception by its repository,
// service, environment and rule.
type exceptionIdentity struct {
	Repository  string
	Service     string
	Environment string
	Rule        string
}

// validateExceptionDuplicates reports exceptions with duplicate identities.
func validateExceptionDuplicates(po object, exceptions []policy.Exception) {
	seen := make(map[exceptionIdentity]int)

	for i, e := range exceptions {
		if e.Repository == "" || e.Service == "" ||
			e.Environment == "" || e.Rule == "" {
			continue
		}

		id := exceptionIdentity{
			Repository:  e.Repository,
			Service:     e.Service,
			Environment: e.Environment,
			Rule:        e.Rule,
		}

		if first, ok := seen[id]; ok {
			po.add("policy.exceptions[%d]: duplicate exception identity (first declared at policy.exceptions[%d])", i, first)
			continue
		}

		seen[id] = i
	}
}

// onViolation is the on_violation at key, one of policy.Values. An unquoted
// off reads as false in YAML 1.1, as the file is read: false is off.
func onViolation(o object, key string) policy.OnViolation {
	b, isBool := o.Raw(key).(bool)
	if isBool && !b {
		return policy.Off
	}
	v := policy.OnViolation("")
	if !isBool {
		v = policy.OnViolation(o.Text(key))
	}
	if isBool || (v != "" && !v.Valid()) {
		names := make([]string, len(policy.Values))
		for i, ok := range policy.Values {
			names[i] = string(ok)
		}
		o.add("%s must be %s", o.path(key), strings.Join(names, ", "))
	}
	return v
}

// checkAllowedImage checks an allowed image: set, and without a tag or a
// digest (the version says which tags).
func checkAllowedImage(o object, image string) {
	name := strings.TrimSuffix(image, "/*")
	switch {
	case image == "":
		o.add("%s is missing its image", o.At)
	case strings.Contains(name, "@") || strings.LastIndex(name, ":") > strings.LastIndex(name, "/"):
		o.add("%s: %q has a tag or digest; name the image alone, and its versions in version", o.path("image"), image)
	case strings.Contains(name, "*"):
		o.add("%s: %q: a pattern is a prefix ending in /*", o.path("image"), image)
	}
}
