// SPDX-License-Identifier: AGPL-3.0-only

package bloudmcp

import (
	"context"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSecrets implements configurator.AppSecretsProvider with an in-memory map,
// so the mint-and-publish flow can be observed.
type fakeSecrets struct {
	values map[string]string
	// writes counts SetAppSecret calls, so a test can assert a value is minted
	// once and then read back rather than regenerated.
	writes int
}

func newFakeSecrets() *fakeSecrets {
	return &fakeSecrets{values: map[string]string{}}
}

func (f *fakeSecrets) GenerateAppAdminPassword(string) (string, error) { return "", nil }
func (f *fakeSecrets) GetAppSecret(_, key string) string               { return f.values[key] }
func (f *fakeSecrets) SetAppSecret(_, key, value string) error {
	f.values[key] = value
	f.writes++
	return nil
}
func (f *fakeSecrets) SetAppContractValue(_, _, _, _ string) error { return nil }
func (f *fakeSecrets) GetAppContractValue(_, _, _ string) string   { return "" }
func (f *fakeSecrets) DeleteAppSecrets(string) error               { return nil }

// TestPreStartMintsTheBearerOnce asserts the idempotency rule the resync
// depends on: the first pass mints and stores the bearer, a second pass reads
// the stored value back instead of regenerating it.
func TestPreStartMintsTheBearerOnce(t *testing.T) {
	secrets := newFakeSecrets()
	c := NewConfigurator(configurator.Deps{Secrets: secrets})

	_, err := c.PreStart(context.Background(), nil)
	require.NoError(t, err)
	first := secrets.values["httpToken"]
	assert.NotEmpty(t, first)
	assert.Equal(t, 1, secrets.writes)

	_, err = c.PreStart(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, first, secrets.values["httpToken"], "the second pass reads the stored bearer")
	assert.Equal(t, 1, secrets.writes, "the bearer is minted once")
}

// TestPreStartWithoutAStoreIsANoOp covers the CLI and test mode where there is
// no secret store: a nil provider is not a failure.
func TestPreStartWithoutAStoreIsANoOp(t *testing.T) {
	c := NewConfigurator(configurator.Deps{})
	_, err := c.PreStart(context.Background(), nil)
	require.NoError(t, err)
}
