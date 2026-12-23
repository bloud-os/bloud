// SPDX-License-Identifier: AGPL-3.0-only

package sso

import (
	"bytes"
	"fmt"
	"text/template"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

// ForwardAuthProvider represents a forward-auth provider to add to the outpost
type ForwardAuthProvider struct {
	DisplayName string // e.g., "qBittorrent"
}

// GenerateOutpostBlueprint creates or updates the outpost blueprint with all forward-auth providers.
// This is needed because providers must be explicitly added to the embedded outpost for forward-auth to work.
// The blueprint uses !Find to reference providers by name, so they can be created by separate app blueprints.
// It also configures the outpost with the correct browser-accessible URL for OAuth redirects.
func (g *BlueprintGenerator) GenerateOutpostBlueprint(providers []ForwardAuthProvider) error {
	if len(providers) == 0 {
		// No forward-auth providers - remove the outpost blueprint if it exists
		return g.deleteBlueprintFile("bloud-outpost.yaml")
	}

	blueprint, err := g.renderOutpostBlueprint(providers)
	if err != nil {
		return fmt.Errorf("rendering outpost blueprint: %w", err)
	}

	return g.writeBlueprintFile("bloud-outpost.yaml", blueprint)
}

// renderTemplate executes one blueprint template against its data. All four
// blueprints share this path so the parse/execute/buffer handling lives once.
func renderTemplate(name, tmpl string, data any) (string, error) {
	t, err := template.New(name).Parse(tmpl)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}

func (g *BlueprintGenerator) renderOutpostBlueprint(providers []ForwardAuthProvider) (string, error) {
	data := struct {
		Providers    []ForwardAuthProvider
		AuthentikURL string // Browser-accessible URL for OAuth redirects
	}{
		Providers:    providers,
		AuthentikURL: g.authentikURL,
	}
	return renderTemplate("outpost", outpostBlueprintTemplate, data)
}

func (g *BlueprintGenerator) renderOIDCBlueprint(app *catalog.App, clientID, clientSecret, clientType string, redirectURIs []string, launchURL string) (string, error) {
	if clientType == "" {
		clientType = "confidential"
	}
	data := struct {
		AppName      string
		DisplayName  string
		ClientID     string
		ClientSecret string
		ClientType   string
		RedirectURIs []string
		LaunchURL    string
	}{
		AppName:      app.CatalogID,
		DisplayName:  app.DisplayName,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		ClientType:   clientType,
		RedirectURIs: redirectURIs,
		LaunchURL:    launchURL,
	}

	return renderTemplate("blueprint", oidcBlueprintTemplate, data)
}

func (g *BlueprintGenerator) renderForwardAuthBlueprint(app *catalog.App, externalHost, launchURL string) (string, error) {
	data := struct {
		AppName      string
		DisplayName  string
		ExternalHost string
		LaunchURL    string
	}{
		AppName:      app.CatalogID,
		DisplayName:  app.DisplayName,
		ExternalHost: externalHost,
		LaunchURL:    launchURL,
	}

	return renderTemplate("blueprint", forwardAuthBlueprintTemplate, data)
}

func (g *BlueprintGenerator) renderLDAPBlueprint(app *catalog.App, launchURL string) (string, error) {
	data := struct {
		AppName     string
		DisplayName string
		LaunchURL   string
	}{
		AppName:     app.CatalogID,
		DisplayName: app.DisplayName,
		LaunchURL:   launchURL,
	}

	return renderTemplate("blueprint", ldapAppBlueprintTemplate, data)
}
