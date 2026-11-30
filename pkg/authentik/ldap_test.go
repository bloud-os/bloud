// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// fakeLDAPAuthentik serves the endpoints ensureLDAPProvider reads and records
// every write it receives. provider is nil when no LDAP provider exists yet.
type fakeLDAPAuthentik struct {
	flows    map[string]string
	provider map[string]any
	writes   []ldapWrite
	// providerReads counts reads of the provider list, so a test can pin that
	// the provider is read once rather than once per question.
	providerReads int
	// flowReads counts flow lookups by slug, so a test can pin that a verified
	// memo costs no flow read.
	flowReads int
}

type ldapWrite struct {
	method string
	path   string
	body   map[string]any
}

func (f *fakeLDAPAuthentik) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v3/flows/instances/{slug}/", func(w http.ResponseWriter, r *http.Request) {
		f.flowReads++
		pk, ok := f.flows[r.PathValue("slug")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"pk": pk})
	})
	mux.HandleFunc("GET /api/v3/providers/ldap/{$}", func(w http.ResponseWriter, _ *http.Request) {
		f.providerReads++
		results := []map[string]any{}
		if f.provider != nil {
			row := map[string]any{"pk": 7, "name": ldapProviderName}
			for k, v := range f.provider {
				row[k] = v
			}
			results = append(results, row)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	})
	mux.HandleFunc("PATCH /api/v3/providers/ldap/7/", func(w http.ResponseWriter, r *http.Request) {
		f.record(t, r)
		_ = json.NewEncoder(w).Encode(f.provider)
	})
	mux.HandleFunc("POST /api/v3/providers/ldap/{$}", func(w http.ResponseWriter, r *http.Request) {
		f.record(t, r)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"pk": 7})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func (f *fakeLDAPAuthentik) record(t *testing.T, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatalf("decode %s %s: %v", r.Method, r.URL.Path, err)
	}
	f.writes = append(f.writes, ldapWrite{r.Method, r.URL.Path, body})
}

// runEnsureLDAPProvider drives the provider step with the given memo, and
// reports the provider state it produced.
func runEnsureLDAPProvider(t *testing.T, f *fakeLDAPAuthentik, knownBindFlowID string) (ldapProviderState, error) {
	t.Helper()
	server := httptest.NewServer(f.handler(t))
	t.Cleanup(server.Close)
	return NewClient(server.URL, "test-token").ensureLDAPProvider(context.Background(), "admins-pk", knownBindFlowID)
}

var ldapTestFlows = map[string]string{
	"default-authentication-flow":        "default-flow-pk",
	ldapBindFlowSlug:                     "bind-flow-pk",
	"default-provider-invalidation-flow": "invalidation-flow-pk",
}

func TestEnsureLDAPProvider_CreatesOnTheBindFlowInCachedMode(t *testing.T) {
	f := &fakeLDAPAuthentik{flows: ldapTestFlows}

	state, err := runEnsureLDAPProvider(t, f, "")
	if err != nil {
		t.Fatalf("ensureLDAPProvider: %v", err)
	}
	if state.PK != 7 {
		t.Errorf("pk = %d, want 7", state.PK)
	}
	if state.BindFlowID != "bind-flow-pk" {
		t.Errorf("bindFlowID = %q, want the bind flow so the caller can memoize it", state.BindFlowID)
	}
	if state.ApplicationLinked {
		t.Error("a provider created a moment ago has no application yet")
	}
	if len(f.writes) != 1 || f.writes[0].method != http.MethodPost {
		t.Fatalf("writes = %+v, want one POST", f.writes)
	}
	body := f.writes[0].body
	if body["authorization_flow"] != "bind-flow-pk" || body["bind_mode"] != "cached" || body["search_mode"] != "direct" {
		t.Errorf("create payload = %v, want the bind flow in cached bind mode", body)
	}
}

