// SPDX-License-Identifier: AGPL-3.0-only

package mcp

// Tier is the risk tier of one bloud-mcp tool: read tools change nothing,
// change tools modify instance state, and destructive tools can remove or
// delete user data.
type Tier string

const (
	TierRead        Tier = "read"
	TierChange      Tier = "change"
	TierDestructive Tier = "destructive"
)

// ToolSpec is one entry in the bloud-mcp tool table. Effect, EffectClearData,
// ApprovalTitle, and ApprovalTitleClearData use {{name}} placeholders for the
// call target. A change or destructive tool sets the approval policy, the
// approval card heading, and the effect wording from the same entry.
type ToolSpec struct {
	Name                   string
	Tier                   Tier
	Effect                 string
	EffectClearData        string
	ApprovalTitle          string
	ApprovalTitleClearData string
}

// ToolTable is the single description of every bloud-mcp tool. The host-agent
// registers the MCP tools from it, and every registered tool must have one
// entry in either direction.
var ToolTable = []ToolSpec{
	{
		Name:   "bloud_wiring",
		Tier:   TierRead,
		Effect: "Reports which declared integration contracts on {{instance}} are satisfied.",
	},
	{
		Name:   "bloud_app_logs",
		Tier:   TierRead,
		Effect: "Reads recent log lines from {{app}}.",
	},
	{
		Name:   "bloud_list_apps",
		Tier:   TierRead,
		Effect: "Lists the apps installed on {{instance}}.",
	},
	{
		Name:   "bloud_list_catalog",
		Tier:   TierRead,
		Effect: "Lists or searches the apps available to install on {{instance}}.",
	},
	{
		Name:   "bloud_app_status",
		Tier:   TierRead,
		Effect: "Reports the status of {{app}} and its containers.",
	},
	{
		Name:   "bloud_get_settings",
		Tier:   TierRead,
		Effect: "Reports the address and timezone of {{instance}}.",
	},
	{
		Name:   "bloud_list_users",
		Tier:   TierRead,
		Effect: "Lists the managed users on {{instance}}.",
	},
	{
		Name:   "bloud_list_external_apps",
		Tier:   TierRead,
		Effect: "Lists the external apps registered on {{instance}}.",
	},
	{
		Name:   "bloud_get_app_config_schema",
		Tier:   TierRead,
		Effect: "Reports the config schema of {{app}}.",
	},
	{
		Name:   "bloud_get_app_config",
		Tier:   TierRead,
		Effect: "Reports the effective config of {{app}}.",
	},
	{
		Name:          "bloud_install_app",
		Tier:          TierChange,
		Effect:        "Installs {{app}} and the apps it requires.",
		ApprovalTitle: "Install {{app}}",
	},
	{
		Name:          "bloud_rename_app",
		Tier:          TierChange,
		Effect:        "Renames {{app}} to {{displayName}}.",
		ApprovalTitle: "Rename {{app}} to {{displayName}}",
	},
	{
		Name:          "bloud_refresh_catalog",
		Tier:          TierChange,
		Effect:        "Reloads the app catalog on {{instance}}.",
		ApprovalTitle: "Reload the app catalog",
	},
	{
		Name:          "bloud_set_app_config",
		Tier:          TierChange,
		Effect:        "Changes the {{key}} config value of {{app}}.",
		ApprovalTitle: "Change {{key}} on {{app}}",
	},
	{
		Name:          "bloud_set_setting",
		Tier:          TierChange,
		Effect:        "Changes the {{key}} setting.",
		ApprovalTitle: "Change the {{key}} setting",
	},
	{
		Name:          "bloud_create_user",
		Tier:          TierChange,
		Effect:        "Creates the user {{username}}.",
		ApprovalTitle: "Create user {{username}}",
	},
	{
		Name:          "bloud_add_external_app",
		Tier:          TierChange,
		Effect:        "Adds the external app {{name}}.",
		ApprovalTitle: "Add {{name}}",
	},
	{
		Name:                   "bloud_uninstall_app",
		Tier:                   TierDestructive,
		Effect:                 "Removes {{app}} and its containers. Its data stays on disk.",
		EffectClearData:        "Removes {{app}} and deletes its data.",
		ApprovalTitle:          "Uninstall {{app}}",
		ApprovalTitleClearData: "Uninstall {{app}} and delete its data",
	},
	{
		Name:          "bloud_delete_user",
		Tier:          TierDestructive,
		Effect:        "Deletes the user account for {{username}}.",
		ApprovalTitle: "Delete user {{username}}",
	},
	{
		Name:          "bloud_app_exec",
		Tier:          TierDestructive,
		Effect:        "Runs one command in the container for {{app}}.",
		ApprovalTitle: "Run a command inside {{app}}",
	},
}

// ToolSpecFor returns the table entry for name.
func ToolSpecFor(name string) (ToolSpec, bool) {
	for _, spec := range ToolTable {
		if spec.Name == name {
			return spec, true
		}
	}
	return ToolSpec{}, false
}
