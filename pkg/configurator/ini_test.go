// SPDX-License-Identifier: AGPL-3.0-only

package configurator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureKeysWritesKeysInStableOrder(t *testing.T) {
	keys := map[string]string{
		"KeyC": "ValueC",
		"KeyA": "ValueA",
		"KeyB": "ValueB",
		"KeyD": "ValueD",
	}
	for i := 0; i < 20; i++ {
		ini := NewINIFile()
		ini.EnsureKeys("Preferences", keys)
		path := filepath.Join(t.TempDir(), "app.ini")
		if err := ini.Save(path); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		last := -1
		for _, key := range []string{"KeyA=", "KeyB=", "KeyC=", "KeyD="} {
			index := strings.Index(string(content), key)
			if index <= last {
				t.Fatalf("EnsureKeys order is not stable: %s", content)
			}
			last = index
		}
	}
}
