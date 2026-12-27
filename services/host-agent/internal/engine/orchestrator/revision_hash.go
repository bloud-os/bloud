// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"time"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

type edgeHashInput struct {
	Contract string
	Requires []string
	Ref      bindings.ProviderRef
	Payload  any
}

type edgeSnapshot struct {
	Installed     bool
	SecretHash    string
	AddressHash   string
	PublicURLHash string
}

var integrationContractByField = map[string]string{
	"PVRs":              "pvr",
	"ProwlarrServers":   "prowlarr",
	"RequestManagers":   "requestManager",
	"MediaServers":      "mediaServer",
	"DownloadClients":   "downloadClient",
	"SSO":               "sso",
	"ModelSources":      "modelSource",
	"Inference":         "inference",
	"Transcription":     "transcription",
	"Embeddings":        "embeddings",
	"Speech":            "tts",
	"MCPServers":        "mcp",
	"Memories":          "memory",
	"AppAPIs":           "appApi",
	"AgentAPIs":         "agentApi",
	"CalDAVServers":     "caldav",
	"ICSFeeds":          "icsFeed",
	"MatrixBots":        "matrixBot",
	"MatrixHomeservers": "matrixHomeserver",
}

// desiredEdgeHash returns the canonical SHA-256 commitment for one edge's
// resolved inputs. Map keys are sorted and the field order is fixed, so the
// same inputs always hash the same.
func desiredEdgeHash(args ...any) string {
	return canonicalHash(args...)
}

// nodeConfigHash returns the canonical SHA-256 commitment for one node's
// bootstrap inputs and its edge hashes.
func nodeConfigHash(args ...any) string {
	return canonicalHash(args...)
}

func canonicalHash(args ...any) string {
	data, err := json.Marshal(canonicalValue(reflect.ValueOf(args)))
	if err != nil {
		data = []byte(fmt.Sprintf("%#v", args))
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func canonicalValue(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		return canonicalValue(v.Elem())
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint()
	case reflect.Float32, reflect.Float64:
		return v.Float()
	case reflect.Struct:
		return canonicalStruct(v)
	case reflect.Map:
		return canonicalMap(v)
	case reflect.Slice, reflect.Array:
		return canonicalSlice(v)
	default:
		if v.CanInterface() {
			return v.Interface()
		}
		return nil
	}
}

func canonicalStruct(v reflect.Value) any {
	t := v.Type()
	out := make([]any, 0, v.NumField()*2)
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		out = append(out, field.Name, canonicalValue(v.Field(i)))
	}
	return []any{"struct", t.String(), out}
}

func canonicalMap(v reflect.Value) any {
	if v.IsNil() {
		return map[string]any{}
	}
	out := make(map[string]any, v.Len())
	for _, key := range v.MapKeys() {
		out[fmt.Sprint(canonicalValue(key))] = canonicalValue(v.MapIndex(key))
	}
	return out
}

func canonicalSlice(v reflect.Value) any {
	if v.Kind() == reflect.Slice && v.IsNil() {
		return []any{}
	}
	if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
		return v.Bytes()
	}
	if v.Type().Elem().Kind() == reflect.String {
		items := make([]string, v.Len())
		for i := 0; i < v.Len(); i++ {
			items[i] = v.Index(i).String()
		}
		return items
	}
	out := make([]any, 0, v.Len())
	for i := 0; i < v.Len(); i++ {
		out = append(out, canonicalValue(v.Index(i)))
	}
	return out
}

func (o *Orchestrator) bindingForEdge(
	integrations bindings.Integrations,
	contract, provider string,
) (bindings.ProviderRef, any) {
	v := reflect.ValueOf(integrations)
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		if integrationContractByField[t.Field(i).Name] != contract {
			continue
		}
		slice := v.Field(i)
		for j := 0; j < slice.Len(); j++ {
			elem := slice.Index(j)
			pr := elem.FieldByName("ProviderRef")
			if !pr.IsValid() {
				continue
			}
			ref := pr.Interface().(bindings.ProviderRef)
			if ref.App == provider {
				return ref, elem.Interface()
			}
		}
	}
	return bindings.ProviderRef{}, nil
}

