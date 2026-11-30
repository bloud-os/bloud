// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bloud-os/bloud/pkg/appclient"
)

// LDAP Infrastructure constants
const (
	ldapProviderName    = "Bloud LDAP Provider"
	ldapApplicationSlug = "ldap"
	ldapApplicationName = "LDAP Authentication"
	ldapOutpostName     = "Bloud LDAP Outpost"
	ldapServiceUsername = "ldap-service"
	ldapServiceTokenID  = "ldap-service-bind-token"

	// ldapBindFlowSlug is the flow the outpost runs for a bind, declared in
	// apps/authentik/auth.yaml. Its login stage sets the session lifetime, and
	// in cached bind mode that lifetime is how long a bind is remembered.
	ldapBindFlowSlug = "bloud-ldap-bind"
	// ldapBindMode caches a successful bind in the outpost for the life of the
	// session the bind flow issued, so a repeat bind costs no flow execution
	// (~0.1s instead of ~1.8s). The flip side: a password changed or a user
	// deactivated in Authentik keeps binding from the cache until that session
	// expires, which ldapBindFlowSlug's login stage bounds at one hour.
	ldapBindMode   = "cached"
	ldapSearchMode = "direct"
)

// LDAPInfraInput is what the caller states for the LDAP infrastructure and what
// the caller already knows about it.
type LDAPInfraInput struct {
	// BindPassword is the password the ldap-service account binds with.
	BindPassword string
	// KnownBindFlowID is the UUID of the flow the provider's authorization_flow
	// was last verified against, or "" when the caller has nothing to compare
	// with (a fresh process, or a first install).
	//
	// The provider object states the flow UUID it currently points at, so this
	// memo is checked against reality rather than trusted: a provider moved to
	// another flow does not match, and the slug lookup runs again. That is what
	// makes the memo safe, and it is why the slug lookup can be skipped at all:
	// Authentik resolves a flow by slug in about 0.75s on a home box, ten times
	// what any other read in this pass costs.
	KnownBindFlowID string
}

// EnsureLDAPInfrastructure creates the LDAP provider, application, outpost, and service account
// if they don't already exist. This is idempotent - safe to call multiple times.
//
// It returns the bind flow UUID now in force, so the caller can pass it back as
// LDAPInfraInput.KnownBindFlowID on the next pass.
func (c *Client) EnsureLDAPInfrastructure(ctx context.Context, in LDAPInfraInput) (string, error) {
	// The Admins group is wanted twice below: as the provider's search_group, and
	// as the membership that lets the bind account read the directory. One read
	// answers both, and it carries the group's current members, so a service
	// account that is already in place costs no write.
	admins, err := c.lookupAdminsGroup(ctx)
	if err != nil {
		return "", fmt.Errorf("finding search group: %w", err)
	}

	// 1. The provider, its modes, the flow it binds through, and whether its
	// application is linked. One list read answers all four, because Authentik's
	// list serializer carries every field the detail endpoint does.
	provider, err := c.ensureLDAPProvider(ctx, admins.PK, in.KnownBindFlowID)
	if err != nil {
		return "", err
	}

	// 2. Create the LDAP application when the provider says nothing is linked to
	// it. The link is the read: a delete of the application clears it, because
	// Authentik keeps the reference on the application, so a converged provider
	// costs no request here at all.
	if !provider.ApplicationLinked {
		if err := c.ensureLDAPApplication(ctx, provider.PK); err != nil {
			return "", fmt.Errorf("ensuring LDAP application: %w", err)
		}
	}

	// 3. Create service account (if not exists)
	serviceAccountID, err := c.ensureLDAPServiceAccount(ctx)
	if err != nil {
		return "", fmt.Errorf("ensuring LDAP service account: %w", err)
	}

	// 4. Add service account to authentik Admins group (for LDAP search permissions)
	if !admins.HasUser(serviceAccountID) {
		if err := c.addUserToGroupID(ctx, serviceAccountID, admins.PK); err != nil {
			return "", fmt.Errorf("adding service account to group: %w", err)
		}
	}

	// 5. Create service account token (if not exists)
	if err := c.ensureLDAPServiceToken(ctx, serviceAccountID, in.BindPassword); err != nil {
		return "", fmt.Errorf("ensuring LDAP service token: %w", err)
	}

	// 6. Set the service account's password for LDAP bind.
	// The app_password token alone is not sufficient: a bind the outpost has not
	// cached runs the bind flow, whose password stage checks the actual password.
	if err := c.setUserPassword(ctx, serviceAccountID, in.BindPassword); err != nil {
		return "", fmt.Errorf("setting service account password: %w", err)
	}

	// 7. Create LDAP outpost (if not exists)
	if err := c.ensureLDAPOutpost(ctx, provider.PK); err != nil {
		return "", fmt.Errorf("ensuring LDAP outpost: %w", err)
	}

	return provider.BindFlowID, nil
}

