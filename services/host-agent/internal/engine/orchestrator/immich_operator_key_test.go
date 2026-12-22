// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// immichWrapper builds the immich-mcp consumer the way its metadata.yaml
// declares it: one required appApi credential, one compatible provider.
func immichWrapper() *catalog.App {
	return consumerApp("immich-mcp", "appApi", catalog.Integration{
		Required: true,
		Requires: requires("password"),
	}, "immich")
}

// immichProvider builds the Immich catalog entry the way its metadata.yaml
// declares it: one appApi offer carrying the `password` secret.
func immichProvider() *catalog.App {
	return providerApp("immich", 2283, "appApi", catalog.ContractProvides{Secrets: []string{"password"}})
}

// The operator's stored key wins over the key Bloud minted from the bootstrap
// admin. The minted key belongs to an account that owns no photos, so Immich
// answers every asset read with an empty result for it; the operator's key
// belongs to the account that does.
func TestAppApiBinding_StoredOperatorKeyWins(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "immich-mcp", nil)
	install(t, appStore, "immich", nil)

	orch, secrets := bindingsOrchestrator(t, appStore, immichWrapper(), immichProvider())
	secrets.publish("immich", "password", "minted-bootstrap-admin-key")
	require.NoError(t, orch.settings.Set(store.SettingImmichAPIKey, "operator-key"))

	out := orch.buildIntegrations("immich-mcp", immichWrapper())
	require.Len(t, out.AppAPIs, 1)
	assert.Equal(t, "operator-key", out.AppAPIs[0].Password.String(),
		"the stored operator key replaces the minted key in the binding")
	assert.True(t, out.AppAPIs[0].Installed)
}

// With no stored key the minted companion key stays in force. The mint is the
// fallback, not a thing the operator key retires.
func TestAppApiBinding_NoStoredKeyUsesTheMintedKey(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "immich-mcp", nil)
	install(t, appStore, "immich", nil)

	orch, secrets := bindingsOrchestrator(t, appStore, immichWrapper(), immichProvider())
	secrets.publish("immich", "password", "minted-bootstrap-admin-key")

	out := orch.buildIntegrations("immich-mcp", immichWrapper())
	require.Len(t, out.AppAPIs, 1)
	assert.Equal(t, "minted-bootstrap-admin-key", out.AppAPIs[0].Password.String())
}

// A read failure falls back to the published secret. The binding still carries
// a credential; the WARN is the only signal, and a settings outage must not
// leave the wrapper without one.
func TestAppApiBinding_SettingsReadFailureFallsBack(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "immich-mcp", nil)
	install(t, appStore, "immich", nil)

	orch, secrets := bindingsOrchestrator(t, appStore, immichWrapper(), immichProvider())
	secrets.publish("immich", "password", "minted-bootstrap-admin-key")
	orch.settings = &failingSettings{}

	out := orch.buildIntegrations("immich-mcp", immichWrapper())
	require.Len(t, out.AppAPIs, 1)
	assert.Equal(t, "minted-bootstrap-admin-key", out.AppAPIs[0].Password.String())
}

// With no settings store at all the fallback holds: nil settings means "no
// operator key", never "no binding".
func TestAppApiBinding_NilSettingsFallsBack(t *testing.T) {
	appStore := NewFakeAppStore()
	install(t, appStore, "immich-mcp", nil)
	install(t, appStore, "immich", nil)

	orch, secrets := bindingsOrchestrator(t, appStore, immichWrapper(), immichProvider())
	secrets.publish("immich", "password", "minted-bootstrap-admin-key")
	orch.settings = nil

	out := orch.buildIntegrations("immich-mcp", immichWrapper())
	require.Len(t, out.AppAPIs, 1)
	assert.Equal(t, "minted-bootstrap-admin-key", out.AppAPIs[0].Password.String())
}

// Other providers are unaffected: a stored Immich key is not a general
// appApi credential. AFFiNE's own appApi credential keeps coming from its
// published secret.
func TestAppApiBinding_OtherProvidersUnaffected(t *testing.T) {
	affine := consumerApp("affine", "appApi", catalog.Integration{
		Required: true,
		Requires: requires("password"),
	}, "affine-server")
	affineServer := providerApp("affine-server", 3010, "appApi", catalog.ContractProvides{Secrets: []string{"password"}})

	appStore := NewFakeAppStore()
	install(t, appStore, "affine", nil)
	install(t, appStore, "affine-server", nil)

	orch, secrets := bindingsOrchestrator(t, appStore, affine, affineServer)
	secrets.publish("affine-server", "password", "affine-workspace-key")
	require.NoError(t, orch.settings.Set(store.SettingImmichAPIKey, "operator-key"))

	out := orch.buildIntegrations("affine", affine)
	require.Len(t, out.AppAPIs, 1)
	assert.Equal(t, "affine-workspace-key", out.AppAPIs[0].Password.String(),
		"the Immich setting must not reach another provider's binding")
}

// The least-privilege gate still runs: a consumer that did not declare the
// password gets no credential even when the operator stored one.
func TestAppApiBinding_OperatorKeyRespectsTheRequiresGate(t *testing.T) {
	consumer := consumerApp("peeker", "appApi", catalog.Integration{Requires: nil}, "immich")

	appStore := NewFakeAppStore()
	install(t, appStore, "peeker", nil)
	install(t, appStore, "immich", nil)

	orch, _ := bindingsOrchestrator(t, appStore, consumer, immichProvider())
	require.NoError(t, orch.settings.Set(store.SettingImmichAPIKey, "operator-key"))

	out := orch.buildIntegrations("peeker", consumer)
	require.Len(t, out.AppAPIs, 1)
	assert.Equal(t, bindings.Secret(""), out.AppAPIs[0].Password,
		"a consumer that did not require the password gets no credential")
}

// failingSettings reports a read error on every Get.
type failingSettings struct{}

func (f *failingSettings) Get(string) (string, error) { return "", assert.AnError }
func (f *failingSettings) Set(string, string) error   { return nil }

var _ store.SettingsStoreInterface = (*failingSettings)(nil)
