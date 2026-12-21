package deliver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
)

func TestNeedsHasDeps(t *testing.T) {
	tests := []struct {
		name  string
		needs *Needs
		want  bool
	}{
		{"nil", nil, false},
		{"empty", &Needs{}, false},
		{"dependencies", &Needs{Dependencies: []Dependency{{Service: "api"}}}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.needs.HasDeps(); got != tt.want {
				t.Errorf("HasDeps() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveNeeds(t *testing.T) {
	entry := func() services.Entry {
		return services.Entry{
			"name":       "web",
			"repository": "shop",
			"needs": map[string]any{
				"dependencies": map[string]any{
					"api": map[string]any{},
				},
				"timeout": "5m",
			},
		}
	}

	plan := func() *services.Plan {
		target, err := gitops.DefaultTarget("api", "staging")
		if err != nil {
			panic(err)
		}

		return &services.Plan{
			Services: services.Entries{
				{
					"name":          "api",
					"repository":    "shop",
					"delivery_name": "api",
					"gitops":        target,
				},
			},
		}
	}

	t.Run("no dependencies does not require a plan", func(t *testing.T) {
		e := services.Entry{"name": "web"}

		got, err := (Request{}).ResolveNeeds(e, nil, "9")
		if err != nil {
			t.Fatal(err)
		}
		if got != nil {
			t.Errorf("ResolveNeeds() = %+v, want nil", got)
		}
	})

	t.Run("nil plan", func(t *testing.T) {
		_, err := (Request{}).ResolveNeeds(entry(), nil, "9")
		if err == nil || !strings.Contains(err.Error(), "without a plan") {
			t.Fatalf("error = %v, want nil-plan error", err)
		}
	})

	t.Run("missing dependency", func(t *testing.T) {
		p := &services.Plan{}

		_, err := (Request{}).ResolveNeeds(entry(), p, "9")
		if err == nil || !strings.Contains(err.Error(), `dependency "api"`) {
			t.Fatalf("error = %v, want missing dependency error", err)
		}
	})

	t.Run("preserves timeout", func(t *testing.T) {
		got, err := (Request{Commit: commit}).ResolveNeeds(entry(), plan(), "9")
		if err != nil {
			t.Fatal(err)
		}

		if got.Timeout != "5m" {
			t.Errorf("Timeout = %q, want %q", got.Timeout, "5m")
		}
		if len(got.Dependencies) != 1 {
			t.Fatalf("Dependencies = %d, want 1", len(got.Dependencies))
		}
	})

	t.Run("shorthand has no timeout", func(t *testing.T) {
		e := services.Entry{
			"name":       "web",
			"repository": "shop",
			"needs":      []any{"api"},
		}

		got, err := (Request{Commit: commit}).ResolveNeeds(e, plan(), "9")
		if err != nil {
			t.Fatal(err)
		}

		if got.Timeout != "" {
			t.Errorf("Timeout = %q, want empty", got.Timeout)
		}
		if len(got.Dependencies) != 1 {
			t.Fatalf("Dependencies = %d, want 1", len(got.Dependencies))
		}
	})
}

func needsRequest(t *testing.T, stagingTag string) (Request, Deps) {
	t.Helper()

	r, d, _ := setup(t, stagingTag)

	target, err := gitops.DefaultTarget("api-staging", "staging")
	if err != nil {
		t.Fatal(err)
	}

	r.Needs = &Needs{
		Dependencies: []Dependency{
			{
				Service: "api-staging",
				Target:  target,
				Tag:     stagingTag,
			},
		},
		Timeout: "1s",
	}

	return r, d
}

func writeStagingTags(t *testing.T, d Deps, tags map[string]string) {
	t.Helper()

	var body strings.Builder
	body.WriteString("services:\n")

	for service, tag := range tags {
		fmt.Fprintf(&body, "  %s:\n    tag: %s\n", service, tag)
	}

	path := filepath.Join(d.GitOpsDir, "environment", "staging", "backend.yaml")
	if err := os.WriteFile(path, []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWaitForNeeds(t *testing.T) {
	t.Run("no dependencies", func(t *testing.T) {
		start := time.Now()

		if err := waitForNeeds(context.Background(), Request{}, Deps{}); err != nil {
			t.Fatal(err)
		}

		if time.Since(start) > 100*time.Millisecond {
			t.Fatal("waitForNeeds did not return immediately")
		}
	})

	t.Run("dependency already delivered", func(t *testing.T) {
		r, d := needsRequest(t, tag)

		if err := waitForNeeds(context.Background(), r, d); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("dependency not yet delivered", func(t *testing.T) {
		r, d := needsRequest(t, "old-tag")
		r.Needs.Dependencies[0].Tag = tag
		r.Needs.Timeout = "20ms"

		err := waitForNeeds(context.Background(), r, d)
		if err == nil || !strings.Contains(err.Error(), "timed out waiting for dependencies") {
			t.Fatalf("error = %v, want dependency timeout", err)
		}
	})

	t.Run("dependency becomes available", func(t *testing.T) {
		r, d := needsRequest(t, "old-tag")
		r.Needs.Timeout = "15s"

		writeErr := make(chan error, 1)

		go func() {
			time.Sleep(100 * time.Millisecond)

			path := filepath.Join(d.GitOpsDir, "environment", "staging", "backend.yaml")
			body := "services:\n  api-staging:\n    tag: " + tag + "\n"
			writeErr <- os.WriteFile(path, []byte(body), 0o644)
		}()

		if err := waitForNeeds(context.Background(), r, d); err != nil {
			t.Fatal(err)
		}

		if err := <-writeErr; err != nil {
			t.Fatal(err)
		}
	})

	t.Run("multiple dependencies", func(t *testing.T) {
		r, d := needsRequest(t, tag)
		target, err := gitops.DefaultTarget("worker-staging", "staging")
		if err != nil {
			t.Fatal(err)
		}

		r.Needs.Dependencies = append(r.Needs.Dependencies, Dependency{
			Service: "worker-staging",
			Target:  target,
			Tag:     "worker-tag",
		})

		writeStagingTags(t, d, map[string]string{
			"api-staging":    tag,
			"worker-staging": "old-worker-tag",
		})

		r.Needs.Timeout = "20ms"

		err = waitForNeeds(context.Background(), r, d)
		if err == nil || !strings.Contains(err.Error(), "timed out waiting for dependencies") {
			t.Fatalf("error = %v, want dependency timeout", err)
		}
	})

	t.Run("cancellation during polling", func(t *testing.T) {
		r, d := needsRequest(t, "old-tag")
		r.Needs.Dependencies[0].Tag = tag
		r.Needs.Timeout = "5s"

		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		defer cancel()

		err := waitForNeeds(ctx, r, d)
		if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
			t.Fatalf("error = %v, want context cancellation", err)
		}
	})

	t.Run("dependency GitOps read failure", func(t *testing.T) {
		r, d := needsRequest(t, tag)
		r.Needs.Dependencies[0].Target = gitops.Target{}

		err := waitForNeeds(context.Background(), r, d)
		if err == nil || !strings.Contains(err.Error(), "read dependency") {
			t.Fatalf("error = %v, want dependency read error", err)
		}
	})

	t.Run("default timeout", func(t *testing.T) {
		r, d := needsRequest(t, tag)
		r.Needs.Timeout = ""

		// An omitted timeout uses the default rather than failing duration parsing.
		if err := waitForNeeds(context.Background(), r, d); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("invalid timeout", func(t *testing.T) {
		r, d := needsRequest(t, tag)
		r.Needs.Timeout = "invalid"

		err := waitForNeeds(context.Background(), r, d)
		if err == nil || !strings.Contains(err.Error(), "invalid timeout") {
			t.Fatalf("error = %v, want invalid-timeout error", err)
		}
	})

	t.Run("zero timeout", func(t *testing.T) {
		r, d := needsRequest(t, tag)
		r.Needs.Timeout = "0s"

		err := waitForNeeds(context.Background(), r, d)
		if err == nil || !strings.Contains(err.Error(), "timeout must be greater than zero") {
			t.Fatalf("error = %v, want positive-timeout error", err)
		}
	})

	t.Run("context cancellation", func(t *testing.T) {
		r, d := needsRequest(t, "old-tag")

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := waitForNeeds(ctx, r, d)
		if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
			t.Fatalf("error = %v, want context cancellation", err)
		}
	})
}
