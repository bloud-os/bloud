// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/endpoints"
	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
)

// endpointUse is one pool endpoint an app depends on through a capability.
type endpointUse struct {
	endpoint     endpoints.Endpoint
	capabilities []string
	models       map[string]string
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
		endpoint, selection, ok := o.ai.Resolve(capability)
		if !ok {
			continue
		}
		if i, seen := byID[endpoint.ID]; seen {
			uses[i].capabilities = append(uses[i].capabilities, capability)
			uses[i].models[capability] = selection.Model
			continue
		}
		byID[endpoint.ID] = len(uses)
		uses = append(uses, endpointUse{
			endpoint:     endpoint,
			capabilities: []string{capability},
			models:       map[string]string{capability: selection.Model},
		})
	}
	return uses
}

// annotateUpstreamFailure probes the AI endpoints an app depends on when the app
// fails. A failed probe names the endpoint and its cause in the returned error,
// which reaches the node ERROR status, the operation cause, and the UI. A
// healthy probe still leaves the endpoint suspect, the weaker signal a consumer
// failure supports, and the returned error still names the endpoint and cause
// so the developer graph and operation row are never left generic.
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
		name := strings.TrimSpace(use.endpoint.Name)
		if name == "" {
			name = use.endpoint.ID
		}
		caps := strings.Join(use.capabilities, "/")
		if cause, ok := consumerEndpointCause(err, use.endpoint.BaseURL); ok {
			_ = o.ai.SetHealth(use.endpoint.ID, endpoints.HealthFailed, cause)
			notes = append(notes, fmt.Sprintf("upstream %s endpoint %q (%s): %s", caps, name, use.endpoint.BaseURL, cause))
			continue
		}
		health, cause := o.ai.Probe(context.Background(), use.endpoint.ID)
		if health == endpoints.HealthFailed {
			notes = append(notes, fmt.Sprintf("upstream %s endpoint %q (%s): %s", caps, name, use.endpoint.BaseURL, cause))
			continue
		}
		capabilityFailed := false
		for _, capability := range use.capabilities {
			if capability != endpoints.ContractEmbeddings {
				continue
			}
			health, cause = o.ai.ProbeCapability(context.Background(), use.endpoint.ID, capability, use.models[capability])
			if health == endpoints.HealthFailed {
				notes = append(notes, fmt.Sprintf("upstream %s endpoint %q (%s): %s", caps, name, use.endpoint.BaseURL, cause))
				capabilityFailed = true
				break
			}
		}
		if capabilityFailed {
			continue
		}
		suspect := fmt.Sprintf("consumer %s failed: %s", appID, err.Error())
		_ = o.ai.MarkSuspect(use.endpoint.ID, suspect)
		notes = append(notes, fmt.Sprintf("upstream %s endpoint %q (%s) is suspect: %s", caps, name, use.endpoint.BaseURL, suspect))
	}
	return fmt.Errorf("%s: %w", strings.Join(notes, "; "), err)
}

// consumerEndpointCause reads the observed cause from an app error that names
// one of its upstream endpoint routes, so a capability-level 500 marks that
// endpoint failed without depending on its /models probe.
func consumerEndpointCause(err error, baseURL string) (string, bool) {
	var httpErr *appclient.HTTPError
	if !errors.As(err, &httpErr) || !sameEndpointURL(httpErr.URL, baseURL) {
		return "", false
	}
	if httpErr.Status != 0 {
		return fmt.Sprintf("HTTP %d", httpErr.Status), true
	}
	if body := strings.TrimSpace(string(httpErr.Body)); body != "" {
		return body, true
	}
	return "connection failure", true
}

func sameEndpointURL(rawURL, baseURL string) bool {
	ep, err := inference.ParseEndpoint(baseURL)
	if err != nil {
		return false
	}
	base := ep.String()
	raw := strings.TrimSpace(rawURL)
	return raw == base || strings.HasPrefix(raw, base+"/")
}

// recheckUpstreamHealth probes the AI endpoints an app consumes once its
// lifecycle or resync succeeds. A good probe clears a failed or suspect signal;
// a bad probe keeps the endpoint failed rather than hiding a real outage.
func (o *Orchestrator) recheckUpstreamHealth(appID string) {
	for _, use := range o.upstreamEndpointsForApp(appID) {
		health, _ := o.ai.Health(use.endpoint.ID)
		if health != endpoints.HealthFailed && health != endpoints.HealthSuspect {
			continue
		}
		health, _ = o.ai.Probe(context.Background(), use.endpoint.ID)
		if health == endpoints.HealthFailed {
			continue
		}
		for _, capability := range use.capabilities {
			if capability != endpoints.ContractEmbeddings {
				continue
			}
			health, _ = o.ai.ProbeCapability(context.Background(), use.endpoint.ID, capability, use.models[capability])
			if health == endpoints.HealthFailed {
				break
			}
		}
	}
}
