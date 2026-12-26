// SPDX-License-Identifier: AGPL-3.0-only

package xmlutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpen_NewFile(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	cfg.SetElement("TestKey", "TestValue")
	if _, err := cfg.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	// Verify file was created
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if !strings.Contains(string(content), "<TestKey>TestValue</TestKey>") {
		t.Errorf("Expected file to contain <TestKey>TestValue</TestKey>, got: %s", content)
	}
}

func TestOpen_ExistingFile(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	initial := `<?xml version="1.0" encoding="UTF-8"?>
<Config>
  <ExistingKey>ExistingValue</ExistingKey>
</Config>`
	if err := os.WriteFile(path, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	// Verify existing value can be read
	if got := cfg.GetElement("ExistingKey"); got != "ExistingValue" {
		t.Errorf("GetElement() = %q, want %q", got, "ExistingValue")
	}
}

func TestOpenExisting_FileNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "nonexistent.xml")

	_, err := OpenExisting(path)
	if err == nil {
		t.Error("OpenExisting() expected error for nonexistent file")
	}
}

func TestSetElement_CreateAndUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	cfg.SetElement("NewKey", "NewValue")
	if got := cfg.GetElement("NewKey"); got != "NewValue" {
		t.Errorf("GetElement() after create = %q, want %q", got, "NewValue")
	}

	// Update existing element
	cfg.SetElement("NewKey", "UpdatedValue")
	if got := cfg.GetElement("NewKey"); got != "UpdatedValue" {
		t.Errorf("GetElement() after update = %q, want %q", got, "UpdatedValue")
	}
}

func TestGetElement_NotFound(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	if got := cfg.GetElement("NonExistent"); got != "" {
		t.Errorf("GetElement() for nonexistent = %q, want empty string", got)
	}
}

func TestSetStringArray(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	// Set array values
	cfg.SetStringArray("KnownProxies", []string{"127.0.0.1", "::1", "192.168.1.1"})

	if _, err := cfg.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	// Verify file content
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	contentStr := string(content)

	// Check structure
	if !strings.Contains(contentStr, "<KnownProxies>") {
		t.Error("Expected <KnownProxies> element")
	}
	if !strings.Contains(contentStr, "<string>127.0.0.1</string>") {
		t.Error("Expected <string>127.0.0.1</string>")
	}
	if !strings.Contains(contentStr, "<string>::1</string>") {
		t.Error("Expected <string>::1</string>")
	}
	if !strings.Contains(contentStr, "<string>192.168.1.1</string>") {
		t.Error("Expected <string>192.168.1.1</string>")
	}
}

func TestSetStringArray_ReplacesExisting(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	initial := `<?xml version="1.0" encoding="UTF-8"?>
<Config>
  <KnownProxies>
    <string>old-value</string>
  </KnownProxies>
</Config>`
	if err := os.WriteFile(path, []byte(initial), 0644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	// Replace with new values
	cfg.SetStringArray("KnownProxies", []string{"new-value-1", "new-value-2"})

	if _, err := cfg.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	// Verify old value is gone and new values are present
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	contentStr := string(content)

	if strings.Contains(contentStr, "old-value") {
		t.Error("Expected old-value to be removed")
	}
	if !strings.Contains(contentStr, "<string>new-value-1</string>") {
		t.Error("Expected <string>new-value-1</string>")
	}
	if !strings.Contains(contentStr, "<string>new-value-2</string>") {
		t.Error("Expected <string>new-value-2</string>")
	}
}

func TestHasConfig(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	cfg.SetElement("KeyA", "ValueA")
	cfg.SetElement("KeyB", "ValueB")
	cfg.SetStringArray("Proxies", []string{"127.0.0.1", "::1"})

	// All pairs match
	if !cfg.HasConfig(ConfigValues{"KeyA": "ValueA", "KeyB": "ValueB", "Proxies": []string{"127.0.0.1", "::1"}}) {
		t.Error("HasConfig() = false, want true when all values match")
	}

	// String value missing
	if cfg.HasConfig(ConfigValues{"KeyA": "ValueA", "KeyC": "ValueC"}) {
		t.Error("HasConfig() = true, want false when a string key is missing")
	}

	// String value wrong
	if cfg.HasConfig(ConfigValues{"KeyA": "ValueA", "KeyB": "WrongValue"}) {
		t.Error("HasConfig() = true, want false when a string value doesn't match")
	}

	// Array wrong value
	if cfg.HasConfig(ConfigValues{"Proxies": []string{"127.0.0.1", "10.0.0.1"}}) {
		t.Error("HasConfig() = true, want false when array values don't match")
	}

	// Array wrong length
	if cfg.HasConfig(ConfigValues{"Proxies": []string{"127.0.0.1"}}) {
		t.Error("HasConfig() = true, want false when array length differs")
	}

	// Empty map always matches
	if !cfg.HasConfig(ConfigValues{}) {
		t.Error("HasConfig() = false, want true for empty ConfigValues")
	}
}

func TestApplyConfig(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	values := ConfigValues{
		"KeyA":    "ValueA",
		"KeyB":    "ValueB",
		"Proxies": []string{"127.0.0.1", "::1"},
	}

	cfg.ApplyConfig(values)

	if !cfg.HasConfig(values) {
		t.Error("HasConfig() = false after ApplyConfig(), want true")
	}
}

func TestSetStringArray_EmptyArray(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "config.xml")

	cfg, err := Open(path, "Config")
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	// Set empty array
	cfg.SetStringArray("EmptyArray", []string{})

	if _, err := cfg.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	// Verify element exists but is empty
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if !strings.Contains(string(content), "<EmptyArray/>") && !strings.Contains(string(content), "<EmptyArray></EmptyArray>") {
		t.Errorf("Expected empty EmptyArray element, got: %s", content)
	}
}

func TestApplyConfigWritesKeysInStableOrder(t *testing.T) {
	values := ConfigValues{
		"KeyC": "ValueC",
		"KeyA": "ValueA",
		"KeyB": "ValueB",
		"KeyD": "ValueD",
	}
	for i := 0; i < 20; i++ {
		path := filepath.Join(t.TempDir(), "config.xml")
		cfg, err := Open(path, "Config")
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		cfg.ApplyConfig(values)
		if _, err := cfg.Save(); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		order := []string{"<KeyA>", "<KeyB>", "<KeyC>", "<KeyD>"}
		last := -1
		for _, element := range order {
			index := strings.Index(string(content), element)
			if index <= last {
				t.Fatalf("ApplyConfig order is not stable: %s", content)
			}
			last = index
		}
	}
}

// Both entry points share one parser, so both reject malformed XML and a
// document with no root element with the same errors.
func TestOpen_RejectsBadDocumentsThroughBothEntryPoints(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"malformed", "<Config><ApiKey>", "failed to parse"},
		{"rootless", `<?xml version="1.0" encoding="UTF-8"?>` + "\n", "no root element"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.xml")
			if err := os.WriteFile(path, []byte(tc.content), 0644); err != nil {
				t.Fatalf("WriteFile() error = %v", err)
			}
			for name, open := range map[string]func() (*ConfigFile, error){
				"Open":         func() (*ConfigFile, error) { return Open(path, "Config") },
				"OpenExisting": func() (*ConfigFile, error) { return OpenExisting(path) },
			} {
				if _, err := open(); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s() error = %v, want it to contain %q", name, err, tc.want)
				}
			}
		})
	}
}
