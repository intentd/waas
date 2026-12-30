package policy

import (
	"errors"
	"strings"
	"testing"
)

func TestByDigest(t *testing.T) {
	no := false
	rule := &BaseImageRule{ByDigest: true, Allow: []Allowed{{Image: "nginx"}, {Image: "alpine", ByDigest: &no}}}
	found := func(string) (string, error) { return "sha256:abc", nil }
	lost := func(string) (string, error) { return "", errors.New("offline") }
	for _, tt := range []struct {
		from, want string
		digest     func(string) (string, error)
	}{
		{"nginx:1.27", "write nginx:1.27@sha256:abc", found},
		{"nginx:1.27", "couldn't be read", lost},
		{"nginx:1.27@sha256:abc", "", found},
		{"alpine:3", "", found},
		{"redis:7", "not an allowed", found},
	} {
		got := strings.Join(rule.check(Dockerfile{Path: "Dockerfile", Content: []byte("FROM " + tt.from)}, tt.digest), "\n")
		if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("FROM %s: %q, want %q", tt.from, got, tt.want)
		}
	}
}
