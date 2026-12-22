package plan

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/intentd/waas/internal/command"
)

// With no services settings at all, a shared catalog in the GitOps repository
// gives a repository only its own services, and plan --build reads it from
// the gitops.repo named, not from the directory it runs in.
func TestPlan_Defaults(t *testing.T) {
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("git", "--version")) {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TOKEN", "t")
	dir := t.TempDir()
	origin, clone := filepath.Join(dir, "origin.git"), filepath.Join(dir, "clone")
	catalog := `{"services": [{"repository": "shop", "name": "api"}, {"repository": "other", "name": "billing"}]}`
	for _, c := range []command.Command{
		command.Args("git", "init", "-q", "--bare", "-b", "main", origin),
		command.Args("git", "clone", "-q", origin, clone),
		{Shell: "mkdir -p services && printf '%s' '" + catalog + "' > services/services.json", Dir: clone},
		command.Args("git", "-C", clone, "add", "."),
		command.Args("git", "-C", clone, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "seed"),
		command.Args("git", "-C", clone, "push", "-q", "origin", "HEAD:main"),
	} {
		if err := command.Exec(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(t.TempDir()) // a service repository: no services files here

	for name, args := range map[string][]string{
		"plan":         {"--offline", "--merged=true"},
		"plan --build": {"--build"},
	} {
		var out bytes.Buffer
		err := run(append([]string{"plan", "--ci", "plain", "--branch", "main", "--set", "repository.name=shop",
			"--set", "gitops.repo=" + origin}, args...), &out)
		if err != nil || !strings.Contains(out.String(), `"api"`) || strings.Contains(out.String(), `"billing"`) {
			t.Errorf("%s: %v\n%s", name, err, out.String())
		}
	}
}

// A plan where no service writes to GitOps needs neither GIT_TOKEN nor
// ARTIFACT_REGISTRY, and says so; one that writes still does.
func TestPlan_NoWritesNeedsNoCredentials(t *testing.T) {
	t.Setenv("GIT_TOKEN", "")
	t.Setenv("ARTIFACT_REGISTRY", "")
	t.Setenv("WAAS_MERGED", "true")
	t.Chdir(t.TempDir())
	plan := func(file string) (string, error) {
		path := filepath.Join(t.TempDir(), "s.json")
		if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := run([]string{"plan", "--ci", "plain", "--branch", "main", "--set", "repository.name=shop",
			"--set", "services.from=repository", "--set", "services.file=" + path}, &out)
		return out.String(), err
	}

	out, err := plan(`{"services": [{"name": "api", "write": false}, {"name": "web", "write": false}]}`)
	if err != nil || !strings.Contains(out, `"online": false`) || !strings.Contains(out, `"web"`) {
		t.Errorf("no writes: %v\n%s", err, out)
	}
	if _, err := plan(`{"services": [{"name": "api", "write": false}, {"name": "web"}]}`); err == nil {
		t.Error("a service that writes planned online with no credentials")
	}
}
