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
