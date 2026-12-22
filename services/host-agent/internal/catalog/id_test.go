// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import "testing"

func TestValidID(t *testing.T) {
	valid := []string{"jellyfin", "paperless-ngx", "a1", "9"}
	for _, name := range valid {
		if !ValidID(name) {
			t.Errorf("ValidID(%q) = false, want true", name)
		}
	}
	invalid := []string{"", "..", "../x", "Bad", "bad_name", "bad/name", "bad name", "-x", ".x", "x/"}
	for _, name := range invalid {
		if ValidID(name) {
			t.Errorf("ValidID(%q) = true, want false", name)
		}
	}
}
