// SPDX-License-Identifier: AGPL-3.0-only

package main

import "testing"

func TestSplitAPIResponseKeepsBodyAndStatusCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		code string
		body string
	}{
		{name: "empty body", raw: "\n202\n", code: "202", body: ""},
		{name: "single line body", raw: "{\"ok\":true}\n200\n", code: "200", body: "{\"ok\":true}"},
		{name: "multiline body", raw: "line one\nline two\n500\n", code: "500", body: "line one\nline two"},
	} {
		code, body := splitAPIResponse(tc.raw)
		if code != tc.code || body != tc.body {
			t.Errorf("%s: splitAPIResponse(%q) = (%q, %q), want (%q, %q)",
				tc.name, tc.raw, code, body, tc.code, tc.body)
		}
	}
}
