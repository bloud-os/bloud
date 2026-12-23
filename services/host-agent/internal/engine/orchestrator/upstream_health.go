// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"fmt"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
)

// endpointUse is one pool endpoint an app depends on through a capability.
type endpointUse struct {
	endpoint     endpoints.Endpoint
	capabilities []string
}

// upstreamEndpointsForApp returns the pool endpoints an app consumes through
// the capabilities its catalog entry declares against the instance setting.
func (o *Orchestrator) upstreamEndpointsForApp(appID string) []endpointUse {
	if o.ai == nil || o.catalog == nil {
		return nil
	}
	def, err := o.catalog.Get(appID)
	if err != nil || def == nil {
		return nil
	}
	var uses []endpointUse
	byID := map[string]int{}
	for _, capability := range endpoints.Capabilities {
		integration, declares := def.Integrations[capability]
		if !declares {
			continue
		}
		namesSetting := false
		for _, provider := range catalog.DeclaredProviders(integration) {
			if provider.IsSetting() {
				namesSetting = true
				break
			}
		}
		if !namesSetting {
			continue
		}
		endpoint, _, ok := o.ai.Resolve(capability)
		if !ok {
			continue
		}
		if i, seen := byID[endpoint.ID]; seen {
			uses[i].capabilities = append(uses[i].capabilities, capability)
			continue
		}
		byID[endpoint.ID] = len(uses)
		uses = append(uses, endpointUse{endpoint: endpoint, capabilities: []string{capability}})
	}
	return uses
}

// annotateUpstreamFailure probes the AI endpoints an app depends on when the app
// fails. A failed probe names the endpoint and its cause in the returned error,
// which reaches the node ERROR status, the operation cause, and the UI. A
// healthy probe still leaves the endpoint suspect, the weaker signal a consumer
// failure supports, so the developer graph never shows a suspicious endpoint as
// settled success.
func (o *Orchestrator) annotateUpstreamFailure(appID string, err error) error {
	if err == nil {
		return nil
	}
	uses := o.upstreamEndpointsForApp(appID)
	if len(uses) == 0 {
		return err
	}
	var notes []string
	for _, use := range uses {
		health, cause := o.ai.Probe(context.Background(), use.endpoint.ID)
		if health == endpoints.HealthFailed {
			name := strings.TrimSpace(use.endpoint.Name)
			if name == "" {
				name = use.endpoint.ID
			}
			notes = append(notes, fmt.Sprintf("upstream %s endpoint %q (%s): %s",
				strings.Join(use.capabilities, "/"), name, use.endpoint.BaseURL, cause))
			continue
		}
		_ = o.ai.MarkSuspect(use.endpoint.ID, fmt.Sprintf("consumer %s failed: %s", appID, err.Error()))
	}
	if len(notes) == 0 {
		return err
	}
	return fmt.Errorf("%s: %w", strings.Join(notes, "; "), err)
}

// clearUpstreamHealth clears a failed or suspect signal on the endpoints an app
// consumes once its lifecycle or resync succeeds, so a recovered endpoint does
// not stay red or yellow until the operator triggers discovery.
func (o *Orchestrator) clearUpstreamHealth(appID string) {
	for _, use := range o.upstreamEndpointsForApp(appID) {
		health, _ := o.ai.Health(use.endpoint.ID)
		if health != endpoints.HealthFailed && health != endpoints.HealthSuspect {
			continue
		}
		_ = o.ai.SetHealth(use.endpoint.ID, endpoints.HealthHealthy, "")
	}
}
