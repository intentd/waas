package services

import (
	"encoding/json"
	"fmt"

	"github.com/intentd/waas/internal/policy"
)

// Entry is one service as the file declares it: a map, so that it reaches
// the plan as written, "extra" included. What waas reads and writes itself
// goes through the methods here.
type Entry map[string]any
type Entries []Entry

// Name is what the service delivers as.
func (e Entry) Name() string { return e.Text("name") }

// Repository is the repository the service is built from, "" when unset.
func (e Entry) Repository() string { return e.Text("repository") }

// Text is the text field key, "" when it isn't set or isn't text.
func (e Entry) Text(key string) string { return e.fields().Text(key) }

// fields reads the entry's fields, checked when the file was read.
func (e Entry) fields() object { return fields("service", e) }

// Monorepo reports whether the repository is configured as a monorepo.
// An omitted setting defaults to true.
func (e Entry) Monorepo() bool {
	v, ok := e["monorepo"].(bool)
	return !ok || v
}

// What a plan adds to each entry.
const (
	fieldDeliveryName = "delivery_name"
	fieldPromotion    = "promotion"
	fieldNeeds        = "needs"
	fieldGitOps       = "gitops"
	fieldProposal     = "proposal"
	fieldAction       = "action"
	fieldCurrent      = "current"
	fieldNext         = "next"
	fieldReason       = "reason"
	fieldWaiting      = "pull_request_url"
	fieldPreflight    = "preflight"
	fieldPolicy       = "policy"
)

// planFields are the fields a plan adds to an entry.
var planFields = []string{fieldDeliveryName, fieldPromotion, fieldNeeds, fieldGitOps, fieldProposal, fieldAction,
	fieldCurrent, fieldNext, fieldReason, fieldWaiting, fieldPreflight, fieldPolicy}

// DeliveryName is the service's values key and image name in the plan's
// environment (Key), "" before planning.
func (e Entry) DeliveryName() string { return e.Text(fieldDeliveryName) }

// GitOps is where the service's image is written in the plan's environment.
func (e Entry) GitOps() (Target, error) { return targetOf(e[fieldGitOps]) }

// PromotionSource is where a planned service's image may be promoted from:
// the environment, the service's delivery name there, and where its image
// is read there.
type PromotionSource struct {
	Environment  string `json:"environment"`
	DeliveryName string `json:"delivery_name"`
	GitOps       Target `json:"gitops"`
}

// PromotesFrom is where the plan promotes the service from; nil when it
// promotes from nowhere.
func (e Entry) PromotesFrom() (*PromotionSource, error) {
	v, set := e[fieldPromotion]
	if !set || v == nil {
		return nil, nil
	}
	var src PromotionSource
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &src)
	}
	if err != nil || src.Environment == "" || src.DeliveryName == "" || src.GitOps.Path == "" {
		return nil, fmt.Errorf("%s: %s is not a promotion source: {environment, delivery_name, gitops}", fieldPromotion, raw)
	}
	return &src, nil
}

// promotes says the plan promotes the service from somewhere.
func (e Entry) promotes() bool { return e[fieldPromotion] != nil }

// Needs describes the services that must be delivered before this
// service can be delivered.
type Needs struct {
	Dependencies map[string]Dependency `json:"dependencies"`
	Timeout      string                `json:"timeout,omitempty"`
}

// Dependency identifies a service required before delivery.
type Dependency struct {
	Repository string `json:"repository,omitempty"`
}

// HasNeeds reports whether the service has delivery dependencies.
func (e Entry) HasNeeds() bool {
	needs, _ := e.Needs()
	return needs != nil && len(needs.Dependencies) > 0
}

// HasDeps reports whether any delivery dependencies remain.
func (n *Needs) HasDeps() bool {
	return n != nil && len(n.Dependencies) > 0
}

