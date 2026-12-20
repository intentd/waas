package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// --set wins, then the repository's waas.yaml, then the GitOps
// repository's, then the defaults; objects merge field by field.
func TestLayers_Merged(t *testing.T) {
	set, err := Set([]string{"registry=set.example/r", "gitops.attempts=7"})
	if err != nil {
		t.Fatal(err)
	}
	f := false
	local := &Config{Registry: "local.example/r", Services: &Services{Dir: "services", From: "repository"}, Deliver: &Deliver{Promote: &f}}
	gitops := &Config{Registry: "gitops.example/r", Services: &Services{Dir: "other", Catalog: "catalog"},
		Deliver: &Deliver{Promote: &[]bool{true}[0], Compare: "git"},
		GitOps:  &GitOps{Attempts: 5}}
	c := Layers{Set: set, Local: local, GitOps: gitops}.Merged()
	if c.Registry != "set.example/r" || c.GitOps.Attempts != 7 || c.GitOps.Ref != "main" || c.Services.Dir != "services" ||
		c.Services.Catalog != "catalog" || *c.Deliver.Promote || c.Deliver.Compare != "git" ||
		c.Services.From != "repository" || c.GitOps.Author.Name != "waas" {
		t.Errorf("merged %+v", c)
	}
	if local.Services.Catalog != "" || gitops.GitOps.Ref != "" {
		t.Error("merging changed a layer")
	}
	if c := (Layers{}).Merged(); !*c.Repository.Monorepo || !*c.Deliver.Signing.SBOM || *c.Notify.Always {
		t.Errorf("defaults %+v", c)
	}
}

