// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

func routeManifestDrift(mounted []string, manifest []RouteSpec) (unlisted, unmatched []string) {
	manifestKeys := make(map[string]bool, len(manifest))
	for _, spec := range manifest {
		manifestKeys[routeKey(spec.Method, spec.Path)] = true
	}
	mountedKeys := make(map[string]bool, len(mounted))
	for _, key := range mounted {
		mountedKeys[key] = true
		if !manifestKeys[key] {
			unlisted = append(unlisted, key)
		}
	}
	for key := range manifestKeys {
		if !mountedKeys[key] {
			unmatched = append(unmatched, key)
		}
	}
	sort.Strings(unlisted)
	sort.Strings(unmatched)
	return unlisted, unmatched
}

// OpenAPIDocument renders the API manifest and its Go payload types as an
// OpenAPI 3.1 JSON document.
func OpenAPIDocument() ([]byte, error) {
	gen := &schemaGenerator{
		schemas:    map[string]any{},
		names:      map[reflect.Type]string{},
		inProgress: map[reflect.Type]bool{},
	}
	gen.addEventBusType()

	paths := map[string]any{}
	for _, spec := range RouteManifest() {
		item, ok := paths[spec.Path].(map[string]any)
		if !ok {
			item = map[string]any{}
			paths[spec.Path] = item
		}
		operation, err := gen.operation(spec)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", spec.Method, spec.Path, err)
		}
		item[strings.ToLower(spec.Method)] = operation
	}

	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "Bloud host-agent HTTP API",
			"version": "0.1.0",
			"description": "HTTP API for the Bloud host agent. The /mcp endpoint is excluded " +
				"from this document because its tools use their own protocol. " +
				"Server-sent event streams list their event names in x-sse-events.",
		},
		"paths": paths,
		"components": map[string]any{
			"schemas": gen.schemas,
		},
		"x-eventbus-event-types": eventBusEventTypes(),
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func eventBusEventTypes() []string {
	return []string{
		string(eventbus.TypeAppsChanged),
		string(eventbus.TypeAppStatus),
		string(eventbus.TypeElementAdded),
		string(eventbus.TypeElementRemoved),
		string(eventbus.TypeNode),
		string(eventbus.TypeActivity),
		string(eventbus.TypePull),
	}
}

type schemaGenerator struct {
	schemas    map[string]any
	names      map[reflect.Type]string
	inProgress map[reflect.Type]bool
}

func (g *schemaGenerator) operation(spec RouteSpec) (map[string]any, error) {
	op := map[string]any{"x-auth-tier": string(spec.Auth), "responses": map[string]any{}}
	if params := pathParameters(spec.Path); len(params) > 0 {
		op["parameters"] = params
	}
	if spec.Request != nil {
		schema, err := g.schemaForType(reflect.TypeOf(spec.Request))
		if err != nil {
			return nil, err
		}
		op["requestBody"] = map[string]any{
			"required": !spec.OptionalRequest,
			"content":  map[string]any{"application/json": map[string]any{"schema": schema}},
		}
	}
	responses := op["responses"].(map[string]any)
	success, err := g.successResponse(spec)
	if err != nil {
		return nil, err
	}
	responses[strconv.Itoa(spec.SuccessStatus)] = success
	events, err := g.sseEvents(spec)
	if err != nil {
		return nil, err
	}
	if len(events) > 0 {
		op["x-sse-events"] = events
	}
	for _, status := range spec.ErrorStatuses {
		if err := g.addHandlerError(responses, spec, status); err != nil {
			return nil, err
		}
	}
	if err := g.addMiddlewareErrors(responses, spec); err != nil {
		return nil, err
	}
	if err := g.addBootstrapStartingError(responses, spec.Path); err != nil {
		return nil, err
	}
	return op, nil
}

func (g *schemaGenerator) sseEvents(spec RouteSpec) ([]any, error) {
	if spec.ContentType != "text/event-stream" || len(spec.Events) == 0 {
		return nil, nil
	}
	events := make([]any, 0, len(spec.Events))
	for _, ev := range spec.Events {
		schema, err := g.sseEventSchema(ev)
		if err != nil {
			return nil, err
		}
		events = append(events, map[string]any{"event": ev.Name, "schema": schema})
	}
	return events, nil
}

