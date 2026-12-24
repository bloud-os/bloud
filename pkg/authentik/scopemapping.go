// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// scopeMapping is one of Authentik's OAuth2 scope property mappings.
type scopeMapping struct {
	PK        string `json:"pk"`
	Name      string `json:"name"`
	ScopeName string `json:"scope_name"`
	Managed   string `json:"managed"`
}

// listScopeMappings returns every OAuth2 scope property mapping.
func (c *Client) listScopeMappings(ctx context.Context) ([]scopeMapping, error) {
	var result struct {
		Results []scopeMapping `json:"results"`
	}
	if err := c.cl.GET("/api/v3/propertymappings/provider/scope/").
		Query("page_size", "100").
		OK(http.StatusOK).
		DoInto(ctx, &result); err != nil {
		return nil, fmt.Errorf("listing scope mappings: %w", err)
	}
	return result.Results, nil
}

// scopeMappingPKs returns the mapping UUIDs for the requested scope names that
// the instance has, in the order the list endpoint returned them. Missing
// scopes are left out; getScopePropertyMappings uses this for the built-in
// provider scopes, and extraScopeMappings fails on a missing scope instead.
func scopeMappingPKs(all []scopeMapping, scopes []string) []string {
	scopeSet := make(map[string]bool, len(scopes))
	for _, s := range scopes {
		scopeSet[s] = true
	}
	var pks []string
	for _, mapping := range all {
		if scopeSet[mapping.ScopeName] {
			pks = append(pks, mapping.PK)
		}
	}
	return pks
}

// getScopePropertyMappings retrieves the UUIDs of scope property mappings by scope name
func (c *Client) getScopePropertyMappings(ctx context.Context, scopes []string) ([]string, error) {
	all, err := c.listScopeMappings(ctx)
	if err != nil {
		return nil, err
	}
	return scopeMappingPKs(all, scopes), nil
}

// extraScopeMappings resolves the given scope names to their mapping UUIDs, in
// the order requested. Unlike getScopePropertyMappings it fails when a scope has
// no mapping: an app that declares a scope (sso.scopes) needs it, and silently
// dropping it would surface later as a confusing sign-in failure in the app.
func (c *Client) extraScopeMappings(ctx context.Context, scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, nil
	}
	all, err := c.listScopeMappings(ctx)
	if err != nil {
		return nil, err
	}
	return resolveExtraScopeMappings(all, scopes)
}

func resolveExtraScopeMappings(all []scopeMapping, scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, nil
	}
	byScope := make(map[string]string, len(all))
	for _, m := range all {
		byScope[m.ScopeName] = m.PK
	}
	var pks, missing []string
	for _, scope := range scopes {
		pk, ok := byScope[scope]
		if !ok {
			missing = append(missing, scope)
			continue
		}
		pks = append(pks, pk)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("authentik has no scope mapping for %s", strings.Join(missing, ", "))
	}
	return pks, nil
}

// bloudEmailScopeMappingName identifies the custom scope mapping Bloud
// creates for the OIDC "email" scope.
const bloudEmailScopeMappingName = "Bloud OIDC: OpenID 'email' (verified)"

// bloudEmailScopeMappingExpression reports the user email as verified.
// Bloud is the identity provider and user identities are operator-managed,
// so the email is verified from the OP's point of view.
const bloudEmailScopeMappingExpression = `return {
    "email": request.user.email,
    "email_verified": True
}`

// ensureScopeMapping returns the UUID of the non-managed scope mapping with
// this name from the given list, and creates it with the given scope and
// expression when the provider does not have it yet. "Non-managed" is part of
// the lookup: an entry Authentik owns is never adopted, because a later
// Authentik release may rewrite it. created reports whether a POST ran, so a
// caller holding the old list can append the new mapping.
func (c *Client) ensureScopeMapping(ctx context.Context, all []scopeMapping, name, scopeName, expression string) (pk string, created bool, err error) {
	for _, m := range all {
		if m.Name == name && m.Managed == "" {
			return m.PK, false, nil
		}
	}

	payload := map[string]any{
		"name":       name,
		"scope_name": scopeName,
		"expression": expression,
	}
	var result struct {
		PK string `json:"pk"`
	}
	if err := c.cl.POST("/api/v3/propertymappings/provider/scope/").JSON(payload).OK(http.StatusCreated).DoInto(ctx, &result); err != nil {
		return "", false, fmt.Errorf("creating scope mapping: %w", err)
	}
	return result.PK, true, nil
}

