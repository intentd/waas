package dashboard

import (
	"strings"
	"testing"
)

func TestLive(t *testing.T) {
	l, ok := Live("Argo CD", "https://argo/{app}-{environment}/{service}", "staging", "environment/staging/legacy.yaml", "hangfire-dev")
	if !ok || l != (Link{Label: "Argo CD live deployment", Text: "legacy in staging", URL: "https://argo/legacy-staging/hangfire-dev"}) {
		t.Errorf("%+v", l)
	}
	if l, _ := Live("", "https://flux/{app}", "staging", "a.yml", "x"); l.Label != "Live deployment" || l.URL != "https://flux/a" {
		t.Errorf("no name: %+v", l)
	}
	for _, c := range [][2]string{{"", "a.yaml"}, {"https://argo", ""}} {
		if _, ok := Live("Argo CD", c[0], "staging", c[1], "x"); ok {
			t.Errorf("%q, %q: a link", c[0], c[1])
		}
	}
	if l := Deliveries("waas", "https://w", "api", "staging"); l.Label != "waas deliveries" || l.Text != "api in staging" {
		t.Errorf("%+v", l)
	}
}

// A link that isn't an address, as a masked URL is, is left out, and said.
func TestUsable(t *testing.T) {
	good := Link{Label: "waas deliveries", URL: "https://waas.acme.com/?service=a"}
	masked := Link{Label: "Argo CD live deployment", URL: "***/?environment=staging"}
	got, err := Usable([]Link{good, masked})
	if len(got) != 1 || got[0] != good || err == nil || !strings.Contains(err.Error(), "the Argo CD live deployment link was left out") {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := Usable(nil); got != nil || err != nil {
		t.Errorf("none: %+v, %v", got, err)
	}
}