func (g *schemaGenerator) sseEventSchema(ev SSEEventSpec) (any, error) {
	if len(ev.Variants) == 0 {
		return g.schemaForType(reflect.TypeOf(ev.Type))
	}
	oneOf := make([]any, 0, len(ev.Variants))
	mapping := map[string]any{}
	for _, variant := range ev.Variants {
		schema, err := g.schemaForType(reflect.TypeOf(variant.Type))
		if err != nil {
			return nil, err
		}
		oneOf = append(oneOf, schema)
		if ref, ok := schema.(map[string]any)["$ref"].(string); variant.Discriminator != "" && ok {
			mapping[variant.Discriminator] = ref
		}
	}
	schema := map[string]any{"oneOf": oneOf}
	if len(mapping) > 0 {
		schema["discriminator"] = map[string]any{"propertyName": "type", "mapping": mapping}
	}
	return schema, nil
}

func (g *schemaGenerator) successResponse(spec RouteSpec) (map[string]any, error) {
	resp := map[string]any{"description": descriptionForStatus(spec.SuccessStatus)}
	if spec.ContentType == "" {
		return resp, nil
	}
	var schema any
	if spec.Response != nil {
		var err error
		schema, err = g.schemaForType(reflect.TypeOf(spec.Response))
		if err != nil {
			return nil, err
		}
	} else if spec.ContentType == "image/png" {
		schema = map[string]any{"type": "string", "format": "binary"}
	} else {
		schema = map[string]any{"type": "string"}
	}
	resp["content"] = map[string]any{spec.ContentType: map[string]any{"schema": schema}}
	return resp, nil
}

func (g *schemaGenerator) addHandlerError(responses map[string]any, spec RouteSpec, status int) error {
	contentType := spec.ErrorContentType
	if contentType == "" {
		contentType = "application/json"
	}
	payload := routeErrorResponse(spec, status)
	if contentType == "text/plain" && payload == nil {
		g.addResponseContent(responses, status, "text/plain", map[string]any{"type": "string"})
		return nil
	}
	if payload == nil {
		ensureResponse(responses, status)
		return nil
	}
	schema, err := g.schemaForType(reflect.TypeOf(payload))
	if err != nil {
		return err
	}
	g.addResponseContent(responses, status, contentType, schema)
	return nil
}

// addMiddlewareErrors models authMiddlewareFn and adminMiddlewareFn separately
// from handler errors: they always answer with a JSON ErrorResponse.
func (g *schemaGenerator) addMiddlewareErrors(responses map[string]any, spec RouteSpec) error {
	if spec.Auth != AuthSession && spec.Auth != AuthAdmin {
		return nil
	}
	schema, err := g.schemaForType(reflect.TypeOf(errResp))
	if err != nil {
		return err
	}
	g.addResponseContent(responses, http.StatusUnauthorized, "application/json", schema)
	g.addResponseContent(responses, http.StatusInternalServerError, "application/json", schema)
	if spec.Auth == AuthAdmin {
		g.addResponseContent(responses, http.StatusForbidden, "application/json", schema)
	}
	return nil
}

// addBootstrapStartingError adds the bootstrap gate's 503 {"error":"starting"}
// answer to every route it gates while the system converges.
func (g *schemaGenerator) addBootstrapStartingError(responses map[string]any, path string) error {
	if !answersStarting(path) {
		return nil
	}
	schema, err := g.schemaForType(reflect.TypeOf(errResp))
	if err != nil {
		return err
	}
	g.addResponseContent(responses, http.StatusServiceUnavailable, "application/json", schema)
	return nil
}

func ensureResponse(responses map[string]any, status int) map[string]any {
	key := strconv.Itoa(status)
	if resp, ok := responses[key].(map[string]any); ok {
		return resp
	}
	resp := map[string]any{"description": descriptionForStatus(status)}
	responses[key] = resp
	return resp
}

