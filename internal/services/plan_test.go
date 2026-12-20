package services

import (
	"reflect"
	"testing"
)

// The job matrix holds what the plan adds, never what the file declares:
// a test's script stays out of the CI's outputs.
func TestPlan_JobMatrix(t *testing.T) {
	p := &Plan{Services: Entries{
		{"name": "a", "tests": []any{map[string]any{"name": "t", "run": "secret-looking text"}},
			"build": map[string]any{"args": map[string]any{"K": "v"}}, "action": "build", "next": "2", "delivery_name": "a-s"},
		{"name": "b", "action": "unchanged"},
	}}
	got := p.JobMatrix()
	want := []Entry{{"name": "a", "action": "build", "next": "2", "delivery_name": "a-s"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matrix = %v, want %v", got, want)
	}
}

func TestPlan_ResolveNeeds(t *testing.T) {
	tests := []struct {
		name     string
		services Entries
		want     map[string]*Needs
	}{
		{
			name: "keeps dependencies that need delivery",
			services: Entries{
				{"name": "api", "repository": "payments", "action": Build},
				{"name": "worker", "repository": "payments", "action": Promote},
				{"name": "web", "repository": "payments", "action": Build,
					"needs": map[string]any{
						"dependencies": map[string]any{
							"api":    map[string]any{"repository": "payments"},
							"worker": map[string]any{"repository": "payments"},
						},
						"delay":   "30s",
						"timeout": "5m",
					}},
			},
			want: map[string]*Needs{
				"web": {
					Dependencies: map[string]Dependency{
						"api":    {Repository: "payments"},
						"worker": {Repository: "payments"},
					},
					Delay:   "30s",
					Timeout: "5m",
				},
			},
		},
		{
			name: "removes unchanged dependencies",
			services: Entries{
				{"name": "api", "repository": "payments", "action": Unchanged},
				{"name": "worker", "repository": "payments", "action": Build},
				{"name": "web", "repository": "payments", "action": Build,
					"needs": map[string]any{
						"dependencies": map[string]any{
							"api":    map[string]any{"repository": "payments"},
							"worker": map[string]any{"repository": "payments"},
						},
						"delay":   "30s",
						"timeout": "5m",
					}},
			},
			want: map[string]*Needs{
				"web": {
					Dependencies: map[string]Dependency{
						"worker": {Repository: "payments"},
					},
					Delay:   "30s",
					Timeout: "5m",
				},
			},
		},
		{
			name: "removes dependencies absent from current plan",
			services: Entries{
				{"name": "api", "repository": "payments", "action": Build},
				{"name": "web", "repository": "payments", "action": Build,
					"needs": []any{"api", "worker"}},
			},
			want: map[string]*Needs{
				"web": {
					Dependencies: map[string]Dependency{
						"api": {},
					},
				},
			},
		},
		{
			name: "removes all unchanged dependencies",
			services: Entries{
				{"name": "api", "repository": "payments", "action": Unchanged},
				{"name": "worker", "repository": "payments", "action": Unchanged},
				{"name": "web", "repository": "payments", "action": Build,
					"needs": map[string]any{
						"dependencies": map[string]any{
							"api":    map[string]any{"repository": "payments"},
							"worker": map[string]any{"repository": "payments"},
						},
						"delay":   "30s",
						"timeout": "5m",
					}},
			},
			want: map[string]*Needs{
				"web": {
					Dependencies: map[string]Dependency{},
					Delay:        "30s",
					Timeout:      "5m",
				},
			},
		},
		{
			name: "supports shorthand needs",
			services: Entries{
				{"name": "api", "repository": "payments", "action": Build},
				{"name": "web", "repository": "payments", "action": Build,
					"needs": []any{"api"}},
			},
			want: map[string]*Needs{
				"web": {
					Dependencies: map[string]Dependency{
						"api": {},
					},
				},
			},
		},
		{
			name: "matches dependency by repository and name",
			services: Entries{
				{"name": "api", "repository": "other", "action": Build},
				{"name": "api", "repository": "payments", "action": Unchanged},
				{"name": "web", "repository": "payments", "action": Build,
					"needs": []any{"api"}},
			},
			want: map[string]*Needs{
				"web": {
					Dependencies: map[string]Dependency{},
				},
			},
		},
		{
			name: "leaves entries without needs unchanged",
			services: Entries{
				{"name": "api", "repository": "payments", "action": Build},
				{"name": "web", "repository": "payments", "action": Build},
			},
			want: map[string]*Needs{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Plan{Services: tt.services}
			p.ResolveNeeds()

			for _, e := range p.Services {
				want, ok := tt.want[e.Name()]
				if !ok {
					if _, exists := e[fieldNeeds]; exists {
						t.Errorf("%s: unexpected needs: %v", e.Name(), e[fieldNeeds])
					}
					continue
				}

				got, err := e.Needs()
				if err != nil {
					t.Fatalf("%s: Needs(): %v", e.Name(), err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s: needs = %+v, want %+v", e.Name(), got, want)
				}
			}
		})
	}
}
