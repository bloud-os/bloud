// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/bloud-os/bloud/pkg/appclient"
)

// The two consent flows Authentik ships. Bloud wants implicit consent for every
// provider it creates, so a signed-in visitor authorizes an app without a click.
const (
	implicitConsentFlow = "default-provider-authorization-implicit-consent"
	explicitConsentFlow = "default-provider-authorization-explicit-consent"
)

// authorizationFlowID picks the consent flow for a provider. Only a 404 says the
// instance ships no implicit-consent flow. Any other failure says nothing about
// the instance, and reading it as "this one ships a single flow" would store the
// worse choice for good: a provider made on explicit consent stops every login
// at a consent page, and nothing repairs it later.
func (c *Client) authorizationFlowID(ctx context.Context) (string, error) {
	id, err := c.findFlowID(ctx, implicitConsentFlow)
	if err == nil {
		return id, nil
	}
	var httpErr *appclient.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusNotFound {
		return "", fmt.Errorf("finding authorization flow: %w", err)
	}
	return c.findFlowID(ctx, explicitConsentFlow)
}

func (c *Client) findFlowID(ctx context.Context, slug string) (string, error) {
	var result struct {
		PK string `json:"pk"`
	}
	if err := c.cl.GET("/api/v3/flows/instances/"+url.PathEscape(slug)+"/").
		OK(http.StatusOK).
		DoInto(ctx, &result); err != nil {
		return "", fmt.Errorf("flow %s not found: %w", slug, err)
	}
	return result.PK, nil
}

// findGroupID resolves a group by its exact name and returns its primary key.
func (c *Client) findGroupID(ctx context.Context, name string) (string, error) {
	group, err := c.lookupGroup(ctx, name)
	if err != nil {
		return "", err
	}
	return group.PK, nil
}

// GroupRef is a group as far as membership management needs to know it: the
// primary key that addresses it (a UUID, since Group's real PK is `group_uuid`)
// and which users it already holds.
type GroupRef struct {
	PK    string `json:"pk"`
	Name  string `json:"name"`
	Users []int  `json:"users"`
}

// HasUser reports whether the group already holds that user.
func (g *GroupRef) HasUser(pk int) bool {
	for _, u := range g.Users {
		if u == pk {
			return true
		}
	}
	return false
}

// lookupGroup resolves a group by its exact name together with its membership,
// in one request: the list serializer carries `users` next to `pk`.
//
// `name` is Authentik's exact filter for groups; `search` is the full-text one,
// which is both slower and willing to answer with a group whose name merely
// resembles the one asked for. Reading membership from the call that resolves
// the group is what lets an add_user be skipped instead of issued every pass:
// Authentik's add_user is idempotent, so re-issuing it was never wrong, only a
// write per pass per service account for a fact one GET already answers.
func (c *Client) lookupGroup(ctx context.Context, name string) (*GroupRef, error) {
	var result struct {
		Results []GroupRef `json:"results"`
	}
	if err := c.cl.GET("/api/v3/core/groups/").
		Query("name", name).
		OK(http.StatusOK).
		DoInto(ctx, &result); err != nil {
		return nil, fmt.Errorf("looking up group %s: %w", name, err)
	}

	for i := range result.Results {
		if result.Results[i].Name == name {
			return &result.Results[i], nil
		}
	}

	return nil, fmt.Errorf("group %s not found", name)
}

// FindUserID resolves a user by exact username, returning 0 when there is no
// such account. See lookupUser for why the filter is exact.
func (c *Client) FindUserID(ctx context.Context, username string) (int, error) {
	user, err := c.lookupUser(ctx, username)
	if err != nil {
		return 0, err
	}
	if user == nil {
		return 0, nil // Not found
	}
	return user.PK, nil
}

func (c *Client) tokenExists(ctx context.Context, identifier string) (bool, error) {
	var result struct {
		Results []struct {
			Identifier string `json:"identifier"`
		} `json:"results"`
	}
	if err := c.cl.GET("/api/v3/core/tokens/").
		Query("identifier", identifier).
		OK(http.StatusOK).
		DoInto(ctx, &result); err != nil {
		return false, fmt.Errorf("searching tokens: %w", err)
	}

	for _, token := range result.Results {
		if token.Identifier == identifier {
			return true, nil
		}
	}

	return false, nil
}

// ensureApplication creates the Authentik application for providerID when the
// slug does not exist yet. An existing application is left untouched. A GET
// transport error returns before any create, so an unreachable server is never
// mistaken for an absent application.
func (c *Client) ensureApplication(ctx context.Context, slug, displayName string, providerID int, launchURL string) error {
	_, err := c.cl.GET("/api/v3/core/applications/" + url.PathEscape(slug) + "/").Do(ctx)
	if err == nil {
		return nil
	}
	if appclient.StatusOf(err) == 0 {
		return err
	}

	payload := map[string]any{
		"name":               displayName,
		"slug":               slug,
		"provider":           providerID,
		"policy_engine_mode": "any",
	}
	if launchURL != "" {
		payload["meta_launch_url"] = launchURL
	}
	if err := c.cl.POST("/api/v3/core/applications/").JSON(payload).OK(http.StatusCreated).Exec(ctx); err != nil {
		return fmt.Errorf("creating application %s: %w", slug, err)
	}
	return nil
}
