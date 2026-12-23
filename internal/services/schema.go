package services

import (
	"gopkg.in/yaml.v3"

	"github.com/intentd/waas/internal/strict"
)

// The services file's shape: every field it may set, decoded strictly, so
// that a misspelt or removed field is refused rather than ignored. A team's
// own fields go under extra, which waas carries and never reads.
type fileSchema struct {
	Metadata     *metadataSchema             `yaml:"metadata"`
	Repositories map[string]repositorySchema `yaml:"repositories"`
	Environments []environmentSchema         `yaml:"environments"`
	Services     []entrySchema               `yaml:"services"`
	Policy       *policySchema               `yaml:"policy"`
}

// blockSchema is a repository's own services file: how its services are made.
type blockSchema struct {
	Defaults *defaultsSchema `yaml:"defaults"`
	Services []entrySchema   `yaml:"services"`
}

// defaultsSchema is what a block's services have in common: only how an image
// is made.
type defaultsSchema struct {
	Project *projectSchema `yaml:"project"`
	Build   *buildSchema   `yaml:"build"`
	Tests   []testSchema   `yaml:"tests"`
	Extra   map[string]any `yaml:"extra"`
}

// policySchema is the platform's rules: see package policy.
type policySchema struct {
	OnViolation     string                 `yaml:"on_violation"`
	BaseImages      *baseImagesSchema      `yaml:"base_images"`
	ImageScan       *imageScanSchema       `yaml:"image_scan"`
	Blackout        *blackoutSchema        `yaml:"blackout"`
	DeliveryWindows *deliveryWindowsSchema `yaml:"delivery_windows"`
	Exceptions      []struct {
		Repository  string `yaml:"repository"`
		Service     string `yaml:"service"`
		Environment string `yaml:"environment"`
		Rule        string `yaml:"rule"`
		Reason      string `yaml:"reason"`
		Until       string `yaml:"until"`
	} `yaml:"exceptions"`
}

type ruleSchema struct {
	OnViolation  string `yaml:"on_violation"`
	Environments map[string]struct {
		OnViolation string `yaml:"on_violation"`
	} `yaml:"environments"`
	Services map[string]struct {
		OnViolation string `yaml:"on_violation"`
	} `yaml:"services"`
}

type imageScanSchema struct {
	ruleSchema    `yaml:",inline"`
	Trivy         string            `yaml:"trivy"`
	Severity      []string          `yaml:"severity"`
	IgnoreUnfixed bool              `yaml:"ignore_unfixed"`
	IgnoreFiles   map[string]string `yaml:"ignore_files"`
}

type baseImagesSchema struct {
	ruleSchema `yaml:",inline"`
	ByDigest   bool `yaml:"by_digest"`
	Block      []struct {
		Image   string `yaml:"image"`
		Version string `yaml:"version"`
	} `yaml:"block"`
	Allow []struct {
		Image    string `yaml:"image"`
		Version  string `yaml:"version"`
		ByDigest bool   `yaml:"by_digest"`
	} `yaml:"allow"`
}

type blackoutSchema struct {
	ruleSchema `yaml:",inline"`
	Dates      []struct {
		From  string `yaml:"from"`
		Until string `yaml:"until"`
	} `yaml:"dates"`
	Timezone string `yaml:"timezone"`
	Message  string `yaml:"message"`
}

type deliveryWindowsSchema struct {
	ruleSchema `yaml:",inline"`
	Windows    []deliveryWindowEntrySchema `yaml:"windows"`
}

type deliveryWindowEntrySchema struct {
	Schedule string `yaml:"schedule"`
	Duration string `yaml:"duration"`
	Timezone string `yaml:"timezone"`
	Message  string `yaml:"message"`
	Dates    []struct {
		From  string `yaml:"from"`
		Until string `yaml:"until"`
	} `yaml:"dates"`
}

type metadataSchema struct {
	Environments        []environmentSchema `yaml:"environments"`
	DefaultEnvironments []string            `yaml:"default_environments"`
	DeliverOn           *deliverOnSchema    `yaml:"deliver_on"`
	readerFields        `yaml:",inline"`
}

type environmentSchema struct {
	Name        string             `yaml:"name"`
	Branch      string             `yaml:"branch"`
	Domain      string             `yaml:"domain"`
	DeliverOn   *deliverOnSchema   `yaml:"deliver_on"`
	Values      *valuesSchema      `yaml:"values"`
	PullRequest *pullRequestSchema `yaml:"pull_request"`
	Registry    string             `yaml:"registry"`
}

// readerFields are for the people who read the file, and extra for a
// team's own: waas acts on neither.
type readerFields struct {
	Description any            `yaml:"description"`
	Notes       any            `yaml:"notes"`
	Maintainer  any            `yaml:"maintainer"`
	Requires    any            `yaml:"requires"`
	Extra       map[string]any `yaml:"extra"`
}

