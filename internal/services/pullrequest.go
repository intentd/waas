package services

import (
	"encoding/json"
	"fmt"
	"strings"
)

// A service that sets "pull_request" writes its image the same way, through
// a pull request (in GitLab, a merge request) into the GitOps branch rather
// than a push to it: what passed every check still waits for a person to
// merge it.
//
//	"pull_request": {
//	  "title": "{environment}: {app} to {image_tag}",
//	  "description": "Built from the shop repository."
//	}
//
// It is set in layers, as values is: an environment's
// (metadata.environments[].pull_request), the repository's, and the entry's
// own, each field over the one before; false on a layer writes directly
// again. {} takes the defaults. title and description are optional, and take
// the placeholders {app} (the values file's name), {environment}, {service}
// (the delivery name) and {image_tag}. The body is the description, then the
// delivery's summary, its image scan's findings included.
//
// A pull request writes, so it is refused beside write: false.

// PullRequest is how a service's write is proposed: its title and
// description, placeholders unfilled.
type PullRequest struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// DefaultPullRequestTitle is a pull request's title when no layer sets one:
// the delivery's commit message.
const DefaultPullRequestTitle = "{environment}: Update {service} to {image_tag}"

var pullRequestPlaceholders = map[string]bool{"{app}": true, "{environment}": true, "{service}": true, "{image_tag}": true}

// parsePullRequest reads the layer of "pull_request" at key of o: nil and
// off false when unset; off true for false; else the object, its title and
// description checked.
func parsePullRequest(o object, key string) (pr *PullRequest, off bool) {
	const want = "false, or an object of title and description"
	switch v := o.Raw(key).(type) {
	case nil:
		return nil, false
	case bool:
		if v {
			o.add("%s must be %s ({} for the defaults)", o.path(key), want)
		}
		return nil, !v
	case map[string]any:
		p, _ := o.Object(key, want)
		pr := &PullRequest{Title: p.Text("title"), Description: p.Text("description")}
		for _, f := range []struct{ key, s string }{{"title", pr.Title}, {"description", pr.Description}} {
			for _, ph := range placeholderRE.FindAllString(f.s, -1) {
				if !pullRequestPlaceholders[ph] {
					p.add("%s: %s is not a placeholder ({app}, {environment}, {service}, {image_tag})", p.path(f.key), ph)
				}
			}
		}
		if p.Has("title") && strings.TrimSpace(pr.Title) == "" {
			p.add("%s must not be empty: leave it out for the default", p.path("title"))
		}
		return pr, false
	default:
		o.add("%s must be %s", o.path(key), want)
		return nil, false
	}
}

// over is pr with layer laid on it, field by field; a layer that is off
// turns it off, and a layer set over nothing turns it on.
func (pr *PullRequest) over(layer *PullRequest, off bool) *PullRequest {
	switch {
	case off:
		return nil
	case layer == nil:
		return pr
	}
	out := PullRequest{}
	if pr != nil {
		out = *pr
	}
	if layer.Title != "" {
		out.Title = layer.Title
	}
	if layer.Description != "" {
		out.Description = layer.Description
	}
	return &out
}

// PullRequestFor is how e's write in env is proposed: env's pull_request,
// under e's own over its repository's (e as WithDefaults makes it); nil
// when it writes directly, or writes nothing.
func PullRequestFor(env Environment, e Entry) *PullRequest {
	if !e.Writes() {
		return nil
	}
	return e.EffectivePullRequestFor(env)
}

// EffectivePullRequestFor returns the effective pull request configuration for
// e in env, applying service, repository and environment precedence.
// A nil result means the service writes directly.
func (e Entry) EffectivePullRequestFor(env Environment) *PullRequest {
	layer, off := parsePullRequest(e.fields(), "pull_request")
	return env.PullRequest.over(layer, off)
}

// PullRequest is how the plan proposes the service's write; nil when it
// writes directly.
func (e Entry) PullRequest() (*PullRequest, error) {
	v, set := e[fieldProposal]
	if !set || v == nil {
		return nil, nil
	}
	var pr PullRequest
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &pr)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %s is not a pull request: {title, description}", fieldProposal, raw)
	}
	return &pr, nil
}

// Fill is pr with its placeholders filled, and the default title for none.
func (pr PullRequest) Fill(app, environment, service, imageTag string) PullRequest {
	r := strings.NewReplacer("{app}", app, "{environment}", environment, "{service}", service, "{image_tag}", imageTag)
	if pr.Title == "" {
		pr.Title = DefaultPullRequestTitle
	}
	return PullRequest{Title: r.Replace(pr.Title), Description: r.Replace(pr.Description)}
}
