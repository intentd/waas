// Package config reads waas.yaml, waas's own settings: the repository, where
// the GitOps repository and the services file are, the registry, the plan's
// file, and how deliveries and notices run. The services file says what is
// delivered; this file says how waas runs.
//
// Any field can be set on the command line too, with --set path=value. A
// field set there wins, then the repository's waas.yaml (-f), then the
// GitOps repository's, then the default (Layers).
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/intentd/waas/internal/dashboard"
	"github.com/intentd/waas/internal/sign"
	"github.com/intentd/waas/internal/strict"
)

// Names are the names Find tries, in order.
var Names = []string{"waas.yaml", "waas.yml", "waas.json"}

var (
	// Default service configurations
	DefaultServiceFrom     = FromGitOpsRepo
	DefaultServicesDir     = "services"
	DefaultServicesCatalog = "services"
	DefaultServicesLocal   = "services.yaml"
)

// Config is a waas.yaml.
type Config struct {
	// Path is where the file was read from.
	Path       string      `yaml:"-" json:"-"`
	Repository *Repository `yaml:"repository" json:"repository,omitempty"`
	GitOps     *GitOps     `yaml:"gitops" json:"gitops,omitempty"`
	Services   *Services   `yaml:"services" json:"services,omitempty"`
	// Registry is where images go, registry/path.
	Registry string   `yaml:"registry" json:"registry,omitempty"`
	Deliver  *Deliver `yaml:"deliver" json:"deliver,omitempty"`
	Notify   *Notify  `yaml:"notify" json:"notify,omitempty"`
	// Plan is the plan's file: plan writes it (--output), deliver reads it
	// (--plan).
	Plan       string      `yaml:"plan" json:"plan,omitempty"`
	GitLab     *GitLab     `yaml:"gitlab" json:"gitlab,omitempty"`
	Dashboards *Dashboards `yaml:"dashboards" json:"dashboards,omitempty"`
}

// Dashboards are where a delivery can be seen: the GitOps controller's view
// of what runs, and where deliveries are recorded, each linked from the
// delivery's summary and notice.
type Dashboards struct {
	GitOps     *Dashboard  `yaml:"gitops" json:"gitops,omitempty"`
	Deliveries *Deliveries `yaml:"deliveries" json:"deliveries,omitempty"`
}

// Dashboard is the GitOps controller's: Name, such as Argo CD, and URL, a
// template of the delivery's app, with {environment}, {app} (the values
// file's name) and {service} filled in.
type Dashboard struct {
	Name string `yaml:"name" json:"name,omitempty"`
	URL  string `yaml:"url" json:"url,omitempty"`
}

// Deliveries is where deliveries are recorded and seen, Name: each delivery
// is posted to URL as it is, and seen at ServiceLink, a template, else at the
// URL the endpoint answers with.
type Deliveries struct {
	Name        string `yaml:"name" json:"name,omitempty"`
	URL         string `yaml:"url" json:"url,omitempty"`
	ServiceLink string `yaml:"service_link" json:"service_link,omitempty"`
}

// Repository is the repository delivering.
type Repository struct {
	// Name is its name, looked up in the catalog.
	Name string `yaml:"name" json:"name,omitempty"`
	// Monorepo false: it delivers one service, Service.
	Monorepo *bool  `yaml:"monorepo" json:"monorepo,omitempty"`
	Service  string `yaml:"service" json:"service,omitempty"`
}

// GitLab is the child pipeline plan writes in GitLab CI/CD.
type GitLab struct {
	// Pipeline is the file it is written to.
	Pipeline string `yaml:"pipeline" json:"pipeline,omitempty"`
	// Include are the files it includes, defining .waas-deliver and
	// .waas-notify: URLs, or GitLab include entries as JSON.
	Include []string `yaml:"include" json:"include,omitempty"`
}

// GitOps is the GitOps repository, and how deliveries commit to it.
type GitOps struct {
	Repo     string  `yaml:"repo" json:"repo,omitempty"`
	Host     string  `yaml:"host" json:"host,omitempty"`
	Ref      string  `yaml:"ref" json:"ref,omitempty"`
	User     string  `yaml:"user" json:"user,omitempty"`
	Author   *Author `yaml:"author" json:"author,omitempty"`
	Attempts int     `yaml:"attempts" json:"attempts,omitempty"`
}

// Author is who a delivery's commit is by.
type Author struct {
	Name  string `yaml:"name" json:"name,omitempty"`
	Email string `yaml:"email" json:"email,omitempty"`
}

// Services is where the services file is.
type Services struct {
	From    string `yaml:"from" json:"from,omitempty"`
	Dir     string `yaml:"dir" json:"dir,omitempty"`
	File    string `yaml:"file" json:"file,omitempty"`
	Catalog string `yaml:"catalog" json:"catalog,omitempty"`
	// Local is the repository's own block of services: only a services block,
	// for how its services are built and tested.
	Local string `yaml:"local" json:"local,omitempty"`
}

// Deliver is how deliveries run.
type Deliver struct {
	Promote *bool    `yaml:"promote" json:"promote,omitempty"`
	Compare string   `yaml:"compare" json:"compare,omitempty"`
	Signing *Signing `yaml:"signing" json:"signing,omitempty"`
}

// Signing is how images are signed: with a key, or keyless; unset, they
// aren't.
type Signing struct {
	// Key is a cosign key reference: gcpkms://…, awskms://…, a file.
	Key     string   `yaml:"key" json:"key,omitempty"`
	Keyless *Keyless `yaml:"keyless" json:"keyless,omitempty"`
	// SBOM false signs without attesting each image's SBOM.
	SBOM *bool `yaml:"sbom" json:"sbom,omitempty"`
}

