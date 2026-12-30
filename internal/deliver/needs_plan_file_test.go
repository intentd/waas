package deliver

import (
	"encoding/json"
	"testing"

	"github.com/intentd/waas/internal/gitops"
	"github.com/intentd/waas/internal/services"
	"github.com/stretchr/testify/require"
)

// deliver reads its plan from a file, so needs must resolve from one.
func TestResolveNeedsFromPlanFile(t *testing.T) {
	target, err := gitops.DefaultTarget("api", "staging")
	require.NoError(t, err)
	raw, err := json.Marshal(&services.Plan{Services: services.Entries{
		{"name": "api", "repository": "shop", "delivery_name": "api", "gitops": target}}})
	require.NoError(t, err)
	var p services.Plan
	require.NoError(t, json.Unmarshal(raw, &p))

	e := services.Entry{"name": "web", "repository": "shop", "needs": []any{"api"}}
	needs, err := (Request{Commit: "0123456789abcdef"}).ResolveNeeds(e, &p, "9")
	require.NoError(t, err)
	require.Len(t, needs.Dependencies, 1)
}