// ldapProviderState is what one read of the LDAP provider list answers about the
// provider Bloud manages.
type ldapProviderState struct {
	PK int
	// BindFlowID is the flow UUID the provider now points at.
	BindFlowID string
	// ApplicationLinked reports whether an application is attached to the
	// provider. A delete of the application clears it, so this is a read of the
	// same question ensureLDAPApplication used to ask with its own GET.
	ApplicationLinked bool
}

// ldapProviderRef is the slice of an LDAP provider this package diffs. The list
// and detail endpoints serialize the same fields, so the list read is all that
// is needed.
type ldapProviderRef struct {
	PK                      int    `json:"pk"`
	Name                    string `json:"name"`
	AuthorizationFlow       string `json:"authorization_flow"`
	BindMode                string `json:"bind_mode"`
	SearchMode              string `json:"search_mode"`
	AssignedApplicationSlug string `json:"assigned_application_slug"`
}

// findLDAPProvider returns the LDAP provider Bloud manages, or nil when it does
// not exist yet.
func (c *Client) findLDAPProvider(ctx context.Context) (*ldapProviderRef, error) {
	var result struct {
		Results []ldapProviderRef `json:"results"`
	}
	if err := c.cl.GET("/api/v3/providers/ldap/").
		Query("search", ldapProviderName).
		OK(http.StatusOK).
		DoInto(ctx, &result); err != nil {
		return nil, fmt.Errorf("searching LDAP providers: %w", err)
	}
	for i := range result.Results {
		if result.Results[i].Name == ldapProviderName {
			return &result.Results[i], nil
		}
	}
	return nil, nil
}

// ensureLDAPProvider ensures the provider exists and points at the bind flow in
// the modes this package needs, and reports what the provider now says.
//
// knownBindFlowID is the memo the caller keeps: when the provider already points
// at that flow, the slug lookup is skipped, and when it does not, the lookup
// runs so the correct flow can be written.
func (c *Client) ensureLDAPProvider(ctx context.Context, searchGroupID, knownBindFlowID string) (ldapProviderState, error) {
	ref, err := c.findLDAPProvider(ctx)
	if err != nil {
		return ldapProviderState{}, err
	}

	if ref == nil {
		// Create the provider on the bind flow, in the bind mode and search mode
		// above. bindFlowID is resolved here and becomes the caller's memo.
		bindFlowID, err := c.findFlowID(ctx, ldapBindFlowSlug)
		if err != nil {
			return ldapProviderState{}, fmt.Errorf("finding LDAP bind flow: %w", err)
		}
		pk, err := c.createLDAPProvider(ctx, searchGroupID, bindFlowID)
		if err != nil {
			return ldapProviderState{}, err
		}
		// A provider created a moment ago has no application yet.
		return ldapProviderState{PK: pk, BindFlowID: bindFlowID}, nil
	}

	// The memo is only used when the provider actually points at it. Otherwise
	// the flow is resolved again, which also detects a missing bind flow: there
	// is no safe cached configuration without it, so nothing is written and the
	// pass reports the missing flow.
	bindFlowID := knownBindFlowID
	if bindFlowID == "" || ref.AuthorizationFlow != bindFlowID {
		bindFlowID, err = c.findFlowID(ctx, ldapBindFlowSlug)
		if err != nil {
			return ldapProviderState{}, fmt.Errorf("finding LDAP bind flow: %w", err)
		}
	}

	if err := c.ensureLDAPProviderModes(ctx, *ref, bindFlowID); err != nil {
		return ldapProviderState{}, err
	}

	return ldapProviderState{
		PK:                ref.PK,
		BindFlowID:        bindFlowID,
		ApplicationLinked: ref.AssignedApplicationSlug == ldapApplicationSlug,
	}, nil
}

// createLDAPProvider creates the provider on the bind flow, in the modes above.
func (c *Client) createLDAPProvider(ctx context.Context, searchGroupID, bindFlowID string) (int, error) {
	invalidFlowID, err := c.findFlowID(ctx, "default-provider-invalidation-flow")
	if err != nil {
		return 0, fmt.Errorf("finding invalidation flow: %w", err)
	}

	payload := map[string]any{
		"name":               ldapProviderName,
		"authorization_flow": bindFlowID,
		"invalidation_flow":  invalidFlowID,
		"search_group":       searchGroupID,
		"bind_mode":          ldapBindMode,
		"search_mode":        ldapSearchMode,
	}
	var result struct {
		PK int `json:"pk"`
	}
	if err := c.cl.POST("/api/v3/providers/ldap/").JSON(payload).OK(http.StatusCreated).DoInto(ctx, &result); err != nil {
		return 0, fmt.Errorf("creating LDAP provider: %w", err)
	}

	return result.PK, nil
}

