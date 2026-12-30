package policy

import (
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// ref is an image reference: its name in full (docker.io/library/nginx for
// nginx), and its tag and digest.
type ref struct {
	name, tag, digest string
}

// parseRef reads an image reference: [host/]path[:tag][@digest].
func parseRef(s string) ref {
	var r ref
	s, r.digest, _ = strings.Cut(s, "@")
	if i := strings.LastIndex(s, ":"); i > strings.LastIndex(s, "/") {
		s, r.tag = s[:i], s[i+1:]
	}
	r.name = normalize(s)
	return r
}

// normalize is name in full: Docker Hub's host, and its library/ for an
// official image.
func normalize(name string) string {
	first, rest, nested := strings.Cut(name, "/")
	if nested && isHost(first) {
		return name
	}
	if !nested {
		return "docker.io/library/" + name
	}
	return "docker.io/" + first + "/" + rest
}

// isHost says the first part of a name is a registry: it has a dot or a
// port, or is localhost.
func isHost(s string) bool {
	return strings.ContainsAny(s, ".:") || s == "localhost"
}

// matches says name, in full, is the image a allows: the same name, or
// under a's prefix when it ends in "/*".
func (a Allowed) matches(name string) bool {
	prefix, isPrefix := strings.CutSuffix(a.Image, "/*")
	if !isPrefix {
		return normalize(a.Image) == name
	}
	first, _, _ := strings.Cut(prefix, "/")
	if !isHost(first) {
		prefix = "docker.io/" + prefix
	}
	return strings.HasPrefix(name, prefix+"/")
}

// leadingVersion is the version a tag starts with: 8.0 of 8.0-alpine,
// 1.27.3 of v1.27.3-bookworm.
var leadingVersion = regexp.MustCompile(`^v?\d+(\.\d+){0,2}`)

// versionOf is the version tag starts with; nil when it starts with none.
func versionOf(tag string) *semver.Version {
	m := leadingVersion.FindString(tag)
	if m == "" {
		return nil
	}
	v, err := semver.NewVersion(m)
	if err != nil {
		return nil
	}
	return v
}