// Needs is the services this entry needs delivered before its own delivery.
func (e Entry) Needs() (*Needs, []error) {
	v, ok := e[fieldNeeds]
	if !ok || v == nil {
		return nil, nil
	}

	needs := &Needs{
		Dependencies: make(map[string]Dependency),
	}
	var errs []error

	switch v := v.(type) {
	case []any:
		// Shorthand: needs: [api, worker]
		for i, dependency := range v {
			name, ok := dependency.(string)
			if !ok {
				errs = append(errs, fmt.Errorf("needs[%d] must be a string", i))
				continue
			}

			if err := addDependency(needs.Dependencies, name); err != nil {
				errs = append(errs, err)
			}
		}

	case map[string]any:
		// Full form: needs: { dependencies: [] ..., timeout: ... }
		if raw, ok := v["dependencies"]; ok && raw != nil {
			switch dependencies := raw.(type) {
			case []any:
				// Shorthand dependencies inside the full form.
				for i, dependency := range dependencies {
					name, ok := dependency.(string)
					if !ok {
						errs = append(errs, fmt.Errorf(
							"needs.dependencies[%d] must be a string", i,
						))
						continue
					}

					if err := addDependency(needs.Dependencies, name); err != nil {
						errs = append(errs, err)
					}
				}

			default:
				data, err := json.Marshal(dependencies)
				if err != nil {
					errs = append(errs, fmt.Errorf(
						"needs.dependencies is not valid: %w", err,
					))
					break
				}

				if err := json.Unmarshal(data, &needs.Dependencies); err != nil {
					errs = append(errs, fmt.Errorf(
						"needs.dependencies is not valid: %w", err,
					))
				}
			}
		}

		if timeout, ok := v["timeout"].(string); ok {
			needs.Timeout = timeout
		}

	default:
		errs = append(errs, fmt.Errorf("needs must be a list or an object"))
		return nil, errs
	}

	return needs, errs
}

func addDependency(dependencies map[string]Dependency, name string) error {
	if _, exists := dependencies[name]; exists {
		return fmt.Errorf("duplicate dependency %q", name)
	}

	dependencies[name] = Dependency{}
	return nil
}

// SetNeeds sets the effective delivery dependencies for this plan entry.
func (e Entry) SetNeeds(needs *Needs) {
	if needs == nil {
		delete(e, fieldNeeds)
		return
	}

	value := map[string]any{
		"dependencies": needs.Dependencies,
	}
	if needs.Timeout != "" {
		value["timeout"] = needs.Timeout
	}

	e[fieldNeeds] = value
}

// Change is what an online plan found a service will do.
type Change struct {
	// Action is Unchanged, Promote or Build.
	Action string `json:"action"`
	// Current is what its values hold now, as written; "" for nothing.
	Current string `json:"current"`
	// Next is what they will hold.
	Next string `json:"next"`
	// Reason is why it promotes, or why it doesn't when it could.
	Reason string `json:"reason,omitempty"`
	// PullRequest is the open pull request that proposes Next already, for
	// an Unchanged service written through one; "" for none.
	PullRequest string `json:"pull_request_url,omitempty"`
}

var _ fmt.Stringer = Change{}

// String is the change as a log shows it: build: <current> → <next>.
func (c Change) String() string {
	now := c.Current
	if now == "" {
		now = "nothing"
	}
	if c.Action == Unchanged {
		return Unchanged + ": " + now
	}
	return c.Action + ": " + now + " → " + c.Next
}

// Change is what an online plan wrote; the zero Change for an offline one.
func (e Entry) Change() Change {
	return Change{Action: e.Text(fieldAction), Current: e.Text(fieldCurrent), Next: e.Text(fieldNext), Reason: e.Text(fieldReason),
		PullRequest: e.Text(fieldWaiting)}
}

// SetChange records what the service will do.
func (e Entry) SetChange(c Change) {
	e[fieldAction], e[fieldCurrent], e[fieldNext] = c.Action, c.Current, c.Next
	if c.Reason != "" {
		e[fieldReason] = c.Reason
	}
	if c.PullRequest != "" {
		e[fieldWaiting] = c.PullRequest
	}
}

// Preflighted says the plan checked the service's pushes.
func (e Entry) Preflighted() bool { return e.fields().Bool(fieldPreflight) }

// SetPreflighted records that the plan checked them.
func (e Entry) SetPreflighted() { e[fieldPreflight] = true }

// Findings are what the policy found of the service's delivery.
func (e Entry) Findings() []policy.Finding {
	var out []policy.Finding
	raw, err := json.Marshal(e[fieldPolicy])
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// SetFindings records them; none, nothing.
func (e Entry) SetFindings(fs []policy.Finding) {
	if len(fs) > 0 {
		e[fieldPolicy] = fs
	}
}

// targetOf is a target as PlanPush sets it, or read back from JSON (a plan
// file): either way, through its JSON.
func targetOf(v any) (Target, error) {
	var t Target
	raw, err := json.Marshal(v)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(raw, &t); err != nil || t.Path == "" {
		return t, fmt.Errorf("%s is not a target", raw)
	}
	return t, nil
}
