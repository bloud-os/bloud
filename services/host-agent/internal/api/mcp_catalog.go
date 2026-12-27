// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"sort"
	"strings"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type catalogSearchInput struct {
	Query string `json:"query,omitempty"`
}

type mcpCatalogApp struct {
	CatalogID   string `json:"catalog_id"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	Category    string `json:"category,omitempty"`
	Installed   bool   `json:"installed"`
}

type mcpCatalogList struct {
	Apps []mcpCatalogApp `json:"apps"`
}

// bloudListCatalog lists or searches the apps an operator can install. System
// and derived apps are left out: the operator does not install them from the
// catalog, and a model that offered them would be offering the wrong action.
func (m *mcpModule) bloudListCatalog(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in catalogSearchInput,
) (*mcp.CallToolResult, mcpCatalogList, error) {
	appList, err := m.catalog.GetAll()
	if err != nil {
		return nil, mcpCatalogList{}, err
	}
	installedIDs, err := m.apps.GetInstalledCatalogIDs()
	if err != nil {
		return nil, mcpCatalogList{}, err
	}
	installed := make(map[string]bool, len(installedIDs))
	for _, id := range installedIDs {
		installed[id] = true
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	out := mcpCatalogList{Apps: make([]mcpCatalogApp, 0, len(appList))}
	for _, app := range appList {
		if app.IsSystem || app.AgentRuntime || len(app.AgentToolsFor) > 0 {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(app.CatalogID + " " + app.DisplayName + " " + app.Description + " " + app.Category + " " + strings.Join(app.Tags, " "))
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		out.Apps = append(out.Apps, mcpCatalogApp{
			CatalogID:   app.CatalogID,
			DisplayName: app.DisplayName,
			Description: app.Description,
			Category:    app.Category,
			Installed:   installed[app.CatalogID],
		})
	}
	sort.Slice(out.Apps, func(i, j int) bool { return out.Apps[i].CatalogID < out.Apps[j].CatalogID })
	return nil, out, nil
}
