// Package dashboard makes the links a delivery's summary and notice carry:
// the GitOps controller's view of the app the delivery wrote, and where
// deliveries are recorded.
package dashboard

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
)

// Link is one dashboard's link: Label says which, such as "Argo CD live
// deployment"; Text is what it opens, such as "legacy in staging".
type Link struct {
	Label string `json:"label"`
	Text  string `json:"text"`
	URL   string `json:"url"`
}

// CheckURL checks u is an http or https address. A template's
// placeholders, {app} and the like, are taken as they are.
func CheckURL(u string) error {
	parsed, err := url.Parse(u)
	if err != nil {
		return fmt.Errorf("%q is not a URL: %w", u, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("%q is not an http or https address", u)
	}
	return nil
}

// Live is the GitOps controller's link to the app a delivery wrote: name,
// such as Argo CD, labels it; template is filled with {environment}, {app}
// (file's name, without .yaml or .yml) and {service}. ok is false without a
// template or a file: nothing was written.
func Live(name, template, environment, file, service string) (l Link, ok bool) {
	if template == "" || file == "" {
		return Link{}, false
	}
	app := strings.TrimSuffix(strings.TrimSuffix(path.Base(file), ".yaml"), ".yml")
	u := strings.NewReplacer("{environment}", environment, "{app}", app, "{service}", service).Replace(template)
	return Link{Label: label(name, "live deployment"), Text: app + " in " + environment, URL: u}, true
}

// Deliveries is the link to a recorded delivery: name, such as waas,
// labels it.
func Deliveries(name, u, service, environment string) Link {
	return Link{Label: label(name, "deliveries"), Text: service + " in " + environment, URL: u}
}

// label is name and what, "Argo CD live deployment"; what alone, capital
// first, without a name.
func label(name, what string) string {
	if name == "" {
		return strings.ToUpper(what[:1]) + what[1:]
	}
	return name + " " + what
}

// Usable are the links that are addresses, and an error naming each that
// isn't: a URL a CI masked, ***/…, would open the run's own page.
func Usable(links []Link) ([]Link, error) {
	var out []Link
	var errs []error
	for _, l := range links {
		if err := CheckURL(l.URL); err != nil {
			errs = append(errs, fmt.Errorf("the %s link was left out: %w (a masked secret's value looks like this)", l.Label, err))
			continue
		}
		out = append(out, l)
	}
	return out, errors.Join(errs...)
}
