package source

import "testing"

func TestMatch(t *testing.T) {
	booking := []string{"apps/booking", "libs", "package.json", "!apps/booking/**/*.spec.ts", "!apps/booking/e2e", "!**/*.md"}
	for file, want := range map[string]bool{
		"apps/booking/src/main.ts":          true,
		"apps/booking/src/main.spec.ts":     false, // a test
		"apps/booking/e2e/flow.ts":          false, // the e2e directory
		"apps/booking/README.md":            false, // docs, anywhere
		"libs/ui/button.ts":                 true,
		"package.json":                      true,
		"apps/bookings/x.ts":                false, // a sibling that starts alike
		"apps/admin/src/main.ts":            false,
		"README.md":                         false,
		"apps/booking/src/spec.ts.snapshot": true,
	} {
		if Match(file, booking) != want {
			t.Errorf("%s: %v", file, !want)
		}
	}
	// Globs within segments, and a glob of directories holds what's under them.
	for file, want := range map[string]bool{
		"apps/x/src/a.ts": true,
		"apps/x/test/a":   false,
		"Dockerfile.prod": true,
	} {
		if Match(file, []string{"apps/*/src", "Dockerfile*"}) != want {
			t.Errorf("%s: %v", file, !want)
		}
	}
	if !Match("anything", nil) || !Match("a/b", []string{"."}) {
		t.Error("no paths, or the root: every file")
	}
	// Only exclusions: every other file.
	if !Match("src/main.go", []string{"!**/*.md"}) || Match("docs/a.md", []string{"!**/*.md"}) {
		t.Error("only exclusions")
	}
}

func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{
		"api/":              "api",
		"./libs//shared":    "libs/shared",
		"!api/**/*_test.go": "!api/**/*_test.go",
		"!./docs/":          "!docs",
	} {
		if got, err := CleanPath(in); err != nil || got != want {
			t.Errorf("%s: %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "!", "/etc", "../x", "!../x", "a/[b"} {
		if _, err := CleanPath(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	if Includes([]string{"!a", "!b"}) || !Includes([]string{"!a", "b"}) {
		t.Error("Includes")
	}
}
