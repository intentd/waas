package ci

import "testing"

func TestForgeFor(t *testing.T) {
	gh := GitHub{Getenv: func(k string) string {
		return map[string]string{"GITHUB_SERVER_URL": "https://ghe.acme.io", "GITHUB_API_URL": "https://ghe.acme.io/api/v3"}[k]
	}}
	gl := GitLab{Getenv: func(k string) string {
		return map[string]string{"CI_SERVER_HOST": "git.acme.io", "CI_API_V4_URL": "https://git.acme.io/api/v4"}[k]
	}}
	for _, tc := range []struct {
		c          Context
		host, want string
	}{
		{gh, "ghe.acme.io", "github https://ghe.acme.io/api/v3"},
		{gh, "github.com", "github https://api.github.com"},
		{gh, "gitlab.com", "gitlab https://gitlab.com/api/v4"},
		{gl, "git.acme.io", "gitlab https://git.acme.io/api/v4"},
		{&Plain{}, "github.com", "github https://api.github.com"},
	} {
		f, err := ForgeFor(tc.c, tc.host)
		if got := f.Name + " " + f.API; err != nil || got != tc.want {
			t.Errorf("%s on %s: %q %v, want %q", tc.host, tc.c.Name(), got, err, tc.want)
		}
	}
	if _, err := ForgeFor(gh, "git.acme.io"); err == nil {
		t.Error("a host of no known forge: want an error")
	}
}
