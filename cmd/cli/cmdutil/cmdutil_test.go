package cmdutil

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"

	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/services"
)

// testContext implements ci.Context for Fill.
type testContext struct {
	repository string
}

func (c testContext) Name() string              { return "plain" }
func (c testContext) Repository() string        { return c.repository }
func (c testContext) Slug() string              { return "" }
func (c testContext) Branch() string            { return "" }
func (c testContext) Commit() string            { return "" }
func (c testContext) Run() string               { return "" }
func (c testContext) Event() ci.Event           { return ci.Event{} }
func (c testContext) Output(...[2]string) error { return nil }
func (c testContext) Summary(string) error      { return nil }
func (c testContext) Annotate(ci.Level, string, string) error {
	return nil
}
func (c testContext) IDToken(context.Context, string) (string, error) {
	return "", nil
}
func (c testContext) Merged(context.Context) (bool, error) {
	return false, nil
}

var _ ci.Context = testContext{}

func TestFill(t *testing.T) {
	t.Run("fills repository when unset", func(t *testing.T) {
		r := &services.Request{}
		c := testContext{repository: "owner/repo"}

		Fill(r, c)

		if r.Repository != "owner/repo" {
			t.Fatalf("Repository = %q, want %q", r.Repository, "owner/repo")
		}
	})

	t.Run("preserves repository when set", func(t *testing.T) {
		r := &services.Request{Repository: "other/repo"}
		c := testContext{repository: "owner/repo"}

		Fill(r, c)

		if r.Repository != "other/repo" {
			t.Fatalf("Repository = %q, want %q", r.Repository, "other/repo")
		}
	})
}

func TestSourceOf(t *testing.T) {
	tests := []struct {
		name string
		m    services.Matrix
		want string
	}{
		{
			name: "without source",
			want: "the service name",
		},
		{
			name: "with source",
			m:    services.Matrix{Source: "services.yaml"},
			want: "services.yaml",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SourceOf(&tt.m); got != tt.want {
				t.Fatalf("SourceOf() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrintJSON(t *testing.T) {
	var b bytes.Buffer
	input := struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}{
		Name:  "waas",
		Count: 2,
	}

	if err := PrintJSON(&b, input); err != nil {
		t.Fatal(err)
	}

	want := "{\n  \"name\": \"waas\",\n  \"count\": 2\n}\n"
	if got := b.String(); got != want {
		t.Fatalf("PrintJSON() = %q, want %q", got, want)
	}
}

func TestWriteJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.json")
	input := map[string]string{"name": "waas"}

	if err := WriteJSON(path, input); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]string
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["name"] != "waas" {
		t.Fatalf("decoded JSON = %#v, want name waas", got)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Fatalf("file mode = %04o, want 0644", got)
	}
}

func TestCount(t *testing.T) {
	tests := []struct {
		n    int
		noun string
		want string
	}{
		{n: 0, noun: "service", want: "0 services"},
		{n: 1, noun: "service", want: "1 service"},
		{n: 3, noun: "service", want: "3 services"},
	}

	for _, tt := range tests {
		if got := Count(tt.n, tt.noun); got != tt.want {
			t.Errorf("Count(%d, %q) = %q, want %q", tt.n, tt.noun, got, tt.want)
		}
	}
}

func TestSettingsFlags(t *testing.T) {
	cmd := &cobra.Command{}
	SettingsFlags(cmd.Flags())

	file, err := cmd.Flags().GetString("file")
	if err != nil {
		t.Fatal(err)
	}
	if file != "" {
		t.Fatalf("file default = %q, want empty", file)
	}

	sets, err := cmd.Flags().GetStringArray("set")
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 0 {
		t.Fatalf("set default = %#v, want empty", sets)
	}
}

func TestLayers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "waas.yaml")

	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := &cobra.Command{}
	SettingsFlags(cmd.Flags())

	if err := cmd.Flags().Set("file", path); err != nil {
		t.Fatal(err)
	}

	layers, err := Layers(cmd)
	if err != nil {
		t.Fatal(err)
	}

	// Assert the result according to config.Layers' actual fields.
	_ = layers
}

// $WAAS_SET and $WAAS_FILE are the settings a CI with no inputs gives; --set
// wins over them.
func TestLayers_Environment(t *testing.T) {
	t.Setenv("WAAS_SET", "gitops.repo=acme/gitops\nregistry=ghcr.io/acme\n")
	cmd := &cobra.Command{}
	SettingsFlags(cmd.Flags())
	l, err := Layers(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if s := l.Merged(); s.GitOps.Repo != "acme/gitops" || s.Registry != "ghcr.io/acme" {
		t.Errorf("from the environment: %+v", s.GitOps)
	}
	if err := cmd.Flags().Set("set", "registry=docker.io/x"); err != nil {
		t.Fatal(err)
	}
	if l, err = Layers(cmd); err != nil || l.Merged().Registry != "docker.io/x" {
		t.Errorf("a flag over the environment: %v", err)
	}
}
