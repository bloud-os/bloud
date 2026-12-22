// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"maps"
	"slices"
)

// validateConfig checks the app's `config:` block: the field name, the type,
// the default's agreement with the type, and the enum's shape. Every rule
// fails the load, because a config block the orchestrator cannot merge
// reliably would hand a configurator a value the app did not declare.
func validateConfig(app *App) error {
	for _, name := range slices.Sorted(maps.Keys(app.Config)) {
		field := app.Config[name]
		if name == "" {
			return fmt.Errorf("config entries need a name")
		}
		if !isConfigFieldName(name) {
			return fmt.Errorf("config field name %q must contain only letters, digits, and underscores (%s)", name, app.CatalogID)
		}
		switch field.Type {
		case "bool", "string", "int":
		default:
			return fmt.Errorf("config.%s.type must be one of \"bool\", \"string\", \"int\" (got %q) (%s)",
				name, field.Type, app.CatalogID)
		}
		if field.Default != nil && !configDefaultMatchesType(field) {
			return fmt.Errorf("config.%s.default %v does not match type %q (%s)",
				name, field.Default, field.Type, app.CatalogID)
		}
		if err := validateConfigEnum(name, field, app.CatalogID); err != nil {
			return err
		}
	}
	return nil
}

// validateConfigEnum checks the enum shape of one config field: allowed only
// on a string field, no repeated value, and a declared default must be one of
// the values.
func validateConfigEnum(name string, field ConfigField, catalogID string) error {
	if len(field.Enum) == 0 {
		return nil
	}
	if field.Type != "string" {
		return fmt.Errorf("config.%s.enum is allowed only on type \"string\" (got %q) (%s)",
			name, field.Type, catalogID)
	}
	// A map, not slices.Compact: Compact collapses only consecutive runs, so
	// [fast, slow, fast] would slip through it and the enum would carry a
	// repeated value.
	seen := make(map[string]bool, len(field.Enum))
	for _, value := range field.Enum {
		if seen[value] {
			return fmt.Errorf("config.%s.enum lists a value twice (%v) (%s)", name, field.Enum, catalogID)
		}
		seen[value] = true
	}
	if field.Default != nil {
		def, _ := field.Default.(string)
		if !slices.Contains(field.Enum, def) {
			return fmt.Errorf("config.%s.default %v is not one of the enum values %v (%s)",
				name, field.Default, field.Enum, catalogID)
		}
	}
	return nil
}

// isConfigFieldName reports whether name is a valid config field name: a
// single non-empty word of letters, digits, and underscores.
func isConfigFieldName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		isDigit := r >= '0' && r <= '9'
		if !isLetter && !isDigit && r != '_' {
			return false
		}
	}
	return true
}

// configDefaultMatchesType reports whether a declared default carries the
// field's type. YAML decodes an integer as int, so int accepts the integer
// families a YAML document can produce.
func configDefaultMatchesType(field ConfigField) bool {
	switch field.Type {
	case "bool":
		_, ok := field.Default.(bool)
		return ok
	case "string":
		_, ok := field.Default.(string)
		return ok
	case "int":
		switch field.Default.(type) {
		case int, int64:
			return true
		}
		return false
	}
	return false
}
