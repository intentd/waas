package plan

import (
	"strings"
	"testing"

	"github.com/intentd/waas/internal/services"
)

// A service whose next image waits in an open pull request shows it, and
// the pull request; one that's simply unchanged, what it runs.
func TestChanges_Waiting(t *testing.T) {
	vault, redis := services.Entry{"name": "vault"}, services.Entry{"name": "redis"}
	vault.SetChange(services.Change{Action: services.Unchanged, Current: "vault:1.19.0", Next: "reg/vault:build-11-sha-a70028a",
		PullRequest: "https://github.com/acme/gitops/pull/109"})
	redis.SetChange(services.Change{Action: services.Unchanged, Current: "reg/redis:build-11-sha-a70028a", Next: "reg/redis:build-11-sha-a70028a"})
	p := &services.Plan{Name: "staging", Services: []services.Entry{vault, redis}}

	log := planChanges(p)
	for _, want := range []string{
		"= vault: vault:1.19.0 → reg/vault:build-11-sha-a70028a (unchanged, proposed: https://github.com/acme/gitops/pull/109)",
		"= redis: reg/redis:build-11-sha-a70028a (unchanged)",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	summary := changesSummary(p)
	if !strings.Contains(summary, "| [proposed](https://github.com/acme/gitops/pull/109) | `vault` | `vault:1.19.0` | `reg/vault:build-11-sha-a70028a` |") {
		t.Errorf("summary:\n%s", summary)
	}
}
