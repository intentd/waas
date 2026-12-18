package plan

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// policyRepos writes a GitOps checkout whose services file has a policy
// allowing nginx alone (on_violation on), and a repository, the working
// directory, whose Dockerfile builds from node.
func policyRepos(t *testing.T, on string) string {
	t.Helper()
	gitops, repo := t.TempDir(), t.TempDir()
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(gitops, "services.yaml"), `
policy:
  on_violation: `+on+`
  base_images: { allow: [{ image: nginx }] }
repositories:
  shop: {}
services:
  - { repository: shop, name: web }
  - { repository: shop, name: api, build: { dockerfile: api/Dockerfile } }
`)
	write(filepath.Join(repo, "Dockerfile"), "FROM nginx:1.27\n")
	if err := os.Mkdir(filepath.Join(repo, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(repo, "api", "Dockerfile"), "FROM node:20\n")
	t.Chdir(repo)
	return gitops
}

func policyArgs(gitops string) []string {
	return []string{"plan", "--offline", "--set", "services.from=gitops", "--gitops-dir", gitops, "--set", "services.catalog=services",
		"--set", "repository.name=shop", "--branch", "main", "--merged", "true"}
}

// A warning is reported, counted in policy_warnings, and carried on its
// service in the plan; the plan goes ahead.
func TestPlan_PolicyWarns(t *testing.T) {
	gitops := policyRepos(t, "warn")
	got, summary := inGitHub(t, policyArgs(gitops)...)
	if got["policy_warnings"] != "1" || got["deliver"] != "true" {
		t.Errorf("outputs: policy_warnings %q, deliver %q", got["policy_warnings"], got["deliver"])
	}
	if !strings.Contains(summary, "### Policy") || !strings.Contains(summary, "api: api/Dockerfile:1 FROM node:20") {
		t.Errorf("summary:\n%s", summary)
	}
}

// A denial stops the whole run: web, which is allowed, doesn't deliver
// either.
func TestPlan_PolicyDenies(t *testing.T) {
	gitops := policyRepos(t, "deny")
	summary := filepath.Join(t.TempDir(), "summary")
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "out"))
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	err := run(policyArgs(gitops), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "the policy denies this run (1 denied") {
		t.Fatalf("err = %v", err)
	}
	raw, _ := os.ReadFile(summary)
	if !strings.Contains(string(raw), "❌ `base_images` api:") {
		t.Errorf("summary:\n%s", raw)
	}
}
