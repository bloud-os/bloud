// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/engine/graph"
)

// newSSOTestOrchestrator wires an orchestrator with a mock SSO provisioner
// and a catalog holding one app, for the ensureSSO client-type tests.
func newSSOTestOrchestrator(t *testing.T, app *catalog.App, nodeID string) (*Orchestrator, *MockSSOProvisioner) {
	t.Helper()
	g := graph.New(graph.NewMapRepository())
	catalogCache := new(MockCatalogCache)
	ssoMock := new(MockSSOProvisioner)

	catalogCache.On("Get", app.CatalogID).Return(app, nil)

	orch := NewOrchestrator(
		g,
		new(MockConfiguratorRegistry),
		catalogCache,
		t.TempDir(),
		newTestLogger(),
		OrchestratorConfig{SSO: SSOConfig{
			SSO:             ssoMock,
			SSOBaseURL:      "http://localhost:8080",
			SSOHostSecret:   "test-host-secret",
			SSOAuthentikURL: "http://localhost:9001",
		}},
	)
	orch.registerContainerOwner(nodeID, app.CatalogID)
	return orch, ssoMock
}

// TestEnsureSSO_PassesClientTypeForPublicApp pins that an app declaring
// sso.clientType: public reaches the provisioner as a public client: the
// client type is "public" and the client secret is empty. A public app that
// was provisioned with a secret would register a credential its browser-facing
// OIDC client never presents, and some apps reject a confidential client at
// sign-in.
func TestEnsureSSO_PassesClientTypeForPublicApp(t *testing.T) {
	app := &catalog.App{
		CatalogID:   "hermes",
		DisplayName: "Hermes",
		Port:        9119,
		SSO: catalog.SSO{
			Strategy:     "native-oidc",
			ClientType:   "public",
			CallbackPath: "/auth/callback",
		},
		Containers: []catalog.ContainerDef{{Name: "apps-hermes"}},
	}
	orch, ssoMock := newSSOTestOrchestrator(t, app, "apps-hermes")

	ssoMock.On("EnsureNativeOIDC", "hermes", "Hermes", mock.Anything, "", "public",
		mock.Anything, mock.Anything, authentik.OIDCTuning{}).Return(nil).Once()

	require.NoError(t, orch.ensureSSO(context.Background(), "apps-hermes"))
	ssoMock.AssertExpectations(t)
}

// TestEnsureSSO_ConfidentialAppKeepsSecret pins the other half: an app that
// declares no client type stays confidential, with a non-empty derived secret
// and the client type "confidential" handed to the provisioner.
func TestEnsureSSO_ConfidentialAppKeepsSecret(t *testing.T) {
	app := &catalog.App{
		CatalogID:   "immich",
		DisplayName: "Immich",
		Port:        2283,
		SSO: catalog.SSO{
			Strategy:     "native-oidc",
			CallbackPath: "/api/auth/openid/callback",
		},
		Containers: []catalog.ContainerDef{{Name: "apps-immich"}},
	}
	orch, ssoMock := newSSOTestOrchestrator(t, app, "apps-immich")

	var gotClientType, gotSecret string
	ssoMock.On("EnsureNativeOIDC", "immich", "Immich", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(nil).Once().
		Run(func(args mock.Arguments) {
			gotSecret = args.String(3)
			gotClientType = args.String(4)
		})

	require.NoError(t, orch.ensureSSO(context.Background(), "apps-immich"))
	ssoMock.AssertExpectations(t)

	assert.Equal(t, "confidential", gotClientType, "an app that declares no client type stays confidential")
	assert.NotEmpty(t, gotSecret, "a confidential client carries its derived secret")
}
