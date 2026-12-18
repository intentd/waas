package ci

import (
	"fmt"
	neturl "net/url"
	"strings"
)

// Forge is where a repository on host is hosted, for its API: github or
// gitlab, and the API's address.
type Forge struct {
	Name string
	API  string
}

// ForgeFor is the forge of a repository on host: the CI's own when host is
// its server (GITHUB_SERVER_URL and GITHUB_API_URL; CI_SERVER_HOST and
// CI_API_V4_URL), else github.com's or gitlab.com's. A host none of them is
// can't be told: an error.
func ForgeFor(c Context, host string) (Forge, error) {
	switch g := c.(type) {
	case GitHub:
		if u, err := neturl.Parse(g.env("GITHUB_SERVER_URL")); err == nil && u.Host != "" && u.Host == host {
			api := g.env("GITHUB_API_URL")
			if api == "" {
				api = "https://api.github.com"
			}
			return Forge{Name: GitHubName, API: strings.TrimSuffix(api, "/")}, nil
		}
	case GitLab:
		if h, api := g.env("CI_SERVER_HOST"), g.env("CI_API_V4_URL"); h != "" && h == host && api != "" {
			return Forge{Name: GitLabName, API: strings.TrimSuffix(api, "/")}, nil
		}
	}
	switch host {
	case "github.com":
		return Forge{Name: GitHubName, API: "https://api.github.com"}, nil
	case "gitlab.com":
		return Forge{Name: GitLabName, API: "https://gitlab.com/api/v4"}, nil
	}
	return Forge{}, fmt.Errorf("%s is neither github.com nor gitlab.com, nor this CI's own server: no API to open a pull request with", host)
}
