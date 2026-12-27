// SPDX-License-Identifier: AGPL-3.0-only

package orchestrator

import (
	"encoding/json"
	"math"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
)

// loadAppConfig returns the effective config values for one app, or nil when
// the app declares no config block. The stored values are keyed by catalog id
// even when the node reached the app through an owner fallback: the store row
// belongs to the catalog app, not to the container node that carries it.
//
// A read that fails logs a WARN and falls back to the declared defaults: the
// config values are inputs to a pass, and a store that cannot answer one read
// is not a reason to stop the pass.
func (o *Orchestrator) loadAppConfig(catalogApp *catalog.App) map[string]any {
	if o.appStore == nil || len(catalogApp.Config) == 0 {
		return nil
	}
	stored := map[string]any{}
	installed, err := o.appStore.GetByCatalogID(catalogApp.CatalogID)
	if err != nil {
		o.logger.Warn("cannot read stored app config; using declared defaults", "app", catalogApp.CatalogID, "error", err)
	} else if installed != nil {
		stored = installed.Config
	}
	return BuildAppConfig(catalogApp, stored)
}

// BuildAppConfig computes the effective config values for one app: the
// declared defaults (or the zero value for the type when no default is
// declared) overlaid with the operator's stored values. A stored value is
// applied only when the key is declared and the value carries the field's
// type; anything else is ignored and the default stands. The result is never
// nil, so a configurator can read a declared key without a nil check. The
// MCP config tools call it, so a tool reports the same effective values the
// orchestrator hands to a configurator.
func BuildAppConfig(catalogApp *catalog.App, stored map[string]any) map[string]any {
	out := make(map[string]any, len(catalogApp.Config))
	for name, field := range catalogApp.Config {
		out[name] = configDefaultValue(field)
	}
	for name, value := range stored {
		field, declared := catalogApp.Config[name]
		if !declared {
			continue
		}
		if coerced, ok := ConfigValueForType(field.Type, value); ok {
			out[name] = coerced
		}
	}
	return out
}

// configDefaultValue is the value a field takes when the operator has not
// set it: the declared default, or the zero value for its type.
func configDefaultValue(field catalog.ConfigField) any {
	if field.Default != nil {
		return field.Default
	}
	switch field.Type {
	case "bool":
		return false
	case "int":
		return 0
	default:
		return ""
	}
}

// ConfigValueForType reports whether a stored value carries the field's
// type, and returns it in the form the field declares. Stored values arrive
// from JSON, where a number is a float64 until normalized to an int. The MCP
// config tool calls it, so one type rule serves both reads and writes.
func ConfigValueForType(typ string, value any) (any, bool) {
	switch typ {
	case "bool":
		b, ok := value.(bool)
		return b, ok
	case "string":
		s, ok := value.(string)
		return s, ok
	case "int":
		switch n := value.(type) {
		case int:
			return n, true
		case int64:
			return int(n), true
		case float64:
			// JSON carries every number as a float64. A fractional value does
			// not match the int type: truncating it would hand the app a
			// number the operator never stored, so the value is rejected and
			// the default stands.
			if n == math.Trunc(n) {
				return int(n), true
			}
			return nil, false
		case json.Number:
			if i, err := n.Int64(); err == nil {
				return int(i), true
			}
		}
		return nil, false
	}
	return nil, false
}
