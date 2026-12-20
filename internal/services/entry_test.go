package services

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestEntryAccessors(t *testing.T) {
	e := Entry{"name": "api", "repository": "shop", "kind": "web", "promote": false, "count": 3}
	if e.Name() != "api" || e.Repository() != "shop" || e.Text("kind") != "web" || e.Text("count") != "" || e.Text("none") != "" {
		t.Errorf("text: %v", e)
	}
	if _, on := e.Promotion(); on {
		t.Error("promote: false stops it")
	}
	if p, on := (Entry{}).Promotion(); !on || p != (Promotion{}) {
		t.Error("unset: the environment before, the same service")
	}
	from := Entry{"promote": map[string]any{"from": "qa", "service": "api-v2"}}
	if p, on := from.Promotion(); !on || p != (Promotion{From: "qa", Service: "api-v2"}) {
		t.Errorf("promote object: %+v", p)
	}
	b := Entry{"build": map[string]any{"dockerfile": "api/Dockerfile", "target": "run", "context": "api"}, "project": map[string]any{"type": "nx", "name": "web"}}
	if !reflect.DeepEqual(b.Build(), ImageBuild{Dockerfile: "api/Dockerfile", Target: "run", Context: "api"}) || b.Project().Name != "web" {
		t.Errorf("build %+v, project %+v", b.Build(), b.Project())
	}
	// Args sorted by key; secrets as docker takes them.
	b = Entry{"build": map[string]any{"args": map[string]any{"Z": "1", "A": "2"},
		"secrets": []any{map[string]any{"id": "npm", "env": "NPM_TOKEN"}, map[string]any{"id": "ca", "src": "certs/ca.pem"}}}}
	if got := b.Build(); !reflect.DeepEqual(got.Args, [][2]string{{"A", "2"}, {"Z", "1"}}) ||
		!reflect.DeepEqual(got.Secrets, []string{"id=npm,env=NPM_TOKEN", "id=ca,src=certs/ca.pem"}) {
		t.Errorf("args and secrets %+v", got)
	}
	if (Entry{}).Change() != (Change{}) || (Entry{}).Preflighted() {
		t.Error("an offline entry has no change")
	}
	c := Change{Action: Promote, Current: "build-1", Next: "build-2", Reason: "same code"}
	e.SetChange(c)
	e.SetPreflighted()
	if e.Change() != c || !e.Preflighted() {
		t.Errorf("set: %v", e)
	}
}

// A planned entry's targets read back the same from a plan file.
func TestEntryTargets(t *testing.T) {
	want := Target{Path: "environment/staging", Key: `."services"."api-s"`, Tag: `."services"."api-s"."tag"`}
	e := Entry{"gitops": want}
	if got, err := e.GitOps(); err != nil || got != want {
		t.Errorf("in process: %v, %v", got, err)
	}
	raw, _ := json.Marshal(e)
	var read Entry
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatal(err)
	}
	if got, err := read.GitOps(); err != nil || got != want {
		t.Errorf("from JSON: %v, %v", got, err)
	}
	if from, err := read.PromotesFrom(); from != nil || err != nil {
		t.Errorf("no promotion: %+v, %v", from, err)
	}

	// The promotion reads back the same from a plan file; one missing its
	// parts is an error.
	src := PromotionSource{Environment: "staging", DeliveryName: "api-s", GitOps: want}
	raw, _ = json.Marshal(Entry{"promotion": src})
	read = Entry{}
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatal(err)
	}
	if got, err := read.PromotesFrom(); err != nil || *got != src {
		t.Errorf("promotion from JSON: %+v, %v", got, err)
	}
	if _, err := (Entry{"promotion": map[string]any{"environment": "staging"}}).PromotesFrom(); err == nil {
		t.Error("a partial promotion: no error")
	}
}

func TestPlanWorkAndTotals(t *testing.T) {
	p := &Plan{Services: Entries{{"name": "a"}, {"name": "b"}}}
	if len(p.Work()) != 2 {
		t.Error("offline: every service is work")
	}
	p.Services[0].SetChange(Change{Action: Build})
	p.Services[1].SetChange(Change{Action: Unchanged})
	if w := p.Work(); len(w) != 1 || w[0].Name() != "a" {
		t.Errorf("work %v", w)
	}
	want := []Total{{Build, 1}, {Promote, 0}, {Unchanged, 1}}
	got := p.Totals()
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("totals %v", got)
		}
	}
	if Key("api", "s") != "api-s" || Key("api", "") != "api" {
		t.Error("key")
	}
}

func TestDeliveryNameWithoutDomain(t *testing.T) {
	f := &File{Services: []Entry{{"name": "api"}}}
	env := Environment{Name: "dev"}
	to, err := f.TargetFor(env, f.Services[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := `."services"."api"`; to.Key != want {
		t.Errorf("key without a domain = %s, want %s", to.Key, want)
	}
	to, err = f.TargetFor(Environment{Name: "live", Domain: "l"}, f.Services[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := `."services"."api-l"`; to.Key != want {
		t.Errorf("key with a domain = %s, want %s", to.Key, want)
	}
}

func TestPlanUnchanged(t *testing.T) {
	one := &Plan{Route: Route{Environment: Environment{Name: "staging"}}, Services: Entries{{"name": "airlinegds"}}}
	if got := one.Unchanged(); got != "airlinegds in staging runs this image already" {
		t.Errorf("one service: %q", got)
	}
	many := &Plan{Route: Route{Environment: Environment{Name: "staging"}}, Services: Entries{{"name": "a"}, {"name": "b"}}}
	if got := many.Unchanged(); got != "staging runs every image already" {
		t.Errorf("several: %q", got)
	}
}

func TestEntryNeeds(t *testing.T) {
	tests := []struct {
		name  string
		entry Entry
		want  *Needs
	}{
		{
			name:  "unset",
			entry: Entry{},
		},
		{
			name:  "shorthand",
			entry: Entry{"needs": []any{"api", "worker"}},
			want: &Needs{
				Dependencies: map[string]Dependency{
					"api":    {},
					"worker": {},
				},
			},
		},
		{
			name: "full",
			entry: Entry{"needs": map[string]any{
				"dependencies": map[string]any{
					"api":    map[string]any{"repository": "payments"},
					"worker": map[string]any{"repository": "payments"},
				},
				"delay":   "10s",
				"timeout": "5m",
			}},
			want: &Needs{
				Dependencies: map[string]Dependency{
					"api":    {Repository: "payments"},
					"worker": {Repository: "payments"},
				},
				Delay:   "10s",
				Timeout: "5m",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.entry.Needs()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Needs() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestEntry_SetNeeds(t *testing.T) {
	e := Entry{"name": "web"}

	e.SetNeeds(&Needs{
		Dependencies: map[string]Dependency{
			"api": {Repository: "payments"},
		},
		Delay:   "30s",
		Timeout: "5m",
	})

	got, err := e.Needs()
	if err != nil {
		t.Fatal(err)
	}

	want := &Needs{
		Dependencies: map[string]Dependency{
			"api": {Repository: "payments"},
		},
		Delay:   "30s",
		Timeout: "5m",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Needs() = %+v, want %+v", got, want)
	}

	e.SetNeeds(nil)
	if _, exists := e[fieldNeeds]; exists {
		t.Error("needs should be removed")
	}
}
