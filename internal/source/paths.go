package source

import (
	"errors"
	"path"
	"strings"
)

// A service's paths, as build.paths gives them: each a file or a directory,
// from the repository's root, or a glob of them ("*", "?" and "[…]" within
// a segment, "**" for any number of segments); "!" in front excludes. A
// directory, or a glob matching one, holds everything under it.
//
//	apps/booking, "!apps/booking/**/*.spec.ts", "!**/*.md"

// Match says file is one of paths: it matches some path included and none
// excluded. Paths that only exclude include every other file; none, every
// file.
func Match(file string, paths []string) bool {
	in := !Includes(paths)
	for _, p := range paths {
		if ex, ok := strings.CutPrefix(p, "!"); ok {
			if matches(file, ex) {
				return false
			}
		} else if !in {
			in = matches(file, p)
		}
	}
	return in
}

// CleanPath is p checked and cleaned: inside the repository, from its
// root, each segment a valid glob; "!" kept.
func CleanPath(p string) (string, error) {
	bang, rest := "", p
	if ex, ok := strings.CutPrefix(p, "!"); ok {
		bang, rest = "!", ex
	}
	clean := path.Clean(rest)
	if rest == "" || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("must be a path inside the repository, from its root")
	}
	for _, seg := range strings.Split(clean, "/") {
		if _, err := path.Match(seg, ""); err != nil {
			return "", errors.New("is not a valid glob")
		}
	}
	return bang + clean, nil
}

// Includes says some of paths isn't an exclusion.
func Includes(paths []string) bool {
	for _, p := range paths {
		if !strings.HasPrefix(p, "!") {
			return true
		}
	}
	return false
}

// matches says file is p, or under it.
func matches(file, p string) bool {
	if p == "." {
		return true
	}
	return glob(strings.Split(p, "/"), strings.Split(file, "/"))
}

// glob says the pattern's segments match the file's first ones: all of
// them, the file itself, or fewer, a directory it's under.
func glob(pat, file []string) bool {
	if len(pat) == 0 {
		return true
	}
	if pat[0] == "**" {
		for i := 0; i <= len(file); i++ {
			if glob(pat[1:], file[i:]) {
				return true
			}
		}
		return false
	}
	if len(file) == 0 {
		return false
	}
	ok, _ := path.Match(pat[0], file[0])
	return ok && glob(pat[1:], file[1:])
}