// ensureLDAPProviderModes moves an existing provider onto the bind flow and
// modes. Installs created before the bind cache bound through the 90-day
// default flow in direct mode; this is what carries them over. It only writes
// when something drifted, so a steady-state pass issues no PATCH. The bind flow
// and the cached mode are written together: cached mode on the default flow
// would remember a bind for 90 days.
//
// The provider object is the one the caller already read, so a converged
// provider costs no request here.
func (c *Client) ensureLDAPProviderModes(ctx context.Context, provider ldapProviderRef, bindFlowID string) error {
	if provider.AuthorizationFlow == bindFlowID &&
		provider.BindMode == ldapBindMode &&
		provider.SearchMode == ldapSearchMode {
		return nil
	}
	patch := map[string]any{
		"authorization_flow": bindFlowID,
		"bind_mode":          ldapBindMode,
		"search_mode":        ldapSearchMode,
	}
	reqPath := fmt.Sprintf("/api/v3/providers/ldap/%d/", provider.PK)
	if err := c.cl.PATCH(reqPath).JSON(patch).OK(http.StatusOK).Exec(ctx); err != nil {
		return fmt.Errorf("patching LDAP provider: %w", err)
	}
	return nil
}

// ensureLDAPApplication creates the LDAP application if it doesn't exist
func (c *Client) ensureLDAPApplication(ctx context.Context, providerID int) error {
	// Check if application exists
	appPath := "/api/v3/core/applications/" + ldapApplicationSlug + "/"
	_, err := c.cl.GET(appPath).Do(ctx)
	if err == nil {
		return nil // Already exists
	}
	if appclient.StatusOf(err) == 0 {
		return err // transport error: don't attempt create on an unreachable server
	}

	// Create the application
	payload := map[string]any{
		"name":               ldapApplicationName,
		"slug":               ldapApplicationSlug,
		"provider":           providerID,
		"policy_engine_mode": "any",
	}
	if err := c.cl.POST("/api/v3/core/applications/").JSON(payload).OK(http.StatusCreated).Exec(ctx); err != nil {
		return fmt.Errorf("creating LDAP application: %w", err)
	}

	return nil
}

// ensureLDAPServiceAccount creates the service account if it doesn't exist
func (c *Client) ensureLDAPServiceAccount(ctx context.Context) (int, error) {
	// Check if user exists
	userID, err := c.findUserID(ctx, ldapServiceUsername)
	if err != nil {
		return 0, err
	}
	if userID != 0 {
		return userID, nil // Already exists
	}

	// Create the service account
	return c.createUserRecord(ctx, ldapServiceUsername, "LDAP Service Account", "", "service_account")
}

// ensureLDAPServiceToken creates the service account token if it doesn't exist
func (c *Client) ensureLDAPServiceToken(ctx context.Context, userID int, password string) error {
	// Check if token exists
	tokenExists, err := c.tokenExists(ctx, ldapServiceTokenID)
	if err != nil {
		return err
	}
	if tokenExists {
		return nil // Already exists
	}

	// Create the token
	payload := map[string]any{
		"identifier": ldapServiceTokenID,
		"user":       userID,
		"intent":     "app_password",
		"expiring":   false,
		"key":        password,
	}
	if err := c.cl.POST("/api/v3/core/tokens/").JSON(payload).OK(http.StatusCreated).Exec(ctx); err != nil {
		return fmt.Errorf("creating service token: %w", err)
	}

	return nil
}

// ensureLDAPOutpost creates the LDAP outpost if it doesn't exist
func (c *Client) ensureLDAPOutpost(ctx context.Context, providerID int) error {
	// Check if outpost exists
	outpost, err := c.findOutpostByName(ctx, ldapOutpostName)
	if err != nil {
		return err
	}
	if outpost != nil {
		return nil // Already exists
	}

	// Create the outpost
	payload := map[string]any{
		"name":      ldapOutpostName,
		"type":      "ldap",
		"providers": []int{providerID},
		"config": map[string]any{
			"authentik_host": c.baseURL,
			"log_level":      "info",
		},
	}
	if err := c.cl.POST("/api/v3/outposts/instances/").JSON(payload).OK(http.StatusCreated).Exec(ctx); err != nil {
		return fmt.Errorf("creating LDAP outpost: %w", err)
	}

	return nil
}

// GetLDAPServiceTokenKey returns the LDAP service account token key for bind operations
func (c *Client) GetLDAPServiceTokenKey(ctx context.Context) (string, error) {
	return c.tokenKey(ctx, ldapServiceTokenID)
}

// GetLDAPOutpostToken returns the auto-generated token for the LDAP outpost
func (c *Client) GetLDAPOutpostToken(ctx context.Context) (string, error) {
	// Find the LDAP outpost
	outpost, err := c.findOutpostByName(ctx, ldapOutpostName)
	if err != nil {
		return "", fmt.Errorf("finding outpost: %w", err)
	}
	if outpost == nil {
		return "", fmt.Errorf("LDAP outpost not found")
	}

	// The token identifier follows the pattern ak-outpost-{uuid}-api
	tokenIdentifier := fmt.Sprintf("ak-outpost-%s-api", outpost.PK)

	// Query for the token key using the view_key endpoint
	return c.tokenKey(ctx, tokenIdentifier)
}

// Helper methods for LDAP infrastructure
