package promote

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type compare struct {
	files int
	err   error
	asked []string
}

func (c *compare) Changed(_ context.Context, from, to string, paths []string) (int, error) {
	c.asked = append([]string{from, to}, paths...)
	return c.files, c.err
}

func TestDecide(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		tag     string
		cmp     *compare
		promote bool
		reason  string
	}{
		"same code": {"build-4-sha-abc1234", &compare{}, true, "is the code being delivered"},
		"changed":   {"build-4-sha-abc1234", &compare{files: 3}, false, "(3 files): building"},
		"can't say": {"build-4-sha-abc1234", &compare{err: errors.New("403")}, false, "can't compare"},
		"no sha":    {"latest", &compare{}, false, "no promotable tag"},
		"no tag":    {"", &compare{}, false, "no promotable tag"},
	} {
		t.Run(name, func(t *testing.T) {
			d := Decide(ctx, "reg/api", tc.tag, "def5678", []string{"api"}, tc.cmp)
			if d.Promote != tc.promote || !strings.Contains(d.Reason, tc.reason) {
				t.Errorf("%+v", d)
			}
			if tc.promote && strings.Join(tc.cmp.asked, " ") != "abc1234 def5678 api" {
				t.Errorf("compared %v", tc.cmp.asked)
			}
		})
	}
}

func TestCommit(t *testing.T) {
	for tag, want := range map[string]string{
		"build-4-sha-abc1234": "abc1234",
		"18.7-system-trixie":  "",
		"latest":              "",
	} {
		if got := Commit(tag); got != want {
			t.Errorf("%s: %q", tag, got)
		}
	}
}