// Keyless is keyless signing, and whose signatures a promotion trusts.
type Keyless struct {
	Enabled  *bool  `yaml:"enabled" json:"enabled,omitempty"`
	Identity string `yaml:"identity" json:"identity,omitempty"`
	Issuer   string `yaml:"issuer" json:"issuer,omitempty"`
}

// Notify is how notices are sent.
type Notify struct {
	Mention string `yaml:"mention" json:"mention,omitempty"`
	Always  *bool  `yaml:"always" json:"always,omitempty"`
}

// early are the fields used before the GitOps repository is read: the
// repository delivering, the plan's file, where the GitOps repository is,
// how to sign in to it, and whether the services file is in it; and
// notify's, which reads the repository's file alone. Its own waas.yaml can't
// set them.
var early = []string{"repository.", "plan", "gitops.repo", "gitops.host", "gitops.ref", "gitops.user", "services.from", "notify."}

// signing is deliver.signing; nil when unset.
func (c *Config) signing() *Signing {
	if c.Deliver == nil {
		return nil
	}
	return c.Deliver.Signing
}

// Find is the waas.yaml in dir: the one of Names there, "" when there is
// none. Two or more is an error.
func Find(dir string) (string, error) {
	var found []string
	for _, n := range Names {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err == nil {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return "", nil
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("%s are both there: keep one", strings.Join(found, " and "))
}

// Load reads the waas.yaml at path, strictly: a field it doesn't declare is
// refused.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, problems := parse(raw)
	if len(problems) > 0 {
		return nil, invalid(path, problems)
	}
	c.Path = path
	return c, nil
}

// lineRE is the line a problem is on.
var lineRE = regexp.MustCompile(`^line \d+`)

// parse is the waas.yaml raw, and what is wrong with it.
func parse(raw []byte) (*Config, []string) {
	var c Config
	problems := strict.Problems(raw, &c)
	if s := c.signing(); s != nil {
		enabled := s.Keyless != nil && s.Keyless.Enabled != nil && *s.Keyless.Enabled
		var identity string
		if s.Keyless != nil {
			identity = s.Keyless.Identity
		}
		if err := sign.Check(s.Key, enabled, identity); err != nil {
			problems = append(problems, "deliver.signing: "+err.Error())
		}
	}
	problems = append(problems, c.Dashboards.problems()...)
	return &c, problems
}

// Local is the waas.yaml at path (a file, or a directory holding one), given
// with -f; nil when none is. A repository's working directory isn't read: how
// waas runs is the platform's, in the GitOps repository's waas.yaml, and what
// a repository says about its own services is its services block.
func Local(path string) (*Config, error) {
	if path == "" {
		return nil, nil
	}
	dir := path
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		found, err := Find(dir)
		if err != nil {
			return nil, err
		}
		if found == "" {
			if path != "" {
				return nil, fmt.Errorf("-f %s: no %s there", path, strings.Join(Names, ", "))
			}
			return nil, nil
		}
		path = found
	}
	return Load(path)
}

// ServicesFile is the services file c names in the repository, from c's own
// directory: its directory and file, else its catalog; "" when it names
// neither, or the file is in the GitOps repository.
func (c *Config) ServicesFile() string {
	if c == nil || c.Services == nil || c.Services.From == "gitops" {
		return ""
	}
	s := c.Services
	name := s.File
	if name == "" {
		name = s.Catalog
	}
	if name == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(c.Path), s.Dir, name)
}

// FromGitOps is the GitOps repository's waas.yaml, in its checkout dir; nil
// when there is none. It may not set what is used before it is read.
func FromGitOps(dir string) (*Config, error) {
	path, err := Find(dir)
	if err != nil || path == "" {
		return nil, err
	}
	c, err := Load(path)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, f := range c.fields() {
		for _, e := range early {
			if f == e || strings.HasSuffix(e, ".") && strings.HasPrefix(f, e) {
				problems = append(problems, f+" can't be set here: it is read before this file, or without it; set it in the repository's waas.yaml, or with --set")
			}
		}
	}
	if len(problems) > 0 {
		return nil, invalid(filepath.Base(path)+" in the GitOps repository", problems)
	}
	return c, nil
}

// invalid is the error of a file with problems, one per line.
func invalid(path string, problems []string) error {
	return errors.New(path + " is not a valid waas.yaml:\n  - " + strings.Join(problems, "\n  - "))
}

// problems are what's wrong with d: a dashboard without its URL, a URL
// that isn't one (an http or https address), and deliveries that aren't
// exactly one of waas and custom.
func (d *Dashboards) problems() []string {
	if d == nil {
		return nil
	}
	var out []string
	check := func(field, u string) {
		if u == "" {
			out = append(out, field+" is missing")
		} else if err := dashboard.CheckURL(u); err != nil {
			out = append(out, field+": "+err.Error())
		}
	}
	if g := d.GitOps; g != nil {
		check("dashboards.gitops.url", g.URL)
	}
	if v := d.Deliveries; v != nil {
		check("dashboards.deliveries.url", v.URL)
		if l := v.ServiceLink; l != "" {
			check("dashboards.deliveries.service_link", l)
		}
	}
	return out
}

// Where the services file is read: this repository, or the GitOps
// repository (cloned with its token).
const (
	FromRepository = "repository"
	FromGitOpsRepo = "gitops"
)

// EffectiveServiceFrom returns the configured source for the services file,
// defaulting to FromGitOps when unset.
func (s *Services) EffectiveServiceFrom() string {
	if s.From == "" {
		return FromGitOpsRepo
	}
	return s.From
}
