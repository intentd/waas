package deliver

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// Build has no registry, signer or Git: publishing anything would panic.
func TestBuildPublishesNothing(t *testing.T) {
	r, d, _ := setup(t, "old-tag")
	d.Registry, d.Signer, d.Git = nil, nil, nil
	res, err := Build(context.Background(), r, d)
	require.NoError(t, err)
	require.Equal(t, Built, res.Outcome)
}