// serviceFields are what an entry and its repository's defaults both set.
type serviceFields struct {
	Environments []string           `yaml:"environments"`
	Project      *projectSchema     `yaml:"project"`
	Build        *buildSchema       `yaml:"build"`
	Image        bool               `yaml:"image"`
	Verify       *verifySchema      `yaml:"verify"`
	Write        *bool              `yaml:"write"`
	Registry     string             `yaml:"registry"`
	PullRequest  *pullRequestSchema `yaml:"pull_request"`
	Promote      *promoteSchema     `yaml:"promote"`
	Needs        *needsSchema       `yaml:"needs"`
	Tests        []testSchema       `yaml:"tests"`
	Values       *valuesSchema      `yaml:"values"`
	readerFields `yaml:",inline"`
}

// verifySchema is how an imported image's signature is checked: with a
// key, or keyless.
type verifySchema struct {
	Key     string `yaml:"key"`
	Keyless *struct {
		Identity string `yaml:"identity"`
		Issuer   string `yaml:"issuer"`
	} `yaml:"keyless"`
}

type buildSchema struct {
	Dockerfile string            `yaml:"dockerfile"`
	Target     string            `yaml:"target"`
	Context    string            `yaml:"context"`
	Args       map[string]string `yaml:"args"`
	Secrets    []secretSchema    `yaml:"secrets"`
	Paths      []string          `yaml:"paths"`
}

// secretSchema is a build secret: its id, from an environment variable or
// a file.
type secretSchema struct {
	ID  string `yaml:"id"`
	Env string `yaml:"env"`
	Src string `yaml:"src"`
}

// promoteSchema is false, or where the image is promoted from: checked
// when the file is read.
type promoteSchema struct {
	From    string `yaml:"from"`
	Service string `yaml:"service"`
	MaxAge  string `yaml:"max_age"`
}

// UnmarshalYAML takes false (checked when the file is read), or the object.
func (p *promoteSchema) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return nil
	}
	type plain promoteSchema
	return strict.Node(n, (*plain)(p))
}

type needsSchema struct {
	Dependencies []string `yaml:"dependencies"`
	Timeout      string   `yaml:"timeout,omitempty"`

	shorthand []string
}

// UnmarshalYAML takes a list of dependency names, or the full object.
func (n *needsSchema) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.SequenceNode {
		return node.Decode(&n.shorthand)
	}

	type plain needsSchema
	return strict.Node(node, (*plain)(n))
}

type entrySchema struct {
	Name          string `yaml:"name"`
	Repository    string `yaml:"repository"`
	serviceFields `yaml:",inline"`
}

type repositorySchema struct {
	Branches      map[string]string `yaml:"branches"`
	serviceFields `yaml:",inline"`
	Monorepo      *bool `yaml:"monorepo"`
}

type projectSchema struct {
	Type    string `yaml:"type"`
	Version string `yaml:"version"`
	Image   string `yaml:"image"`
	Name    string `yaml:"name"`
	Run     string `yaml:"run"`
}

// UnmarshalYAML takes the type alone, or the object.
func (p *projectSchema) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		p.Type = n.Value
		return nil
	}
	type plain projectSchema
	return strict.Node(n, (*plain)(p))
}

type deliverOnSchema struct {
	Merged  bool `yaml:"merged"`
	Message *struct {
		Contains   string `yaml:"contains"`
		StartsWith string `yaml:"starts_with"`
		Matches    string `yaml:"matches"`
	} `yaml:"message"`
}

// UnmarshalYAML takes a shorthand (merged, push: checked when the file is
// read), or the object of conditions.
func (d *deliverOnSchema) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return nil
	}
	type plain deliverOnSchema
	return strict.Node(n, (*plain)(d))
}

type valuesSchema struct {
	Path  string `yaml:"path"`
	Key   string `yaml:"key"`
	Image *struct {
		Tag        string `yaml:"tag"`
		Repository string `yaml:"repository"`
		Ref        string `yaml:"ref"`
		Digest     string `yaml:"digest"`
	} `yaml:"image"`
}

// pullRequestSchema is false (checked when the file is read), or the
// object.
type pullRequestSchema struct {
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
}

// UnmarshalYAML takes false (checked when the file is read), or the object.
func (p *pullRequestSchema) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return nil
	}
	type plain pullRequestSchema
	return strict.Node(n, (*plain)(p))
}

type testSchema struct {
	Name            string          `yaml:"name"`
	Run             string          `yaml:"run"`
	Jig             string          `yaml:"jig"`
	Phase           string          `yaml:"phase"`
	Directory       string          `yaml:"directory"`
	Image           string          `yaml:"image"`
	ContinueOnError bool            `yaml:"continue_on_error"`
	Checkout        *checkoutSchema `yaml:"checkout"`
}

// checkoutSchema is the repository a test runs in.
type checkoutSchema struct {
	Repository string `yaml:"repository"`
	Ref        string `yaml:"ref"`
	TokenEnv   string `yaml:"token_env"`
}

// checkSchema decodes raw strictly against fileSchema: every problem the
// decoder finds.
func checkSchema(raw []byte) []string {
	var f fileSchema
	return strict.Problems(raw, &f)
}
