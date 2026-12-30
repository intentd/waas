package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	ggcr "github.com/google/go-containerregistry/pkg/registry"

	"github.com/intentd/waas/internal/command"
	"github.com/intentd/waas/internal/registry"
)

func line(c command.Command) string { return strings.Join(c.Args, " ") }

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNew(t *testing.T) {
	for typ, want := range map[string]string{"dotnet": DotnetType, ".NET": DotnetType, "nx": NxType, "": NoneType, "none": NoneType, "python": "python"} {
		p, err := New(typ, Settings{Name: "web"})
		if err != nil || p.Type() != want {
			t.Errorf("New(%q) = %v, %v; want %s", typ, p, err, want)
		}
	}
	if _, err := New("nx", Settings{}); err == nil {
		t.Error("nx without its project's name: no error")
	}
	if p, _ := New("java", Settings{}); len(p.Commands()) != 0 || p.Toolchain().Image != "" {
		t.Error("a type without defaults runs something")
	}
}

// A type is a default image and default commands.
func TestDefaults(t *testing.T) {
	root := t.TempDir()
	p, _ := New("dotnet", Settings{Root: root, Version: "8.0.x", Service: "api-staging"})
	cmds := p.Commands()
	if len(cmds) != 1 || line(cmds[0]) != "dotnet restore" || cmds[0].Dir != root || cmds[0].Env["WAAS_SERVICE"] != "api-staging" {
		t.Errorf("dotnet: %v", cmds)
	}
	if got := p.Toolchain().Image; got != "mcr.microsoft.com/dotnet/sdk:8.0" {
		t.Errorf("dotnet image %s", got)
	}
	p, _ = New("nx", Settings{Root: root, Name: "web"})
	if cmds := p.Commands(); len(cmds) != 2 || line(cmds[0]) != "npm ci" || line(cmds[1]) != "npx nx build web" {
		t.Errorf("nx: %v", cmds)
	}
	if got := p.Toolchain().Image; got != "node:22" {
		t.Errorf("nx image %s", got)
	}
}

// run replaces the type's commands, as a test's run runs: sh -e -c, in
// the project's image, else the type's, else on the runner.
func TestScript(t *testing.T) {
	script := "npm ci --legacy-peer-deps\nnpx nx build web"
	p, err := New("nx", Settings{Run: script, Image: "mirror/node:24"})
	if err != nil {
		t.Fatal(err)
	}
	if cmds := p.Commands(); len(cmds) != 1 || !slices.Equal(cmds[0].Args, []string{"sh", "-e", "-c", script}) {
		t.Errorf("commands: %v", cmds)
	}
	if p.Toolchain().Image != "mirror/node:24" {
		t.Errorf("image %s", p.Toolchain().Image)
	}
	if p, _ := New("dotnet", Settings{Run: "make"}); p.Toolchain().Image != "mcr.microsoft.com/dotnet/sdk:9.0" {
		t.Errorf("the type's image: %s", p.Toolchain().Image)
	}
	if p, _ := New("", Settings{Run: "make"}); p.Toolchain().Image != "" || len(p.Commands()) != 1 {
		t.Errorf("no type: on the runner, %+v", p)
	}
}

func TestRun(t *testing.T) {
	root := t.TempDir()
	p, _ := New("nx", Settings{Root: root, Name: "web"})
	var ran []string
	defer command.Fake(func(c command.Command) command.Result {
		ran = append(ran, line(c))
		if strings.Contains(line(c), "nx build") {
			return command.Result{ExitCode: 1, Output: "\x1b[31mNX   Error: Cannot find module 'x'\x1b[0m\n"}
		}
		return command.Result{}
	})()
	var out strings.Builder
	err := Run(context.Background(), p, &out)
	if !strings.HasPrefix(out.String(), "▶ build (in node:22): npm ci\n") {
		t.Errorf("each command announced:\n%s", out.String())
	}
	var failed *Failed
	if !errors.As(err, &failed) || len(ran) != 2 || !strings.Contains(failed.Output, "Cannot find module") {
		t.Fatalf("failed build: %v after %v", err, ran)
	}
	if got := Excerpt(failed.Output); got != "NX   Error: Cannot find module 'x'" {
		t.Errorf("excerpt: %q", got)
	}
}

func TestImageCommands(t *testing.T) {
	i := Image{Ref: "reg/p/web:b-1", Dockerfile: "Dockerfile", Target: "api",
		BuildArgs: [][2]string{{"NX_PROJECT", "site"}, {"EXTRA", "1"}}, Secrets: []string{"id=github_token,env=TOKEN"}}

	got := i.Commands(true)
	if len(got) != 1 || line(got[0]) != "docker buildx build --push --progress=plain -t reg/p/web:b-1 -f Dockerfile --target api --build-arg NX_PROJECT=site --build-arg EXTRA=1 --secret id=github_token,env=TOKEN ." {
		t.Errorf("buildx: %v", got)
	}
	i.Load = true
	if got := i.Commands(true); !strings.HasPrefix(line(got[0]), "docker buildx build --load ") {
		t.Errorf("buildx load: %v", got)
	}
	if got := i.Commands(false); len(got) != 1 || got[0].Env["DOCKER_BUILDKIT"] != "1" {
		t.Errorf("docker load: %v", got)
	}
	i.Load = false
	got = i.Commands(false)
	if len(got) != 2 || !strings.HasPrefix(line(got[0]), "docker build -t reg/p/web:b-1 ") || line(got[1]) != "docker push reg/p/web:b-1" {
		t.Errorf("docker: %v", got)
	}
	if err := (Image{}).Build(context.Background(), true, io.Discard); err == nil {
		t.Error("no image: no error")
	}
}

func TestExcerpt(t *testing.T) {
	var log []string
	for i := 0; i < 80; i++ {
		log = append(log, "step")
	}
	if got := strings.Count(Excerpt(strings.Join(log, "\n")), "\n"); got != excerptLines-1 {
		t.Errorf("no error lines: %d lines kept", got+1)
	}
	log = append(log, "#9 ERROR: failed to solve: process did not complete", "done")
	if got := Excerpt(strings.Join(log, "\n")); got != "#9 ERROR: failed to solve: process did not complete" {
		t.Errorf("error lines: %q", got)
	}
}

// TestImageBuild builds and pushes a real image, with buildx and with plain
// docker, to a registry in memory. It runs where Docker does, as in CI.
func TestImageBuild(t *testing.T) {
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("docker", "info")) {
		t.Skip("docker not available")
	}
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\nARG NOTE\nCOPY note /note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, buildx := range []bool{true, false} {
		if buildx && !Buildx(ctx) {
			continue
		}
		ref := fmt.Sprintf("%s/shop/web:buildx-%t", host, buildx)
		i := Image{Ref: ref, Dockerfile: filepath.Join(dir, "Dockerfile"), Context: dir, BuildArgs: [][2]string{{"NOTE", "x"}}}
		if err := i.Build(ctx, buildx, io.Discard); err != nil {
			t.Fatalf("buildx %t: %v", buildx, err)
		}
		if ok, err := (registry.Remote{Insecure: true}).Exists(ctx, ref); err != nil || !ok {
			t.Errorf("buildx %t: pushed? %v, %v", buildx, ok, err)
		}
	}
}
