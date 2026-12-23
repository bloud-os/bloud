// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// newScopeMappingTestServer serves the routes ensureProviderEmailScopeMapping
// uses: the scope mapping list, the provider detail, and a recording PATCH.
// currentMappings is the provider's initial property_mappings; bloudExists
// controls whether the list already contains Bloud's verified email mapping.
// It returns the last PATCHed mapping list, whether a PATCH occurred, and the
// number of scope-mapping list reads.
func newScopeMappingTestServer(t *testing.T, currentMappings []string, bloudExists bool) (*httptest.Server, *[]string, *bool, *int) {
	t.Helper()
	var (
		mu          sync.Mutex
		patched     []string
		patchCalled bool
		listReads   int
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/propertymappings/provider/scope/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		listReads++
		mu.Unlock()
		results := []map[string]any{
			{"pk": "managed-email-uuid", "name": "authentik default OAuth Mapping: OpenID 'email'", "managed": "goauthentik.io/providers/oauth2/scope-email"},
			{"pk": "openid-uuid", "name": "authentik default OAuth Mapping: OpenID 'openid'", "managed": "goauthentik.io/providers/oauth2/scope-openid"},
		}
		if bloudExists {
			results = append(results, map[string]any{
				"pk": "bloud-email-uuid", "name": bloudEmailScopeMappingName, "managed": "",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	})
	mux.HandleFunc("/api/v3/providers/oauth2/7/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"property_mappings": currentMappings})
		case http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				PropertyMappings []string `json:"property_mappings"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Errorf("decoding PATCH body: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			patched = payload.PropertyMappings
			patchCalled = true
			mu.Unlock()
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewServer(mux)
	return server, &patched, &patchCalled, &listReads
}

func TestEnsureProviderEmailScopeMappingIdempotent(t *testing.T) {
	// Regression test for the mapping-drop bug: when the provider already
	// uses Bloud's verified email mapping, the reconciliation pass must
	// leave the mapping list unchanged (no PATCH that drops the email
	// mapping).
	server, patched, patchCalled, _ := newScopeMappingTestServer(t,
		[]string{"bloud-email-uuid", "openid-uuid"}, true)
	defer server.Close()

	client := NewClient(server.URL, "test-token")
	if err := client.ensureProviderEmailScopeMapping(context.Background(), 7); err != nil {
		t.Fatalf("ensureProviderEmailScopeMapping() error: %v", err)
	}
	if *patchCalled {
		t.Fatalf("expected no PATCH for an undrifted provider, got mappings %v", *patched)
	}
}

// A steady-state email mapping check reads the scope list once. The same list
// answers whether Bloud's verified mapping exists and which managed mapping to
// swap, so a second list read would repeat work on every reconciliation pass.
func TestEnsureProviderEmailScopeMappingListsScopesOnce(t *testing.T) {
	server, _, patchCalled, listReads := newScopeMappingTestServer(t,
		[]string{"bloud-email-uuid", "openid-uuid"}, true)
	defer server.Close()

	client := NewClient(server.URL, "test-token")
	if err := client.ensureProviderEmailScopeMapping(context.Background(), 7); err != nil {
		t.Fatalf("ensureProviderEmailScopeMapping() error: %v", err)
	}
	if *patchCalled {
		t.Fatal("expected no PATCH for an undrifted provider")
	}
	if *listReads != 1 {
		t.Fatalf("scope mapping list reads = %d, want 1", *listReads)
	}
}

func TestEnsureProviderEmailScopeMappingSwapsManaged(t *testing.T) {
	// The managed email mapping (email_verified: False) must be replaced in
	// place by Bloud's verified mapping.
	server, patched, patchCalled, _ := newScopeMappingTestServer(t,
		[]string{"openid-uuid", "managed-email-uuid", "profile-uuid"}, true)
	defer server.Close()

	client := NewClient(server.URL, "test-token")
	if err := client.ensureProviderEmailScopeMapping(context.Background(), 7); err != nil {
		t.Fatalf("ensureProviderEmailScopeMapping() error: %v", err)
	}
	if !*patchCalled {
		t.Fatal("expected a PATCH to swap the managed email mapping")
	}
	want := []string{"openid-uuid", "bloud-email-uuid", "profile-uuid"}
	if len(*patched) != len(want) {
		t.Fatalf("patched = %v, want %v", *patched, want)
	}
	for i := range want {
		if (*patched)[i] != want[i] {
			t.Fatalf("patched = %v, want %v", *patched, want)
		}
	}
}

func TestEnsureProviderEmailScopeMappingAppendsMissing(t *testing.T) {
	// A provider with no email mapping at all gets Bloud's verified mapping
	// appended.
	server, patched, patchCalled, _ := newScopeMappingTestServer(t,
		[]string{"openid-uuid", "profile-uuid"}, true)
	defer server.Close()

	client := NewClient(server.URL, "test-token")
	if err := client.ensureProviderEmailScopeMapping(context.Background(), 7); err != nil {
		t.Fatalf("ensureProviderEmailScopeMapping() error: %v", err)
	}
	if !*patchCalled {
		t.Fatal("expected a PATCH to add the missing email mapping")
	}
	want := []string{"openid-uuid", "profile-uuid", "bloud-email-uuid"}
	if len(*patched) != len(want) {
		t.Fatalf("patched = %v, want %v", *patched, want)
	}
	for i := range want {
		if (*patched)[i] != want[i] {
			t.Fatalf("patched = %v, want %v", *patched, want)
		}
	}
}

// newRoleMappingTestServer serves the routes ensureProviderRoleScopeMapping
// uses: the scope mapping list, the create call, the provider detail, and a
// recording PATCH. roleExists controls whether Bloud's role mapping is already
// in the list, and created records the payload of a POST.
func newRoleMappingTestServer(t *testing.T, currentMappings []string, roleExists bool) (
	*httptest.Server, *[]string, *bool, *map[string]any,
) {
	t.Helper()
	var (
		mu          sync.Mutex
		patched     []string
		patchCalled bool
		created     map[string]any
	)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/propertymappings/provider/scope/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Errorf("decoding POST body: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			created = payload
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"pk": "bloud-role-uuid"})
			return
		}
		results := []map[string]any{
			{"pk": "openid-uuid", "name": "authentik default OAuth Mapping: OpenID 'openid'", "managed": "goauthentik.io/providers/oauth2/scope-openid"},
		}
		if roleExists {
			results = append(results, map[string]any{
				"pk": "bloud-role-uuid", "name": bloudRoleScopeMappingName, "managed": "",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	})
	mux.HandleFunc("/api/v3/providers/oauth2/7/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"property_mappings": currentMappings})
		case http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				PropertyMappings []string `json:"property_mappings"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Errorf("decoding PATCH body: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			patched = payload.PropertyMappings
			patchCalled = true
			mu.Unlock()
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	server := httptest.NewServer(mux)
	return server, &patched, &patchCalled, &created
}

func TestEnsureProviderRoleScopeMappingAppendsAndCreates(t *testing.T) {
	// A provider without the claim gets the mapping appended, and a missing
	// mapping is created on the openid scope so every client that asks for
	// openid receives it.
	server, patched, patchCalled, created := newRoleMappingTestServer(t,
		[]string{"openid-uuid", "profile-uuid"}, false)
	defer server.Close()

	client := NewClient(server.URL, "test-token")
	if err := client.ensureProviderRoleScopeMapping(context.Background(), 7); err != nil {
		t.Fatalf("ensureProviderRoleScopeMapping() error: %v", err)
	}
	if !*patchCalled {
		t.Fatal("expected a PATCH to add the role claim")
	}
	want := []string{"openid-uuid", "profile-uuid", "bloud-role-uuid"}
	if len(*patched) != len(want) {
		t.Fatalf("patched = %v, want %v", *patched, want)
	}
	for i := range want {
		if (*patched)[i] != want[i] {
			t.Fatalf("patched = %v, want %v", *patched, want)
		}
	}
	if (*created)["scope_name"] != "openid" {
		t.Fatalf("created mapping scope = %v, want openid", (*created)["scope_name"])
	}
	if expr, _ := (*created)["expression"].(string); !strings.Contains(expr, `"bloud_role"`) {
		t.Fatalf("created expression %q does not carry the claim name", expr)
	}
}

func TestEnsureProviderRoleScopeMappingIdempotent(t *testing.T) {
	// The reconciler runs this every pass, so a provider that already carries
	// the claim must cost one GET and no PATCH.
	server, patched, patchCalled, _ := newRoleMappingTestServer(t,
		[]string{"openid-uuid", "bloud-role-uuid"}, true)
	defer server.Close()

	client := NewClient(server.URL, "test-token")
	if err := client.ensureProviderRoleScopeMapping(context.Background(), 7); err != nil {
		t.Fatalf("ensureProviderRoleScopeMapping() error: %v", err)
	}
	if *patchCalled {
		t.Fatalf("expected no PATCH for an undrifted provider, got mappings %v", *patched)
	}
}

// The claim name and both values are decided once, in pkg/configurator, so the
// provider and the app cannot disagree about them.
func TestBloudRoleScopeMappingExpressionUsesTheSharedNames(t *testing.T) {
	expr := bloudRoleScopeMappingExpression()
	for _, want := range []string{
		`"` + configurator.RoleClaimName + `"`,
		`"` + configurator.RoleAdmin + `"`,
		`"` + configurator.RoleUser + `"`,
		"authentik Admins",
	} {
		if !strings.Contains(expr, want) {
			t.Fatalf("expression %q does not contain %q", expr, want)
		}
	}
}