// An install created before the bind cache has a provider on the 90-day default
// flow in direct mode. Both must move in one write: cached mode left on the
// default flow would remember a bind for 90 days.
func TestEnsureLDAPProvider_MovesAnExistingDirectProviderOntoTheBindFlow(t *testing.T) {
	f := &fakeLDAPAuthentik{
		flows: ldapTestFlows,
		provider: map[string]any{
			"authorization_flow": "default-flow-pk",
			"bind_mode":          "direct",
			"search_mode":        "direct",
		},
	}

	if _, err := runEnsureLDAPProvider(t, f, "bind-flow-pk"); err != nil {
		t.Fatalf("ensureLDAPProvider: %v", err)
	}
	if len(f.writes) != 1 || f.writes[0].method != http.MethodPatch {
		t.Fatalf("writes = %+v, want one PATCH", f.writes)
	}
	body := f.writes[0].body
	if body["authorization_flow"] != "bind-flow-pk" || body["bind_mode"] != "cached" || body["search_mode"] != "direct" {
		t.Errorf("patch = %v, want the bind flow in cached bind mode", body)
	}
}

func TestEnsureLDAPProvider_ConvergedProviderIsReadOnly(t *testing.T) {
	f := &fakeLDAPAuthentik{
		flows: ldapTestFlows,
		provider: map[string]any{
			"authorization_flow":        "bind-flow-pk",
			"bind_mode":                 "cached",
			"search_mode":               "direct",
			"assigned_application_slug": ldapApplicationSlug,
		},
	}

	state, err := runEnsureLDAPProvider(t, f, "bind-flow-pk")
	if err != nil {
		t.Fatalf("ensureLDAPProvider: %v", err)
	}
	if len(f.writes) != 0 {
		t.Errorf("writes = %+v, want none on a converged provider", f.writes)
	}
	if f.flowReads != 0 {
		t.Errorf("flow reads = %d, want none: the memo matches the provider's own reference", f.flowReads)
	}
	if f.providerReads != 1 {
		t.Errorf("provider reads = %d, want one", f.providerReads)
	}
	if !state.ApplicationLinked {
		t.Error("the provider names the LDAP application, so the link is known from the same read")
	}
}

// A memo the provider does not match must not be trusted: the flow is resolved
// again, which is also what detects a bind flow that no longer exists.
func TestEnsureLDAPProvider_StaleMemoIsResolvedAgain(t *testing.T) {
	f := &fakeLDAPAuthentik{
		flows: ldapTestFlows,
		provider: map[string]any{
			"authorization_flow":        "default-flow-pk",
			"bind_mode":                 "cached",
			"search_mode":               "direct",
			"assigned_application_slug": ldapApplicationSlug,
		},
	}

	if _, err := runEnsureLDAPProvider(t, f, "old-bind-flow-pk"); err != nil {
		t.Fatalf("ensureLDAPProvider: %v", err)
	}
	if f.flowReads != 1 {
		t.Errorf("flow reads = %d, want one: the provider does not point at the memo", f.flowReads)
	}
	if len(f.writes) != 1 || f.writes[0].body["authorization_flow"] != "bind-flow-pk" {
		t.Errorf("writes = %+v, want the provider moved back onto the bind flow", f.writes)
	}
}

// Without the bind flow there is no safe cached configuration, so the provider
// is left exactly as it is and the pass reports the missing flow.
func TestEnsureLDAPProvider_MissingBindFlowWritesNothing(t *testing.T) {
	f := &fakeLDAPAuthentik{
		flows: map[string]string{"default-authentication-flow": "default-flow-pk"},
		provider: map[string]any{
			"authorization_flow": "default-flow-pk",
			"bind_mode":          "direct",
			"search_mode":        "direct",
		},
	}

	if _, err := runEnsureLDAPProvider(t, f, ""); err == nil {
		t.Fatal("ensureLDAPProvider succeeded without the bind flow")
	}
	if len(f.writes) != 0 {
		t.Errorf("writes = %+v, want none", f.writes)
	}
}

// fakeLDAPInfra serves a converged LDAP infrastructure. Any request the code
// should not make on a steady-state pass is a test failure, which is how the
// cost claims in EnsureLDAPInfrastructure are pinned: no application read, and
// no flow lookup when the memo matches the provider.
type fakeLDAPInfra struct {
	t *testing.T
	// applicationLinked is what the provider reports about its application.
	applicationLinked bool
	// requests records every request path, in order.
	requests []string
	// applicationRequests counts requests to the application endpoints.
	applicationRequests int
}