func snapshotEdge(in edgeHashInput) edgeSnapshot {
	secret := payloadFields(in.Payload, isSecretField)
	address := []any{in.Ref.Kind, in.Ref.App, in.Ref.Node, in.Ref.Port, in.Ref.BaseURL, in.Ref.LocalURL}
	address = append(address, payloadFields(in.Payload, isAddressField)...)
	publicURL := payloadFields(in.Payload, func(sf reflect.StructField) bool { return sf.Name == "PublicURL" })
	return edgeSnapshot{
		Installed:     in.Ref.Installed,
		SecretHash:    canonicalHash(secret),
		AddressHash:   canonicalHash(address),
		PublicURLHash: canonicalHash(publicURL),
	}
}

func isSecretField(sf reflect.StructField) bool {
	if sf.Type == reflect.TypeOf(bindings.Secret("")) {
		return true
	}
	switch sf.Name {
	case "APIKey", "APIToken", "Token", "Password", "AdminPassword", "AccessToken", "ClientSecret":
		return true
	}
	return false
}

func isAddressField(sf reflect.StructField) bool {
	switch sf.Name {
	case "Endpoint", "BaseURL", "LocalURL", "Node", "Port":
		return true
	}
	return false
}

func payloadFields(payload any, match func(reflect.StructField) bool) []any {
	if payload == nil {
		return nil
	}
	v := reflect.ValueOf(payload)
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return []any{canonicalValue(v)}
	}
	t := v.Type()
	var out []any
	for i := 0; i < v.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" || sf.Name == "ProviderRef" {
			continue
		}
		if !match(sf) {
			continue
		}
		out = append(out, sf.Name, canonicalValue(v.Field(i)))
	}
	return out
}

// applyPassEdges marks the integration edges of each owner applied only when
// every configuration-bearing node of that owner succeeded in this pass. A
// multi-container app shares one edge row set across its configurator nodes,
// so one node succeeding cannot mark another node's failed edge applied.
func (o *Orchestrator) applyPassEdges() {
	if o.revisions == nil || o.catalog == nil {
		return
	}
	o.revisionsMu.Lock()
	defer o.revisionsMu.Unlock()
	results := o.configSuccess
	readBacks := o.configReadBacks
	o.configSuccess = nil
	o.configReadBacks = nil
	owners := make([]string, 0, len(results))
	for owner := range results {
		owners = append(owners, owner)
	}
	sort.Strings(owners)
	now := time.Now().UTC().Format(time.RFC3339)
	for _, owner := range owners {
		succeeded := results[owner]
		if len(succeeded) == 0 || !o.allConfigNodesSucceeded(owner, succeeded) {
			continue
		}
		contracts := make([]string, 0, len(readBacks[owner]))
		for contract := range readBacks[owner] {
			contracts = append(contracts, contract)
		}
		sort.Strings(contracts)
		o.applyOwnerEdgesLocked(owner, now, contracts)
	}
}

func (o *Orchestrator) allConfigNodesSucceeded(owner string, succeeded map[string]bool) bool {
	catalogApp, err := o.catalog.Get(owner)
	if err != nil || catalogApp == nil {
		return true
	}
	for _, nodeID := range nodeIDsForApp(owner, catalogApp) {
		if o.getConfigurator(nodeID) == nil {
			continue
		}
		if !succeeded[nodeID] {
			return false
		}
	}
	return true
}

func (o *Orchestrator) applyOwnerEdgesLocked(owner, now string, contracts []string) {
	rows, err := o.revisions.GetByConsumer(owner)
	if err != nil {
		o.logger.Warn("failed to read integration revisions for apply", "consumer", owner, "error", err)
		return
	}
	wanted := make(map[string]bool, len(contracts))
	for _, contract := range contracts {
		wanted[contract] = true
	}
	for _, row := range rows {
		needsApply := row.Desired != "" && !revisionApplied(row)
		readBack := wanted[row.Contract]
		if !needsApply && !readBack {
			continue
		}
		if readBack {
			row.VerifiedAt = now
			row.VerifyMismatch = false
			row.LastError = ""
		}
		if needsApply {
			row.Applied = row.Desired
			row.AppliedAt = now
			row.Reason = ""
			row.VerifyMismatch = false
			row.LastError = ""
		}
		if err := o.revisions.Upsert(row); err != nil {
			o.logger.Warn("failed to record applied integration revision", "consumer", row.Consumer, "error", err)
		}
	}
}