func (g *schemaGenerator) addResponseContent(responses map[string]any, status int, contentType string, schema any) {
	resp := ensureResponse(responses, status)
	content, ok := resp["content"].(map[string]any)
	if !ok {
		content = map[string]any{}
		resp["content"] = content
	}
	media, ok := content[contentType].(map[string]any)
	if !ok {
		content[contentType] = map[string]any{"schema": schema}
		return
	}
	media["schema"] = mergeSchema(media["schema"], schema)
}

func mergeSchema(existing, added any) any {
	if reflect.DeepEqual(existing, added) {
		return existing
	}
	if m, ok := existing.(map[string]any); ok {
		if oneOf, ok := m["oneOf"].([]any); ok {
			for _, item := range oneOf {
				if reflect.DeepEqual(item, added) {
					return existing
				}
			}
			m["oneOf"] = append(oneOf, added)
			return m
		}
	}
	return map[string]any{"oneOf": []any{existing, added}}
}

func descriptionForStatus(status int) string {
	if text := http.StatusText(status); text != "" {
		return text
	}
	return "Response"
}

func pathParameters(pattern string) []any {
	var out []any
	for _, part := range strings.Split(pattern, "/") {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			name := strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}")
			out = append(out, map[string]any{"name": name, "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
		}
	}
	return out
}

func (g *schemaGenerator) addEventBusType() {
	g.schemas["EventBusEventType"] = map[string]any{"type": "string", "enum": eventBusEventTypes()}
}

var enumValues = map[reflect.Type][]string{
	reflect.TypeOf(store.Role("")): {
		string(store.RoleAdmin), string(store.RoleMember),
	},
	reflect.TypeOf(store.AppStatus("")): {
		string(store.AppStatusInstalling), string(store.AppStatusUninstalling),
		string(store.AppStatusRunning), string(store.AppStatusError), string(store.AppStatusStopped),
	},
	reflect.TypeOf(store.OperationType("")): {
		string(store.OpTypeInstall), string(store.OpTypeUninstall), string(store.OpTypeReconcile),
	},
	reflect.TypeOf(store.OperationPhase("")): {
		string(store.OpPhasePlanning), string(store.OpPhaseTopology), string(store.OpPhasePrestart),
		string(store.OpPhaseHealth), string(store.OpPhasePoststart), string(store.OpPhaseComplete),
	},
	reflect.TypeOf(store.OperationStatus("")): {
		string(store.OpStatusRunning), string(store.OpStatusFailed), string(store.OpStatusDone),
	},
	reflect.TypeOf(catalog.ClientReveal("")): {
		string(catalog.ClientRevealNever), string(catalog.ClientRevealOnce), string(catalog.ClientRevealAlways),
	},
	reflect.TypeOf(catalog.ClientRotate("")): {
		string(catalog.ClientRotateBloud), string(catalog.ClientRotateProvider), string(catalog.ClientRotateNone),
	},
	reflect.TypeOf(eventbus.Type("")): eventBusEventTypes(),
}

func (g *schemaGenerator) schemaForType(t reflect.Type) (any, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeOf(time.Time{}) {
		return map[string]any{"type": "string", "format": "date-time"}, nil
	}
	if t.PkgPath() != "" && t.Name() != "" {
		if name, ok := g.names[t]; ok {
			return map[string]any{"$ref": "#/components/schemas/" + name}, nil
		}
		name := g.componentName(t)
		g.names[t] = name
		g.schemas[name] = map[string]any{"type": "object"}
		schema, err := g.inlineSchema(t)
		if err != nil {
			return nil, err
		}
		g.schemas[name] = schema
		return map[string]any{"$ref": "#/components/schemas/" + name}, nil
	}
	return g.inlineSchema(t)
}

func (g *schemaGenerator) componentName(t reflect.Type) string {
	name := t.Name()
	if name == "" {
		name = "Type"
	}
	for existing, existingName := range g.names {
		if existingName == name && existing != t {
			return packagePrefix(t.PkgPath()) + "_" + name
		}
	}
	return name
}

