package services

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/intentd/waas/internal/strict"
)

// Test is one of a service's tests, declared under "tests" on the service
// or its repository:
//
//	"tests": [
//	  { "name": "unit", "run": "go test ./..." },
//	  { "name": "smoke", "jig": "test/jig.yaml", "phase": "post_build", "continue_on_error": true },
//	  { "name": "policy", "jig": "policy/jig.yaml", "phase": "post_build",
//	    "checkout": { "repository": "acme/platform", "ref": "main", "token_env": "PLATFORM_TOKEN" } }
//	]
//
// A test runs a shell command (run) or a jig file (jig), never both. phase
// says when: pre_build (the default) before anything is built, post_build
// once the image is built and loaded but not yet pushed, so a failed test
// never publishes an image. directory and jig are paths from the
// repository's root; the test runs in directory, the root when unset.
// A run test runs in image: an image's reference, or "project" for the
// project's toolchain image. Without one, a pre_build test runs in the
// project's toolchain image and a post_build test on the runner, next to
// the built image; so does a project without a toolchain's. A jig test
// always runs on the runner. continue_on_error reports a failure without failing the delivery.
//
// checkout runs the test in another repository: it is cloned before the
// first test runs, and the test's run, jig and directory are from its root
// instead of the service's.
//
// A service's tests are laid over its repository's by name: a service test
// named like a repository test replaces it, and the rest are kept.
type Test struct {
	Name            string `json:"name"`
	Run             string `json:"run,omitempty"`
	Jig             string `json:"jig,omitempty"`
	Phase           Phase  `json:"phase"`
	Directory       string `json:"directory,omitempty"`
	Image           string `json:"image,omitempty"`
	ContinueOnError bool   `json:"continue_on_error,omitempty"`
	// Checkout is the repository the test runs in; nil, the service's.
	Checkout *Checkout `json:"checkout,omitempty"`
}

// Checkout is a repository a test runs in: repository, as owner/name on the
// CI's git host or a git URL, cloned at ref (a branch or a tag; default
// main) with the token in the environment variable token_env, when the
// repository needs one. The token is read when the test runs, never from
// the file.
type Checkout struct {
	Repository string `json:"repository"`
	Ref        string `json:"ref"`
	TokenEnv   string `json:"token_env,omitempty"`
}

// DefaultCheckoutRef is a checkout's ref when it names none.
const DefaultCheckoutRef = "main"

// Phase is when a test runs.
type Phase string

const (
	// PreBuild runs before anything is built.
	PreBuild Phase = "pre_build"
	// PostBuild runs on the built image, before it is pushed.
	PostBuild Phase = "post_build"
)

// Phases are the phases, in the order they run.
var Phases = []Phase{PreBuild, PostBuild}

// ProjectImage is a test's image when it runs in the project's toolchain
// image.
const ProjectImage = "project"

// parseTests reads the "tests" list at key of o; nil when it is unset.
func parseTests(o object, key string) []Test {
	return parseTestList(o.path(key), o.Raw(key), o.add)
}

// parseTestList reads a tests list at at (for messages).
func parseTestList(at string, v any, add func(string, ...any)) []Test {
	list, ok := listAt(at, v, "a list", add)
	if !ok {
		return nil
	}
	out := make([]Test, 0, len(list))
	seen := map[string]bool{}
	for i, it := range list {
		obj, ok := objectAt(fmt.Sprintf("%s[%d]", at, i), it, "an object", add)
		if !ok {
			continue
		}
		t, ok := parseTest(obj)
		if !ok {
			continue
		}
		if seen[t.Name] {
			add("%s: another test is named %q", obj.At, t.Name)
			continue
		}
		seen[t.Name] = true
		out = append(out, t)
	}
	return out
}

