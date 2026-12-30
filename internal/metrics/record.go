package metrics

import (
	"context"
	"time"

	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/config"
	"github.com/intentd/waas/internal/dashboard"
	"github.com/intentd/waas/internal/env"
)

// Settings are where deliveries are recorded and how waas signs in there.
type Settings struct {
	// URL is the endpoint each delivery is posted to, Name its name; ""
	// records nothing.
	URL, Name string
	// ServiceLink is where a recorded delivery can be seen, a template; ""
	// is the endpoint's answer.
	ServiceLink string
	// Key is the endpoint's key; "" sends the CI's OIDC token (IDToken
	// where the CI can't be asked for one).
	Key, IDToken string
}

// From is where waas.yaml's dashboards.deliveries records deliveries;
// nowhere when d doesn't say.
func From(d *config.Dashboards) Settings {
	if d == nil || d.Deliveries == nil {
		return Settings{}
	}
	v := d.Deliveries
	return Settings{URL: v.URL, Name: v.Name, ServiceLink: v.ServiceLink}
}

// WithSecrets is s signing in with $WAAS_API_KEY or $WAAS_API_ID_TOKEN.
func (s Settings) WithSecrets() Settings {
	s.Key, s.IDToken = env.Get(env.APIKey, ""), env.Get(env.APIIDToken, "")
	return s
}

// Record records d where s says, the run's commit, author, message and
// links filled in from c. It answers where the delivery can be seen, a
// link labelled with the endpoint's name; its URL is "" when nowhere.
// recorded is false when no endpoint is set.
func (s Settings) Record(ctx context.Context, c ci.Context, d Delivery) (link dashboard.Link, recorded bool, err error) {
	if s.URL == "" {
		return link, false, nil
	}
	token, err := ci.ApiToken(ctx, c, s.Key, s.IDToken)
	if err != nil {
		return link, false, err
	}
	e := c.Event()
	d.Timestamp = Stamp(time.Now())
	d.Commit = Short(c.Commit())
	d.Author, d.TriggeredBy, d.Message = e.Actor, e.Actor, e.Message
	d.RunURL, d.RunID = e.URL, e.RunID
	rec, err := API{URL: s.URL, Token: token}.Record(ctx, d)
	if err != nil {
		return link, false, err
	}
	return dashboard.Deliveries(s.Name, Link(s.ServiceLink, rec, d), d.Service, d.Environment), true, nil
}
