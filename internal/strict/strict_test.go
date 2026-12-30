package strict

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type testConfig struct {
	Name     string       `yaml:"name"`
	Enabled  bool         `yaml:"enabled"`
	Labels   []string     `yaml:"labels"`
	Database testDatabase `yaml:"database"`
}

type testDatabase struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

func TestUnmarshal(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    testConfig
		wantErr string
	}{
		{
			name: "valid YAML",
			input: `
name: example
enabled: true
labels:
  - one
  - two
database:
  host: localhost
  port: 5432
`,
			want: testConfig{
				Name:    "example",
				Enabled: true,
				Labels:  []string{"one", "two"},
				Database: testDatabase{
					Host: "localhost",
					Port: 5432,
				},
			},
		},
		{
			name: "valid JSON",
			input: `{
"name": "example",
"enabled": true,
"labels": ["one", "two"],
"database": {
	"host": "localhost",
	"port": 5432
}
}`,
			want: testConfig{
				Name:    "example",
				Enabled: true,
				Labels:  []string{"one", "two"},
				Database: testDatabase{
					Host: "localhost",
					Port: 5432,
				},
			},
		},
		{
			name: "unknown field",
			input: `
name: example
unknown: value
`,
			wantErr: "field unknown not found",
		},
		{
			name: "nested unknown field",
			input: `
database:
  host: localhost
  unknown: value
`,
			wantErr: "field unknown not found",
		},
		{
			name: "wrong value type",
			input: `
enabled: ok
`,
			wantErr: "cannot unmarshal",
		},
		{
			name: "multiple unknown fields",
			input: `
unknown: one
database:
  extra: two
`,
			wantErr: "field",
		},
		{
			name: "multiple documents",
			input: `
name: first
---
name: second
`,
			wantErr: "more than one document",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got testConfig
			err := Unmarshal([]byte(tt.input), &got)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Unmarshal() error = nil, want %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Unmarshal() error = %q, want it to contain %q", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("Unmarshal() error = %v, want nil", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Unmarshal() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

type inlineConfig struct {
	Name             string `yaml:"name"`
	testInlineFields `yaml:",inline"`
}

type testInlineFields struct {
	Region string `yaml:"region"`
}

func TestNode(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		out     any
		wantErr string
	}{
		{
			name: "valid nested object",
			input: `
name: example
database:
  host: localhost
  port: 5432
`,
			out: &testConfig{},
		},
		{
			name: "unknown top-level field",
			input: `
name: example
unknown: value
`,
			out:     &testConfig{},
			wantErr: "field unknown not found",
		},
		{
			name: "unknown nested field",
			input: `
database:
  host: localhost
  extra: value
`,
			out:     &testConfig{},
			wantErr: "field extra not found",
		},
		{
			name: "inline field",
			input: `
name: example
region: eu-west-1
`,
			out: &inlineConfig{},
		},
		{
			name: "unknown inline field",
			input: `
name: example
zone: eu-west-1
`,
			out:     &inlineConfig{},
			wantErr: "field zone not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var node yaml.Node
			if err := yaml.Unmarshal([]byte(tt.input), &node); err != nil {
				t.Fatal(err)
			}

			err := Node(node.Content[0], tt.out)

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Node() error = %v, want nil", err)
				}
				return
			}

			if err == nil {
				t.Fatalf("Node() error = nil, want %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Node() error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestUnknownFields(t *testing.T) {
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(`
name: example
unknown: value
database:
  extra: value
`), &node); err != nil {
		t.Fatal(err)
	}

	got := unknownFields(node.Content[0], reflect.TypeOf(testConfig{}))

	want := []string{
		"line 3: field unknown not found in type strict.testConfig",
		"line 5: field extra not found in type strict.testDatabase",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknownFields() = %#v, want %#v", got, want)
	}
}

func TestYamlFields(t *testing.T) {
	got := yamlFields(reflect.TypeOf(inlineConfig{}))

	want := map[string]reflect.Type{
		"name":   reflect.TypeOf(""),
		"region": reflect.TypeOf(""),
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("yamlFields() = %#v, want %#v", got, want)
	}
}

func TestProblems(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name: "valid",
			input: `
name: example
enabled: true
`,
		},
		{
			name: "unknown field",
			input: `
name: example
region: eu-west-1
`,
			want: []string{
				`line 3: unknown field "region"`,
			},
		},
		{
			name: "wrong value type",
			input: `
enabled:
  nested: value
`,
			want: []string{
				"line 3: expected true or false, got an object",
			},
		},
		{
			name: "multiple unknown fields",
			input: `
unknown: value
database:
  extra: value
`,
			want: []string{
				`line 2: unknown field "unknown"`,
				`line 4: unknown field "extra"`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Problems([]byte(tt.input), &testConfig{})

			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Problems() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestWordProblem(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{
			input: "line 4: field region not found in type strict.testConfig",
			want:  `line 4: unknown field "region"`,
		},
		{
			input: "line 7: cannot unmarshal !!seq into string",
			want:  "line 7: expected text, got a list",
		},
		{
			input: "line 8: cannot unmarshal !!map into bool",
			want:  "line 8: expected true or false, got an object",
		},
		{
			input: "some other error",
			want:  "some other error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := wordProblem(tt.input); got != tt.want {
				t.Fatalf("wordProblem() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestYamlKind(t *testing.T) {
	tests := []struct {
		tag  string
		want string
	}{
		{"!!map", "an object"},
		{"!!seq", "a list"},
		{"!!str", "text"},
		{"!!int", "a number"},
		{"!!float", "a number"},
		{"!!bool", "true or false"},
		{"!!null", "!!null"},
	}

	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			if got := yamlKind(tt.tag); got != tt.want {
				t.Fatalf("yamlKind(%q) = %q, want %q", tt.tag, got, tt.want)
			}
		})
	}
}

func TestGoKind(t *testing.T) {
	tests := []struct {
		typeName string
		want     string
	}{
		{"string", "text"},
		{"bool", "true or false"},
		{"[]string", "a list"},
		{"*string", "text"},
		{"*[]string", "a list"},
		{"int", "an object"},
		{"*testConfig", "an object"},
	}

	for _, tt := range tests {
		t.Run(tt.typeName, func(t *testing.T) {
			if got := goKind(tt.typeName); got != tt.want {
				t.Fatalf("goKind(%q) = %q, want %q", tt.typeName, got, tt.want)
			}
		})
	}
}
