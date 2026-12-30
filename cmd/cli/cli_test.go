package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert/yaml"

	"github.com/intentd/waas/internal/policy"
)

// run runs the waas command with args, its output into stdout.
func run(args []string, stdout io.Writer) error {
	cmd := Command()
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(io.Discard)
	return cmd.Execute()
}

func TestPlain(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("WAAS_BRANCH", "main")
	file := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(file, []byte(`{"services": [{"name": "a"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd := Command()
	cmd.SetArgs([]string{"plan", "--offline", "--set", "services.from=repository", "--set", "services.file=" + file})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"name": "production"`) {
		t.Errorf("the branch from WAAS_BRANCH routes to production:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "## Plan") {
		t.Errorf("plain prints the summary:\n%s", stderr.String())
	}
	if err := run([]string{"plan", "--ci", "travis", "--set", "services.file=" + file}, io.Discard); err == nil || !strings.Contains(err.Error(), `unknown CI "travis"`) {
		t.Errorf("--ci travis: %v", err)
	}
}

// TestTemplatesParse reads every action, workflow and template waas ships as
// YAML: a file that doesn't parse fails every job that uses it, and only at
// run time.
func TestTemplatesParse(t *testing.T) {
	n := 0
	for _, root := range []string{"../../templates/github", "../../.github/workflows", "../../templates/gitlab", "../../examples"} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".yml") || strings.HasSuffix(path, ".yaml")) {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var doc any
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				t.Errorf("%s: %v", path, err)
			}
			n++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if n < 10 {
		t.Fatalf("only %d files read", n)
	}
}

// validate checks waas.yaml, and the services file it names; -f names a
// waas.yaml elsewhere, the argument a services file.
func TestValidate(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"waas.yaml":             "services: { dir: services, catalog: catalog }\n",
		"services/catalog.yaml": "services:\n  - name: a\n",
		"other.yaml":            "services:\n  - name: b\n  - name: c\n",
		"bad/waas.yaml":         "registrys: x\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"validate", "-f", dir}, &out); err != nil || !strings.Contains(out.String(), "1 service") {
		t.Errorf("by waas.yaml: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := run([]string{"validate", "-f", dir, filepath.Join(dir, "other")}, &out); err != nil || !strings.Contains(out.String(), "2 services") {
		t.Errorf("the argument wins: %v\n%s", err, out.String())
	}
	if err := run([]string{"validate", "-f", dir, "--set", "deliver.sign=x"}, io.Discard); err == nil || !strings.Contains(err.Error(), `unknown field "sign"`) {
		t.Errorf("a bad --set: %v", err)
	}
	if err := run([]string{"validate", "-f", filepath.Join(dir, "bad")}, io.Discard); err == nil || !strings.Contains(err.Error(), `unknown field "registrys"`) {
		t.Errorf("a bad waas.yaml: %v", err)
	}
}

// The images example's Dockerfiles are imports: one FROM each, with a tag.
func TestExampleImages(t *testing.T) {
	files, _ := filepath.Glob("../../examples/images/*/Dockerfile")
	if len(files) == 0 {
		t.Fatal("no Dockerfiles")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := policy.ImageOnly(raw, nil); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// validate checks the files in the working directory: in a GitOps repository
// its waas.yaml and catalog, in a service repository its block.
func TestValidate_WorkingDirectory(t *testing.T) {
	write := func(dir, name, body string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitops := t.TempDir()
	write(gitops, "waas.yaml", "registry: ghcr.io/acme\n")
	write(gitops, "services/services.yaml", "services:\n  - { repository: shop, name: api }\n  - { repository: shop, name: web }\n")
	t.Chdir(gitops)
	var out bytes.Buffer
	if err := run([]string{"validate"}, &out); err != nil || !strings.Contains(out.String(), "waas.yaml") || !strings.Contains(out.String(), "2 services") {
		t.Errorf("a GitOps repository: %v\n%s", err, out.String())
	}

	repo := t.TempDir()
	write(repo, "services.yaml", "defaults: { build: { paths: [libs] } }\nservices:\n  - { name: api }\n")
	t.Chdir(repo)
	out.Reset()
	if err := run([]string{"validate"}, &out); err != nil || !strings.Contains(out.String(), "a repository's block, 1 service") {
		t.Errorf("a repository's block: %v\n%s", err, out.String())
	}
	write(repo, "services.yaml", "services:\n  - { name: api, registry: docker.io/x }\n")
	if err := run([]string{"validate"}, io.Discard); err == nil || !strings.Contains(err.Error(), "registry is the platform's") {
		t.Errorf("a platform field in a block: %v", err)
	}
}
