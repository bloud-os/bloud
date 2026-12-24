// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/google/uuid"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---- Settings ----

// registerMCPControlPlaneWriteMoreTools registers the settings, user, and
// external-app write tools, next to the handlers they call.
func registerMCPControlPlaneWriteMoreTools(server *mcp.Server, mod *mcpModule) {
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_set_setting",
		Description: "Write one allowlisted instance setting: public_url, " +
			"timezone, or mcp_write_enabled. Requires MCP writes enabled. " +
			"Input: {\"key\": \"<key>\", \"value\": \"<value>\"}.",
	}, func(in setSettingInput) string { return in.Key }, mod.bloudSetSetting)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_create_user",
		Description: "Create a managed user. Requires MCP writes enabled. " +
			"Input: {\"username\": \"<name>\", \"password\": \"<password>\", \"role\": \"member|admin\"}.",
	}, func(in createUserInput) string { return in.Username }, mod.bloudCreateUser)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_delete_user",
		Description: "Delete a managed user. Destructive: requires MCP writes " +
			"enabled and a confirm argument exactly equal to the username. " +
			"Input: {\"username\": \"<name>\", \"confirm\": \"<name>\"}.",
	}, func(in deleteUserInput) string { return in.Username }, mod.bloudDeleteUser)
	addMCPTool(server, mod, &mcp.Tool{
		Name: "bloud_add_external_app",
		Description: "Add an external app: a launcher tile, or a provider that " +
			"stands in for a catalog app Bloud does not run. Requires MCP writes " +
			"enabled. Never returns credential values. Input: {\"kind\": " +
			"\"launcher|provider\", \"source\": \"app:<id>|contract:<name>\", \"name\": \"<name>\", " +
			"\"url\": \"<url>\", \"icon\": \"<icon>\", \"values\": {...}, \"secrets\": {...}}.",
	}, func(in addExternalAppInput) string { return strings.TrimSpace(in.Name) }, mod.bloudAddExternalApp)
}

// mcpSettingKeys names the settings keys bloud_set_setting may write. The
// list is the whole allowlist: a key outside it, including any secret-bearing
// row, is a tool error that names the allowed keys, and no secret is ever
// returned.
const mcpSettingKeys = "public_url, timezone, mcp_write_enabled"

// setSettingInput is the bloud_set_setting argument: one allowlisted key and
// the value to store.
type setSettingInput struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// setSettingDoc is the bloud_set_setting result: the key and the canonical
// stored value.
type setSettingDoc struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// bloudSetSetting writes one allowlisted settings row through the same
// methods the settings handlers use: the address and the clock are parsed by
// their own parsers, stored, and followed by a reconcile pass; the write gate
// is stored as the literal "true" or "false". An unknown key is refused with
// an error that names the allowed keys.
func (m *mcpModule) bloudSetSetting(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in setSettingInput,
) (*mcp.CallToolResult, setSettingDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, setSettingDoc{}, err
	}
	switch in.Key {
	case store.SettingPublicURL:
		value, err := m.settingsMod.SetPublicURL(in.Value)
		if err != nil {
			return nil, setSettingDoc{}, err
		}
		return nil, setSettingDoc{Key: in.Key, Value: value}, nil
	case store.SettingTimezone:
		value, err := m.settingsMod.SetTimezone(in.Value)
		if err != nil {
			return nil, setSettingDoc{}, err
		}
		return nil, setSettingDoc{Key: in.Key, Value: value}, nil
	case store.SettingMCPWriteEnabled:
		if err := m.settingsMod.SetMCPWriteEnabled(in.Value); err != nil {
			return nil, setSettingDoc{}, err
		}
		// The input and the result carry the same two fields, so the stored
		// value is the canonical echo of what was written.
		return nil, setSettingDoc(in), nil
	default:
		return nil, setSettingDoc{}, fmt.Errorf("unknown setting %q: allowed keys are %s", in.Key, mcpSettingKeys)
	}
}

// ---- Users ----

// createUserInput is the bloud_create_user argument: the username, the
// password, and the role. The role defaults to member; any other value is a
// tool error.
type createUserInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role,omitempty"`
}