func staleEdgeReason(prev, cur edgeSnapshot, hasPrev bool) string {
	if !hasPrev {
		return "catalog metadata changed"
	}
	switch {
	case prev.Installed != cur.Installed:
		if cur.Installed {
			return "provider installed"
		}
		return "provider uninstalled"
	case prev.SecretHash != cur.SecretHash:
		return "provider credential changed"
	case prev.AddressHash != cur.AddressHash:
		return "provider address changed"
	case prev.PublicURLHash != cur.PublicURLHash:
		return "public URL changed"
	default:
		return "catalog metadata changed"
	}
}

func nodeBootstrapHash(state *configurator.AppState) (string, string) {
	publicURL := ""
	if state.PrimaryBaseURL != nil {
		publicURL = state.PrimaryBaseURL()
	}
	bootstrap := canonicalHash(nodeBootstrapInput{
		SSOEnabled: state.SSOEnabled,
		LDAP:       state.LDAP,
		OIDC:       state.OIDC,
		Config:     state.Config,
		PublicURL:  publicURL,
	})
	return bootstrap, publicURL
}

func (o *Orchestrator) desiredNodeConfigHashForApp(
	appName string,
	catalogApp *catalog.App,
	state *configurator.AppState,
	installed map[string]bool,
	external externalRegistry,
) string {
	var entries []edgeHashEntry
	for _, item := range o.edgeInputsForApp(appName, catalogApp, state.Integrations, installed, external) {
		entries = append(entries, edgeHashEntry{
			Consumer: item.key.Consumer,
			Contract: item.key.Contract,
			Provider: item.key.Provider,
			Desired:  desiredEdgeHash(item.input),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Contract != entries[j].Contract {
			return entries[i].Contract < entries[j].Contract
		}
		return entries[i].Provider < entries[j].Provider
	})
	bootstrap, _ := nodeBootstrapHash(state)
	return nodeConfigHash(bootstrap, entries)
}

func (o *Orchestrator) currentNodeDesiredHash(owner string, catalogApp *catalog.App) (string, bool) {
	apps, err := o.appStore.GetAll()
	if err != nil {
		o.logger.Warn("failed to read installed apps for revision gate", "consumer", owner, "error", err)
		return "", false
	}
	installed := make(map[string]bool, len(apps))
	for _, app := range apps {
		installed[app.CatalogID] = true
	}
	state := o.buildAppState(owner)
	return o.desiredNodeConfigHashForApp(owner, catalogApp, state, installed, o.loadExternalRegistry()), true
}

func (o *Orchestrator) ownerEdgesClean(owner string) bool {
	edges, err := o.revisions.GetByConsumer(owner)
	if err != nil {
		o.logger.Warn("failed to read integration revisions for gate", "consumer", owner, "error", err)
		return false
	}
	for _, edge := range edges {
		if !revisionApplied(edge) {
			return false
		}
	}
	return true
}

// nodeRevisionClean reports whether a RUNNING node can skip its config phases.
// It recomputes the desired node hash from the current bootstrap inputs and
// edge desired hashes, then requires the node and every edge row to be applied
// without a read-back mismatch or error.
func (o *Orchestrator) nodeRevisionClean(id string) bool {
	if o.revisions == nil || o.catalog == nil || o.appStore == nil {
		return false
	}
	owner := o.ownerApp(id)
	catalogApp, err := o.catalog.Get(owner)
	if err != nil || catalogApp == nil {
		return false
	}
	row, err := o.revisions.GetNode(id)
	if err != nil {
		o.logger.Warn("failed to read node config revision", "node", id, "error", err)
		return false
	}
	if row == nil || !revisionAppliedNode(row) {
		return false
	}
	desired, ok := o.currentNodeDesiredHash(owner, catalogApp)
	if !ok || row.Desired != desired || row.Applied != desired {
		return false
	}
	return o.ownerEdgesClean(owner)
}