// providerPropertyMappings returns one OAuth2 provider's property mapping UUIDs.
func (c *Client) providerPropertyMappings(ctx context.Context, providerID int) ([]string, error) {
	var provider struct {
		PropertyMappings []string `json:"property_mappings"`
	}
	reqPath := fmt.Sprintf("/api/v3/providers/oauth2/%d/", providerID)
	if err := c.cl.GET(reqPath).OK(http.StatusOK).DoInto(ctx, &provider); err != nil {
		return nil, fmt.Errorf("fetching provider: %w", err)
	}
	return provider.PropertyMappings, nil
}

// patchProviderPropertyMappings writes the wanted mapping list, and writes
// nothing when the provider already carries it: reconciliation runs this every
// pass, so a steady-state provider must not be patched on each one.
func (c *Client) patchProviderPropertyMappings(ctx context.Context, providerID int, current, want []string) error {
	if slices.Equal(current, want) {
		return nil
	}
	reqPath := fmt.Sprintf("/api/v3/providers/oauth2/%d/", providerID)
	if err := c.cl.PATCH(reqPath).JSON(map[string]any{"property_mappings": want}).OK(http.StatusOK).Exec(ctx); err != nil {
		return fmt.Errorf("patching provider property mappings: %w", err)
	}
	return nil
}

// bloudRoleScopeMappingName identifies the custom scope mapping Bloud creates
// for the OIDC "openid" scope. It carries the account's Bloud role.
const bloudRoleScopeMappingName = "Bloud OIDC: OpenID 'role' (bloud_role)"

// bloudRoleScopeMappingExpression reports the Bloud role as RoleAdmin or
// RoleUser. Bloud decides that role from the Authentik admins group, the same
// answer the dashboard uses, so an admin needs no second grant in each app.
func bloudRoleScopeMappingExpression() string {
	return fmt.Sprintf(`groups = [group.name for group in user.ak_groups.all()]
is_admin = user.is_superuser or "authentik Admins" in groups
return {
    %q: %q if is_admin else %q,
}`, configurator.RoleClaimName, configurator.RoleAdmin, configurator.RoleUser)
}

// ensureProviderRoleScopeMapping makes sure an OAuth2 provider sends Bloud's
// role claim, so an app whose admin flag comes from a claim follows the account
// role that Bloud already sets.
func (c *Client) ensureProviderRoleScopeMapping(ctx context.Context, providerID int) error {
	all, err := c.listScopeMappings(ctx)
	if err != nil {
		return fmt.Errorf("ensuring role scope mapping: %w", err)
	}
	roleMapping, _, err := c.ensureScopeMapping(ctx, all, bloudRoleScopeMappingName, "openid", bloudRoleScopeMappingExpression())
	if err != nil {
		return fmt.Errorf("ensuring role scope mapping: %w", err)
	}

	current, err := c.providerPropertyMappings(ctx, providerID)
	if err != nil {
		return err
	}
	for _, m := range current {
		if m == roleMapping {
			return nil
		}
	}
	want := append(append([]string(nil), current...), roleMapping)
	return c.patchProviderPropertyMappings(ctx, providerID, current, want)
}

// managedEmailScopeMappingUUID returns the UUID of Authentik's managed
// "email" scope mapping from the given list (or "" when not found).
func managedEmailScopeMappingUUID(all []scopeMapping) string {
	for _, m := range all {
		if m.Managed == "goauthentik.io/providers/oauth2/scope-email" {
			return m.PK
		}
	}
	return ""
}

// ensureProviderEmailScopeMapping makes sure an OAuth2 provider's property
// mappings use Bloud's verified-email scope mapping instead of Authentik's
// managed one (which reports email_verified: False).
func (c *Client) ensureProviderEmailScopeMapping(ctx context.Context, providerID int) error {
	all, err := c.listScopeMappings(ctx)
	if err != nil {
		return fmt.Errorf("ensuring email scope mapping: %w", err)
	}
	bloudEmail, _, err := c.ensureScopeMapping(ctx, all, bloudEmailScopeMappingName, "email", bloudEmailScopeMappingExpression)
	if err != nil {
		return fmt.Errorf("ensuring email scope mapping: %w", err)
	}

	current, err := c.providerPropertyMappings(ctx, providerID)
	if err != nil {
		return err
	}

	managedEmail := managedEmailScopeMappingUUID(all)

	var mappings []string
	for _, m := range current {
		// Swap the managed email mapping for Bloud's verified one, keeping
		// every other mapping (including Bloud's when already present).
		if managedEmail != "" && m == managedEmail {
			mappings = append(mappings, bloudEmail)
			continue
		}
		mappings = append(mappings, m)
	}
	found := false
	for _, m := range mappings {
		if m == bloudEmail {
			found = true
			break
		}
	}
	if !found {
		mappings = append(mappings, bloudEmail)
	}

	return c.patchProviderPropertyMappings(ctx, providerID, current, mappings)
}