func packagePrefix(pkgPath string) string {
	parts := strings.Split(pkgPath, "/")
	if len(parts) == 0 {
		return "api"
	}
	return parts[len(parts)-1]
}

func (g *schemaGenerator) inlineSchema(t reflect.Type) (any, error) {
	if schema, ok := specialSchema(t); ok {
		return schema, nil
	}
	switch {
	case t.Kind() == reflect.Bool:
		return map[string]any{"type": "boolean"}, nil
	case isIntegerKind(t.Kind()):
		return map[string]any{"type": "integer"}, nil
	case t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64:
		return map[string]any{"type": "number"}, nil
	case t.Kind() == reflect.String:
		return map[string]any{"type": "string"}, nil
	case t.Kind() == reflect.Interface:
		return openObjectSchema(), nil
	case t.Kind() == reflect.Slice || t.Kind() == reflect.Array:
		return g.arraySchema(t)
	case t.Kind() == reflect.Map:
		return g.mapSchema(t)
	case t.Kind() == reflect.Struct:
		return g.structSchema(t)
	default:
		return openObjectSchema(), nil
	}
}

func specialSchema(t reflect.Type) (any, bool) {
	if t == reflect.TypeOf(time.Time{}) {
		return map[string]any{"type": "string", "format": "date-time"}, true
	}
	if enum, ok := enumValues[t]; ok {
		return map[string]any{"type": "string", "enum": enum}, true
	}
	if t.Name() == "RawMessage" && t.PkgPath() == "encoding/json" {
		return openObjectSchema(), true
	}
	return nil, false
}

func openObjectSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": true}
}

func isIntegerKind(kind reflect.Kind) bool {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	default:
		return false
	}
}

func (g *schemaGenerator) arraySchema(t reflect.Type) (any, error) {
	if t.Elem().Kind() == reflect.Uint8 {
		return map[string]any{"type": "string", "format": "byte"}, nil
	}
	item, err := g.schemaForType(t.Elem())
	if err != nil {
		return nil, err
	}
	return map[string]any{"type": "array", "items": item}, nil
}

func (g *schemaGenerator) mapSchema(t reflect.Type) (any, error) {
	if t.Key().Kind() != reflect.String || t.Elem().Kind() == reflect.Interface {
		return openObjectSchema(), nil
	}
	value, err := g.schemaForType(t.Elem())
	if err != nil {
		return nil, err
	}
	return map[string]any{"type": "object", "additionalProperties": value}, nil
}

func (g *schemaGenerator) structSchema(t reflect.Type) (any, error) {
	properties := map[string]any{}
	var required []string
	if err := g.addStructFields(t, properties, &required, map[reflect.Type]bool{}); err != nil {
		return nil, err
	}
	out := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		sort.Strings(required)
		out["required"] = required
	}
	return out, nil
}

func (g *schemaGenerator) addStructFields(t reflect.Type, properties map[string]any, required *[]string, seen map[reflect.Type]bool) error {
	if seen[t] {
		return nil
	}
	seen[t] = true
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		name, opts := parseJSONTag(field)
		if name == "-" {
			continue
		}
		if field.Anonymous && name == "" {
			embedded := field.Type
			for embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct && embedded != reflect.TypeOf(time.Time{}) {
				if err := g.addStructFields(embedded, properties, required, seen); err != nil {
					return err
				}
				continue
			}
		}
		if name == "" {
			name = field.Name
		}
		schema, err := g.schemaForType(field.Type)
		if err != nil {
			return err
		}
		properties[name] = schema
		if !opts["omitempty"] && field.Type.Kind() != reflect.Pointer {
			*required = append(*required, name)
		}
	}
	return nil
}

func parseJSONTag(field reflect.StructField) (string, map[string]bool) {
	tag, ok := field.Tag.Lookup("json")
	if !ok {
		return "", map[string]bool{}
	}
	parts := strings.Split(tag, ",")
	opts := map[string]bool{}
	for _, part := range parts[1:] {
		if part != "" {
			opts[part] = true
		}
	}
	return parts[0], opts
}
