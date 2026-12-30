// Package metrics records each delivery: a Delivery is POSTed as JSON to
// an endpoint that keeps deliveries, signed in with an API key or the CI's
// OIDC token as Authorization: Bearer.
package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/intentd/waas/internal/notify"
	"github.com/intentd/waas/internal/policy"
)

// Delivery is one delivery of one service, as the endpoint receives it.
type Delivery struct {
	Environment string `json:"environment"`
	Service     string `json:"service"`
	// Status is success or failure.
	Status string `json:"status"`
	// Outcome is what the delivery did: built, promoted, imported, or
	// proposed in a pull request; "" when it didn't get that far.
	Outcome  string `json:"outcome,omitempty"`
	Duration int    `json:"duration_seconds"`
	// Timestamp is when it was recorded, UTC to the microsecond, no zone.
	Timestamp string `json:"timestamp"`
	// Commit is the commit's first seven characters.
	Commit  string `json:"commit_hash"`
	Author  string `json:"commit_author"`
	Message string `json:"commit_message"`
	// RunURL is the CI run's page.
	RunURL   string `json:"run_url"`
	ImageTag string `json:"image_tag"`
	// RunID is the CI's id of the run.
	RunID       string `json:"run_id"`
	TriggeredBy string `json:"triggered_by"`
	// Vulnerabilities are the image scan's findings, each with the
	// vulnerabilities it found; none when nothing was found or no image
	// was scanned.
	Vulnerabilities policy.Findings `json:"vulnerabilities,omitempty"`
}

// Fill sets d from a delivery's result r (waas deliver --result): its
// service, environment, status, image tag, duration and outcome.
func Fill(d *Delivery, r notify.Result) {
	d.Service, d.Environment, d.Status = r.Service, r.Environment, r.Status
	d.ImageTag, d.Duration, d.Outcome = r.Tag, r.Duration, r.Outcome
}

// Stamp is t as a Delivery's Timestamp.
func Stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000") }

// Short is commit's first seven characters.
func Short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// Recorder records a delivery.
type Recorder interface {
	Record(ctx context.Context, d Delivery) (Recorded, error)
}

// Recorded is what an endpoint answered a record with. URL, when it gives
// one, is where the delivery can be seen.
type Recorded struct {
	URL string `json:"url"`
}

var _ Recorder = API{}

// API is the endpoint at URL, signed in with Token: an API
// key or an OIDC token.
type API struct {
	URL, Token string
	// Client sends the request; nil is a client with a 30-second timeout.
	Client *http.Client
}

// Record POSTs d; any status but 2xx is an error holding the response. A
// JSON answer with a "url" is kept; any other answer is fine and gives none.
func (a API) Record(ctx context.Context, d Delivery) (Recorded, error) {
	var rec Recorded
	body, err := json.Marshal(d)
	if err != nil {
		return rec, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.URL, bytes.NewReader(body))
	if err != nil {
		return rec, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Token)
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return rec, fmt.Errorf("recording the delivery: %w", err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return rec, fmt.Errorf("recording the delivery: %s: %s", resp.Status, strings.TrimSpace(string(got[:min(len(got), 2048)])))
	}
	_ = json.Unmarshal(got, &rec)
	return rec, nil
}

// Link is where a recorded delivery d can be seen, or "" when nowhere:
// template, when set, filled from d ({service}, {environment}, {status},
// {image_tag}, {commit} and {run_id}, each escaped for a URL); else the URL
// the endpoint answered with.
func Link(template string, r Recorded, d Delivery) string {
	switch {
	case template != "":
		return strings.NewReplacer(
			"{service}", url.QueryEscape(d.Service),
			"{environment}", url.QueryEscape(d.Environment),
			"{status}", url.QueryEscape(d.Status),
			"{image_tag}", url.QueryEscape(d.ImageTag),
			"{commit}", url.QueryEscape(d.Commit),
			"{run_id}", url.QueryEscape(d.RunID),
		).Replace(template)
	case r.URL != "":
		return r.URL
	}
	return ""
}