// parseTest reads one test, its phase defaulted; ok is false when it is
// unusable.
func parseTest(o object) (Test, bool) {
	problems := 0
	add := o.add
	o.add = func(format string, args ...any) {
		problems++
		add(format, args...)
	}
	bad := func(format string, args ...any) { o.add(o.At+": "+format, args...) }
	t := Test{
		Name:            o.Text("name"),
		Run:             o.Text("run"),
		Jig:             o.Text("jig"),
		Phase:           Phase(o.Text("phase")),
		Directory:       o.Text("directory"),
		Image:           o.Text("image"),
		ContinueOnError: o.Bool("continue_on_error"),
	}
	switch {
	case t.Name == "":
		bad("missing its name")
	case !segmentRE.MatchString(t.Name):
		bad("name %q: use letters, digits, _ and -", t.Name)
	}
	switch {
	case t.Run == "" && t.Jig == "":
		bad("set run (a command) or jig (a jig file)")
	case t.Run != "" && t.Jig != "":
		bad("set run or jig, not both")
	case t.Jig != "" && t.Image != "":
		bad("image is for run: a jig test runs on the runner")
	}
	if t.Phase == "" {
		t.Phase = PreBuild
	} else if !slices.Contains(Phases, t.Phase) {
		bad("phase %q: use %s or %s", t.Phase, PreBuild, PostBuild)
	}
	if o.Has("checkout") {
		t.Checkout = parseCheckout(o)
	}
	for key, p := range map[string]string{"jig": t.Jig, "directory": t.Directory} {
		if p == "" {
			continue
		}
		if err := checkRepoPath(p); err != nil {
			bad("%s: %v", key, err)
		}
	}
	return t, problems == 0
}

// parseCheckout reads a test's checkout, its ref defaulted; problems go to
// o.add.
func parseCheckout(o object) *Checkout {
	c, ok := o.Object("checkout", "an object of repository, ref and token_env")
	if !ok {
		return nil
	}
	out := &Checkout{Repository: c.Text("repository"), Ref: c.Text("ref"), TokenEnv: c.Text("token_env")}
	if out.Repository == "" {
		c.add("%s needs its repository: owner/name, or a git URL", c.At)
	}
	if out.Ref == "" {
		out.Ref = DefaultCheckoutRef
	}
	if out.TokenEnv != "" && !envNameRE.MatchString(out.TokenEnv) {
		c.add("%s: %q is not an environment variable's name", c.path("token_env"), out.TokenEnv)
	}
	return out
}

// checkRepoPath checks a path in the service's repository: relative and
// inside it.
func checkRepoPath(s string) error {
	if err := checkPath(s); err != nil {
		return fmt.Errorf("%q is not a relative path inside the repository of letters, digits, _, -, . and /", s)
	}
	return nil
}

// mergeTests lays over on base by name: over's test replaces base's of the
// same name, in base's place; the rest of over follow in their order.
func mergeTests(base, over []Test) []Test {
	out := make([]Test, 0, len(base)+len(over))
	used := map[string]bool{}
	for _, b := range base {
		if i := slices.IndexFunc(over, func(o Test) bool { return o.Name == b.Name }); i >= 0 {
			out = append(out, over[i])
			used[b.Name] = true
			continue
		}
		out = append(out, b)
	}
	for _, o := range over {
		if !used[o.Name] {
			out = append(out, o)
		}
	}
	return out
}

// TestsOf are e's tests as the file declares them. The file was checked
// when it was read, so a problem here is ignored.
func TestsOf(e Entry) []Test {
	return parseTests(e.fields(), "tests")
}

// ParseTests reads tests given as JSON, such as a plan entry's "tests".
// Empty or null is none.
func ParseTests(raw string) ([]Test, error) {
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, fmt.Errorf("tests are not JSON: %w", err)
	}
	var shape []testSchema
	if problems := strict.Problems([]byte(raw), &shape); len(problems) > 0 {
		return nil, &Invalid{Path: "tests", Problems: problems}
	}
	inv := &Invalid{Path: "tests"}
	out := parseTestList("tests", v, inv.add)
	if len(inv.Problems) > 0 {
		return nil, inv
	}
	return out, nil
}

// testsValue is tests as an entry holds them: decoded JSON, the shape the
// file's own fields have.
func testsValue(tests []Test) []any {
	raw, _ := json.Marshal(tests)
	var out []any
	_ = json.Unmarshal(raw, &out)
	return out
}
