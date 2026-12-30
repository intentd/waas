package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/intentd/waas/internal/strict"
)

// environments, repositories, services and policy can each be long, so each can be
// kept in a file of its own: written inline, or as an include of that file.
//
//	environments:
//	  include: environments.yaml
//
// or of several, joined in the order given:
//
//	services:
//	  include: [shop.yaml, billing.yaml]
//
// The path is from the directory of the file that says it, and stays inside
// it. The included file has only that section, as the file would:
//
//	# environments.yaml
//	environments:
//	  - { name: staging, branch: dev }
//
// A section is one or the other: an include isn't mixed with inline entries,
// and an included file doesn't include another. Lists are joined in order; maps
// are merged, and a key in two files is refused.

// includableSections are the sections of a services file that can be included.
var includableSections = []string{"environments", "repositories", "services", "policy"}

// includable is a section of the file's schema: its items, inline, or the
// path of the file that has them.
type includable[T any] struct {
	Items   T
	Include []string
}

// UnmarshalYAML reads the section as an include when it is exactly that.
func (s *includable[T]) UnmarshalYAML(n *yaml.Node) error {
	if paths, ok := includeOf(n); ok {
		s.Include = paths
		return nil
	}
	return strict.Node(n, &s.Items)
}

// includeOf is the path or paths of n, an object with only an include: a
// string, or a list of strings.
func includeOf(n *yaml.Node) ([]string, bool) {
	if n.Kind != yaml.MappingNode || len(n.Content) != 2 || n.Content[0].Value != "include" {
		return nil, false
	}
	v := n.Content[1]
	switch {
	case v.Kind == yaml.ScalarNode && v.Tag == "!!str":
		return []string{v.Value}, true
	case v.Kind == yaml.SequenceNode:
		paths := make([]string, 0, len(v.Content))
		for _, item := range v.Content {
			if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
				return nil, false
			}
			paths = append(paths, item.Value)
		}
		return paths, true
	}
	return nil, false
}

// includePaths is the paths section's value includes: it is an object with
// only an include, a string or a list of strings.
func includePaths(v any) ([]string, bool) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return nil, false
	}
	switch p := m["include"].(type) {
	case string:
		return []string{p}, true
	case []any:
		paths := make([]string, 0, len(p))
		for _, item := range p {
			path, ok := item.(string)
			if !ok {
				return nil, false
			}
			paths = append(paths, path)
		}
		return paths, true
	}
	return nil, false
}

// expandIncludes replaces each included section of doc, the file at path, by
// the content of its files, and says what is wrong with them: their shape, each
// problem with its line in its own file. Lists are joined in the order given;
// maps are merged, and a key in two files is a problem.
func expandIncludes(path string, doc map[string]any) []string {
	var problems []string
	for _, section := range includableSections {
		includes, ok := includePaths(doc[section])
		if !ok {
			continue
		}
		if len(includes) == 0 {
			problems = append(problems, fmt.Sprintf("%s.include: a path is needed", section))
			continue
		}
		var list []any
		merged := map[string]any{}
		from := map[string]string{}
		isMap, seen := false, map[string]bool{}
		for _, include := range includes {
			content, probs := includeFile(path, section, include)
			problems = append(problems, probs...)
			if len(probs) > 0 {
				continue
			}
			if seen[filepath.Clean(include)] {
				problems = append(problems, fmt.Sprintf("%s.include: %s is included twice", section, include))
				continue
			}
			seen[filepath.Clean(include)] = true
			switch c := content.(type) {
			case []any:
				list = append(list, c...)
			case map[string]any:
				isMap = true
				for key, value := range c {
					if other, dup := from[key]; dup {
						problems = append(problems, fmt.Sprintf("%s: %s is also in %s", include, key, other))
						continue
					}
					from[key], merged[key] = include, value
				}
			}
		}
		if isMap {
			doc[section] = merged
		} else {
			if list == nil {
				list = []any{}
			}
			doc[section] = list
		}
	}
	return problems
}

// includeFile reads one file included for section, from the file at path: its
// section's content, or what is wrong with it.
func includeFile(path, section, include string) (any, []string) {
	file, err := includedFile(path, include)
	if err != nil {
		return nil, []string{fmt.Sprintf("%s.include: %v", section, err)}
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, []string{fmt.Sprintf("%s.include: %v", section, err)}
	}
	var problems []string
	for _, p := range checkSchema(raw) {
		problems = append(problems, fmt.Sprintf("%s: %s", include, p))
	}
	sub, err := decode(FormatOf(file), raw)
	if err != nil {
		return nil, append(problems, fmt.Sprintf("%s: %v", include, err))
	}
	for key := range sub {
		if key != section {
			problems = append(problems, fmt.Sprintf("%s: has %s: an included file has only %s", include, key, section))
		}
	}
	if _, nested := includePaths(sub[section]); nested {
		return nil, append(problems, fmt.Sprintf("%s: %s can't include another file", include, section))
	}
	if sub[section] == nil {
		return nil, append(problems, fmt.Sprintf("%s: has no %s", include, section))
	}
	return sub[section], problems
}

// includedFile is include, from the directory of the file at path: a
// relative path that stays inside it.
func includedFile(path, include string) (string, error) {
	if include == "" {
		return "", fmt.Errorf("a path is needed")
	}
	if filepath.IsAbs(include) {
		return "", fmt.Errorf("%q is absolute: it is from this file's directory", include)
	}
	clean := filepath.Clean(include)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q leaves this file's directory", include)
	}
	return filepath.Join(filepath.Dir(path), clean), nil
}
