// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAuthorizationFlowIDFallsBackOnlyOnAnAbsentFlow pins the rule that picks the
// consent flow for a new provider. A provider made on explicit consent stops
// every login at a consent page, so only an answer that proves the instance has
// no implicit-consent flow may select it. A lookup that merely failed must fail
// the pass instead, because the next pass can succeed and a stored choice is
// never repaired.
func TestAuthorizationFlowIDFallsBackOnlyOnAnAbsentFlow(t *testing.T) {
	tests := []struct {
		name     string
		implicit int
		explicit int
		want     string
		wantErr  bool
	}{
		{name: "implicit flow present wins", implicit: 200, explicit: 200, want: implicitConsentFlow + "-pk"},
		{name: "absent implicit flow falls back", implicit: 404, explicit: 200, want: explicitConsentFlow + "-pk"},
		{name: "a failed implicit lookup is not an absent flow", implicit: 500, explicit: 200, wantErr: true},
		{name: "no consent flow at all fails", implicit: 404, explicit: 404, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codes := map[string]int{
				implicitConsentFlow: tt.implicit,
				explicitConsentFlow: tt.explicit,
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				slug := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v3/flows/instances/"), "/")
				code, known := codes[slug]
				if !known {
					t.Errorf("unexpected flow lookup for %q", slug)
					code = http.StatusNotFound
				}
				if code != http.StatusOK {
					w.WriteHeader(code)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"pk":"` + slug + `-pk"}`))
			}))
			defer server.Close()

			got, err := NewClient(server.URL, "test-token").authorizationFlowID(context.Background())
			if tt.wantErr {
				if err == nil {
					t.Fatalf("authorizationFlowID() = %q, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("authorizationFlowID() error: %v", err)
			}
			if got != tt.want {
				t.Errorf("authorizationFlowID() = %q, want %q", got, tt.want)
			}
		})
	}
}
