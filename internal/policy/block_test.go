package policy

import "testing"

func TestBlock(t *testing.T) {
	rule := &BaseImageRule{Block: []Blocked{{Image: "node", Version: "< 22"}, {Image: "docker.io/bad/*"}}}
	for from, blocked := range map[string]bool{
		"node:20-alpine":  true,
		"node:22":         false,
		"node:latest":     true, // could be any version
		"node@sha256:abc": true,
		"bad/tool:1":      true,
		"nginx:1.27":      false,
	} {
		got := rule.check(Dockerfile{Path: "Dockerfile", Content: []byte("FROM " + from)}, nil)
		if (len(got) > 0) != blocked {
			t.Errorf("FROM %s: %q, want blocked %v", from, got, blocked)
		}
	}
}