// bloudCreateUser creates a managed user through the same method the admin
// handler uses: the identity provider create, the admin group for an admin
// role, and the local preferences. The activity event carries the username,
// never the password.
func (m *mcpModule) bloudCreateUser(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in createUserInput,
) (*mcp.CallToolResult, createdUser, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, createdUser{}, err
	}
	created, err := m.settingsMod.CreateManagedUser(ctx, in.Username, in.Password, store.Role(in.Role))
	if err != nil {
		return nil, createdUser{}, err
	}
	return nil, created, nil
}

// deleteUserInput is the bloud_delete_user argument: the username and the
// exact confirmation.
type deleteUserInput struct {
	Username string `json:"username"`
	Confirm  string `json:"confirm,omitempty"`
}

// deleteUserDoc is the bloud_delete_user result.
type deleteUserDoc struct {
	Status string `json:"status"`
}

// bloudDeleteUser deletes a managed user through the same method the admin
// handler uses. It is the danger tier: the write gate plus a confirm argument
// exactly equal to the username.
func (m *mcpModule) bloudDeleteUser(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in deleteUserInput,
) (*mcp.CallToolResult, deleteUserDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, deleteUserDoc{}, err
	}
	if strings.TrimSpace(in.Username) == "" {
		return nil, deleteUserDoc{}, errors.New("username is required")
	}
	if err := m.requireConfirmation(in.Confirm, in.Username); err != nil {
		return nil, deleteUserDoc{}, err
	}
	if err := m.settingsMod.DeleteManagedUser(ctx, in.Username); err != nil {
		return nil, deleteUserDoc{}, err
	}
	return nil, deleteUserDoc{Status: "deleted"}, nil
}

// ---- External apps ----

// addExternalAppDoc is the bloud_add_external_app result: the same shape the
// external-apps handler answers with. Credential values are never included:
// the app names the contracts that carry one, never the values.
type addExternalAppDoc struct {
	Status   string              `json:"status"`
	IntentID string              `json:"intentId"`
	App      externalAppResponse `json:"app"`
}

// addExternalAppInput is the bloud_add_external_app argument: the same field
// names as setExternalAppRequest, with the fields the validator may answer
// for left optional on the wire. kind defaults to launcher and the role of
// each field is decided by validateSpec, the one validation both surfaces use.
type addExternalAppInput struct {
	Kind    string                       `json:"kind,omitempty"`
	Source  string                       `json:"source,omitempty"`
	Name    string                       `json:"name,omitempty"`
	URL     string                       `json:"url,omitempty"`
	Icon    string                       `json:"icon,omitempty"`
	Values  map[string]map[string]string `json:"values,omitempty"`
	Secrets map[string]string            `json:"secrets,omitempty"`
}

// bloudAddExternalApp validates the request through the same validation the
// external-apps handler uses, with a fresh UUID, and submits an add intent.
// It never writes the store itself: the orchestrator is the single writer.
func (m *mcpModule) bloudAddExternalApp(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in addExternalAppInput,
) (*mcp.CallToolResult, addExternalAppDoc, error) {
	if err := m.requireWrite(ctx); err != nil {
		return nil, addExternalAppDoc{}, err
	}
	if m.externalMod == nil {
		return nil, addExternalAppDoc{}, errors.New("external apps are not available")
	}
	if m.externalMod.orch == nil {
		return nil, addExternalAppDoc{}, errors.New("orchestrator not available")
	}
	// The input carries the same fields as the HTTP request body, so the
	// conversion hands the shared validator exactly what it would decode.
	req := setExternalAppRequest(in)
	spec, err := m.externalMod.validateSpec(req, uuid.NewString())
	if err != nil {
		return nil, addExternalAppDoc{}, err
	}
	intent := orchestrator.NewAddExternalAppIntent(spec)
	m.externalMod.orch.Submit(intent)
	return nil, addExternalAppDoc{
		Status:   "accepted",
		IntentID: intent.IntentID(),
		App:      m.externalMod.readBack(spec),
	}, nil
}