func (f *fakeLDAPInfra) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v3/core/groups/{$}", func(w http.ResponseWriter, _ *http.Request) {
		f.requests = append(f.requests, "groups")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"pk": "admins-pk", "name": AdminsGroup, "users": []int{7}},
		}})
	})
	mux.HandleFunc("GET /api/v3/providers/ldap/{$}", func(w http.ResponseWriter, _ *http.Request) {
		f.requests = append(f.requests, "provider")
		slug := ""
		if f.applicationLinked {
			slug = ldapApplicationSlug
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{
			"pk": 1, "name": ldapProviderName,
			"authorization_flow": "bind-flow-pk", "bind_mode": ldapBindMode,
			"search_mode": ldapSearchMode, "assigned_application_slug": slug,
		}}})
	})
	mux.HandleFunc("GET /api/v3/core/users/{$}", func(w http.ResponseWriter, _ *http.Request) {
		f.requests = append(f.requests, "user")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"pk": 7, "email": "", "is_superuser": false},
		}})
	})
	mux.HandleFunc("GET /api/v3/core/tokens/{$}", func(w http.ResponseWriter, _ *http.Request) {
		f.requests = append(f.requests, "token")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"identifier": ldapServiceTokenID},
		}})
	})
	mux.HandleFunc("POST /api/v3/core/users/7/set_password/", func(w http.ResponseWriter, _ *http.Request) {
		f.requests = append(f.requests, "set_password")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v3/outposts/instances/{$}", func(w http.ResponseWriter, _ *http.Request) {
		f.requests = append(f.requests, "outpost")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
			{"pk": "outpost-uuid", "name": ldapOutpostName, "providers": []int{1}},
		}})
	})
	mux.HandleFunc("GET /api/v3/core/applications/", func(w http.ResponseWriter, _ *http.Request) {
		f.applicationRequests++
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("POST /api/v3/core/applications/", func(w http.ResponseWriter, r *http.Request) {
		f.applicationRequests++
		f.requests = append(f.requests, "create_application")
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.t.Errorf("unexpected request %s %s: a converged pass must not make it", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func runEnsureLDAPInfrastructure(t *testing.T, f *fakeLDAPInfra, knownBindFlowID string) (string, error) {
	t.Helper()
	server := httptest.NewServer(f.handler())
	t.Cleanup(server.Close)
	return NewClient(server.URL, "test-token").EnsureLDAPInfrastructure(context.Background(), LDAPInfraInput{
		BindPassword:    "bind-pw",
		KnownBindFlowID: knownBindFlowID,
	})
}

// On a converged install the provider read answers the application question too,
// so the pass makes no application request and no flow lookup.
func TestEnsureLDAPInfrastructure_ConvergedPassSkipsApplicationAndFlowReads(t *testing.T) {
	f := &fakeLDAPInfra{t: t, applicationLinked: true}

	got, err := runEnsureLDAPInfrastructure(t, f, "bind-flow-pk")
	if err != nil {
		t.Fatalf("EnsureLDAPInfrastructure: %v", err)
	}
	if got != "bind-flow-pk" {
		t.Errorf("bindFlowID = %q, want the memo", got)
	}
	if f.applicationRequests != 0 {
		t.Errorf("application requests = %d, want none: the provider states whether one is linked", f.applicationRequests)
	}
	if want := []string{"groups", "provider", "user", "token", "set_password", "outpost"}; !slices.Equal(f.requests, want) {
		t.Errorf("requests = %v, want %v", f.requests, want)
	}
}

// A provider with no linked application is the repair path: the application is
// checked and created, which is what an uninstall of the application looks like.
func TestEnsureLDAPInfrastructure_ProviderWithoutApplicationRecreatesIt(t *testing.T) {
	f := &fakeLDAPInfra{t: t, applicationLinked: false}

	if _, err := runEnsureLDAPInfrastructure(t, f, "bind-flow-pk"); err != nil {
		t.Fatalf("EnsureLDAPInfrastructure: %v", err)
	}
	// A read that finds nothing, then the create: the repair path is unchanged,
	// it is only skipped when the provider already proves the link.
	if f.applicationRequests != 2 {
		t.Errorf("application requests = %d, want a read and a create", f.applicationRequests)
	}
	if !slices.Contains(f.requests, "create_application") {
		t.Errorf("requests = %v, want the application created", f.requests)
	}
}