// --set takes a field's dotted path and a YAML value, the last given
// winning; an unknown path or a value of the wrong kind is refused.
func TestSet(t *testing.T) {
	c, err := Set([]string{"deliver.signing.key=gcpkms://k", "gitlab.include=[a, b]", "notify.always=true",
		"dashboards.gitops.url=https://cd.example/{app}", "registry=first", "registry=last"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Deliver.Signing.Key != "gcpkms://k" || !reflect.DeepEqual(c.GitLab.Include, []string{"a", "b"}) ||
		!*c.Notify.Always || c.Dashboards.GitOps.URL != "https://cd.example/{app}" || c.Registry != "last" {
		t.Errorf("set %+v", c)
	}
	if c, err := Set(nil); c != nil || err != nil {
		t.Errorf("no --set: %v, %v", c, err)
	}
	_, err = Set([]string{"deliver.sign.key=x", "gitops.attempts=many", "registry", "a..b=1", "dashboards.gitops.url=nope"})
	for _, want := range []string{`deliver.sign.key: unknown field "sign"`, "gitops.attempts: expected", `"registry": path=value`,
		`"a..b": a path's names`, `dashboards.gitops.url: "nope" is not an http or https address`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
}

func TestLoad_Strict(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "waas.yaml", "gitops:\n  repo: acme/gitops\n  branch: main\nregistrys: x\n")
	_, err := Load(p)
	for _, want := range []string{`line 3: unknown field "branch"`, `line 4: unknown field "registrys"`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
	p = write(t, dir, "ok.yaml", "gitops: { repo: acme/gitops }\nservices: { from: gitops, catalog: services }\ndeliver: { promote: false, compare: git }\n")
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.GitOps.Repo != "acme/gitops" || *c.Deliver.Promote || c.Deliver.Compare != "git" {
		t.Errorf("loaded %+v", c)
	}
}

// Each dashboard needs an http or https URL. A file setting them well
// loads.
func TestLoad_Dashboards(t *testing.T) {
	dir := t.TempDir()
	for body, want := range map[string]string{
		"dashboards: { gitops: { name: Argo CD } }":                             "dashboards.gitops.url is missing",
		"dashboards: { gitops: { url: 'argocd.acme.com/{app}' } }":              `dashboards.gitops.url: "argocd.acme.com/{app}" is not an http or https address`,
		"dashboards: { deliveries: {} }":                                        "dashboards.deliveries.url is missing",
		"dashboards: { deliveries: { name: G } }":                               "dashboards.deliveries.url is missing",
		"dashboards: { deliveries: { url: https://c, service_link: '***/x' } }": "dashboards.deliveries.service_link",
		"dashboards: { deliveries: { url: https://w, audience: x } }":           `unknown field "audience"`,
		"dashboards: { deliveries: { waas: { url: https://w } } }":              `unknown field "waas"`,
	} {
		if _, err := Load(write(t, dir, "waas.yaml", body+"\n")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}
	ok := write(t, dir, "ok.yaml", `dashboards:
  gitops: { name: Argo CD, url: "https://argocd.acme.com/applications/argocd/{app}-{environment}" }
  deliveries: { name: Grafana, url: https://metrics.acme.com/d, service_link: "https://grafana.acme.com/d?var-service={service}" }
`)
	if c, err := Load(ok); err != nil || c.Dashboards.Deliveries.Name != "Grafana" {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	if p, err := Find(dir); p != "" || err != nil {
		t.Errorf("none: %q, %v", p, err)
	}
	write(t, dir, "waas.yml", "registry: x\n")
	if p, err := Find(dir); filepath.Base(p) != "waas.yml" || err != nil {
		t.Errorf("one: %q, %v", p, err)
	}
	write(t, dir, "waas.json", `{"registry": "x"}`)
	if _, err := Find(dir); err == nil || !strings.Contains(err.Error(), "keep one") {
		t.Errorf("two: %v", err)
	}
}

// The GitOps repository's file can't set what is used before it is read.
func TestFromGitOps(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "waas.yaml", "gitops: { repo: acme/gitops, attempts: 5 }\nnotify: { mention: '@here' }\nservices: { from: gitops, dir: services }\nregistry: r.example/x\n")
	_, err := FromGitOps(dir)
	for _, want := range []string{"gitops.repo can't be set here", "notify.mention can't be set here", "services.from can't be set here"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
	write(t, dir, "waas.yaml", "gitops: { attempts: 5 }\nservices: { dir: services }\nregistry: r.example/x\n")
	c, err := FromGitOps(dir)
	if err != nil || c.Registry != "r.example/x" {
		t.Errorf("%+v, %v", c, err)
	}
	if c, err := FromGitOps(t.TempDir()); c != nil || err != nil {
		t.Errorf("none: %+v, %v", c, err)
	}
}

// -f names the file, or a directory holding one; without it, the working
// directory's, when there is one.
func TestLocal(t *testing.T) {
	dir := t.TempDir()
	if c, err := Local(dir); c != nil || err == nil || !strings.Contains(err.Error(), "no waas.yaml") {
		t.Errorf("a directory without one: %+v, %v", c, err)
	}
	write(t, dir, "waas.yaml", "registry: r.example/x\nservices: { dir: services, catalog: services }\n")
	for _, path := range []string{dir, filepath.Join(dir, "waas.yaml")} {
		if c, err := Local(path); err != nil || c.Registry != "r.example/x" {
			t.Errorf("%s: %+v, %v", path, c, err)
		}
	}
	t.Chdir(dir)
	c, err := Local("")
	if err != nil || c.ServicesFile() != filepath.Join("services", "services") {
		t.Errorf("the working directory's: %+v, %v", c, err)
	}
	t.Chdir(t.TempDir())
	if c, err := Local(""); c != nil || err != nil {
		t.Errorf("none: %+v, %v", c, err)
	}
}

// deliver.signing loads as it is; what can't sign is refused when the
// file is read.
func TestSigning(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(write(t, dir, "waas.yaml", "deliver:\n  signing:\n    keyless: { enabled: true, identity: '^https://github.com/acme/' }\n    sbom: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Deliver.Signing; !*s.Keyless.Enabled || s.Keyless.Identity != "^https://github.com/acme/" || *s.SBOM || s.Key != "" {
		t.Errorf("signing %+v", s)
	}

	for content, want := range map[string]string{
		"deliver: { signing: { key: k, keyless: { enabled: true } } }":        "deliver.signing: sign with a key or keyless, not both",
		"deliver: { signing: { keyless: { enabled: true, identity: '(' } } }": "must be a regular expression",
		"deliver: { signing: { keyless: true } }":                             "line 1",
	} {
		if _, err := Load(write(t, dir, "bad.yaml", content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", content, err, want)
		}
	}
}
