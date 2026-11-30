// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

func TestAllowedUserIDsKeepsOnlyAccountsTheServerAnswersFor(t *testing.T) {
	// daniel has a Matrix account because she signed in through Bloud. bob has never
	// signed in, so his account does not exist yet and his name must not be published.
	exists := func(_ context.Context, id string) (bool, error) {
		return id == "@daniel:tuwunel.bloud.example.com", nil
	}
	ids, waiting, err := allowedUserIDs(context.Background(), []string{"daniel", "bob"}, "tuwunel.bloud.example.com", exists)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "@daniel:tuwunel.bloud.example.com" {
		t.Errorf("published %v", ids)
	}
	if strings.Join(waiting, ",") != "bob" {
		t.Errorf("waiting = %v, want bob", waiting)
	}
}

func TestAllowedUserIDsLowercasesTheLocalpart(t *testing.T) {
	// Tuwunel mints the localpart lowercased, so an account created from the Bloud
	// account "Daniel" is @daniel, and a probe on the mixed-case name finds nobody.
	var asked []string
	exists := func(_ context.Context, id string) (bool, error) {
		asked = append(asked, id)
		return id == "@daniel:tuwunel.bloud.example.com", nil
	}
	ids, _, err := allowedUserIDs(context.Background(), []string{"Daniel"}, "tuwunel.bloud.example.com", exists)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "@daniel:tuwunel.bloud.example.com" {
		t.Errorf("published %v", ids)
	}
	if len(asked) != 1 || asked[0] != "@daniel:tuwunel.bloud.example.com" {
		t.Errorf("asked about %v", asked)
	}
}

func TestAllowedUserIDsSortsSoASteadyPassIsByteStable(t *testing.T) {
	exists := func(_ context.Context, id string) (bool, error) { return true, nil }
	first, _, err := allowedUserIDs(context.Background(), []string{"zoe", "adam"}, "s", exists)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := allowedUserIDs(context.Background(), []string{"adam", "zoe"}, "s", exists)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(first, ",") != strings.Join(second, ",") {
		t.Errorf("the same two admins produced %v then %v", first, second)
	}
}

func TestAdminUsernamesKeepsActiveAdminsOnly(t *testing.T) {
	users := []authentik.ManagedUserInfo{
		{Username: "daniel", IsAdmin: true, IsActive: true},
		{Username: "guest", IsAdmin: false, IsActive: true},
		{Username: "gone", IsAdmin: true, IsActive: false},
		{Username: " daniel ", IsAdmin: true, IsActive: true},
		{Username: "", IsAdmin: true, IsActive: true},
	}
	got := adminUsernames(users)
	if strings.Join(got, ",") != "daniel" {
		t.Errorf("adminUsernames = %v, want [daniel]", got)
	}
}

// storeSecrets keeps what the configurator publishes so a test can read the contract
// values back the way a consumer would.
type storeSecrets struct {
	mu     sync.Mutex
	secret map[string]string
	values map[string]string
}

func newStoreSecrets() *storeSecrets {
	return &storeSecrets{secret: map[string]string{}, values: map[string]string{}}
}

func (s *storeSecrets) GenerateAppAdminPassword(string) (string, error) { return "bot-password", nil }

func (s *storeSecrets) GetAppSecret(_, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secret[key]
}

func (s *storeSecrets) SetAppSecret(_, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secret[key] = value
	return nil
}

func (s *storeSecrets) SetAppContractValue(_, contract, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[contract+"/"+key] = value
	return nil
}

func (s *storeSecrets) GetAppContractValue(_, contract, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values[contract+"/"+key]
}

func (s *storeSecrets) DeleteAppSecrets(string) error { return nil }

// authentikDirectory serves the calls ListUsers makes: the internal user page, the
// admins group search, and the admins group membership.
func authentikDirectory(t *testing.T, users []map[string]any, adminIDs []int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v3/core/users/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"results": users})
		case strings.HasPrefix(r.URL.Path, "/api/v3/core/groups/") && r.URL.RawQuery != "":
			// The group search carries the membership in the same row, which is what
			// ListUsers reads to decide who is an admin.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{{"pk": "1", "name": "authentik Admins", "users": adminIDs}},
			})
		case strings.HasPrefix(r.URL.Path, "/api/v3/core/groups/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"users": adminIDs})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

// homeserver answers the profile probe for the accounts in `accounts`, and 404 for
// every other Matrix ID, which is what a live Tuwunel does.
func homeserver(t *testing.T, accounts map[string]bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/_matrix/client/v3/profile/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if accounts[strings.TrimPrefix(r.URL.Path, prefix)] {
			_ = json.NewEncoder(w).Encode(map[string]any{"displayname": "someone"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": "M_NOT_FOUND"})
	}))
}

func allowlistState(t *testing.T, directoryURL string) *configurator.AppState {
	t.Helper()
	return &configurator.AppState{
		DataPath:       t.TempDir(),
		PrimaryBaseURL: func() string { return "https://bloud.example.com" },
		Integrations: bindings.Integrations{
			SSO: []bindings.SSOBinding{{
				ProviderRef: bindings.ProviderRef{
					Kind:      bindings.ProviderKindApp,
					App:       authentikAppName,
					Installed: true,
					LocalURL:  directoryURL,
				},
				APIToken: "directory-token",
			}},
		},
	}
}

// configuratorFor wires a configurator at the two stubs. The homeserver stub stands
// in for the live server the bot's API client would otherwise talk to.
func configuratorFor(t *testing.T, secrets *storeSecrets, homeserverURL string) *Configurator {
	t.Helper()
	f := appclient.Factory{}
	c := NewConfigurator(0, configurator.Deps{
		Logger:  quietLogger(),
		Secrets: secrets,
		HTTP:    configurator.HTTPFactory(&f),
	})
	c.SetBaseURL(homeserverURL)
	return c
}

func TestPublishAllowedUsersPublishesTheAdminIDs(t *testing.T) {
	serverName := "tuwunel.bloud.example.com"
	directory := authentikDirectory(t, []map[string]any{
		{"pk": 1, "username": "daniel", "email": "daniel@bloud.example.com", "is_active": true, "type": "internal"},
		{"pk": 2, "username": "bob", "email": "bob@bloud.example.com", "is_active": true, "type": "internal"},
	}, []int{1, 2})
	defer directory.Close()
	server := homeserver(t, map[string]bool{"@daniel:" + serverName: true})
	defer server.Close()

	secrets := newStoreSecrets()
	c := configuratorFor(t, secrets, server.URL)
	state := allowlistState(t, directory.URL)

	if err := c.publishAllowedUsers(context.Background(), state, serverName); err != nil {
		t.Fatal(err)
	}
	got := secrets.GetAppContractValue(appName, matrixBotContract, "allowedUsers")
	if got != "@daniel:"+serverName {
		t.Errorf("allowedUsers = %q, want the one admin with an account", got)
	}
}

func TestPublishAllowedUsersClearsTheListWhenTheGrantIsGone(t *testing.T) {
	// bob lost the admin grant. The consumer replaces the allowlist wholesale, so an
	// entry Bloud no longer publishes must stop driving the agent.
	serverName := "tuwunel.bloud.example.com"
	directory := authentikDirectory(t, []map[string]any{
		{"pk": 1, "username": "daniel", "email": "daniel@bloud.example.com", "is_active": true, "type": "internal"},
		{"pk": 2, "username": "bob", "email": "bob@bloud.example.com", "is_active": true, "type": "internal"},
	}, []int{1})
	defer directory.Close()
	server := homeserver(t, map[string]bool{
		"@daniel:" + serverName: true,
		"@bob:" + serverName:    true,
	})
	defer server.Close()

	secrets := newStoreSecrets()
	if err := secrets.SetAppContractValue(appName, matrixBotContract, "allowedUsers",
		"@daniel:"+serverName+",@bob:"+serverName); err != nil {
		t.Fatal(err)
	}
	c := configuratorFor(t, secrets, server.URL)

	if err := c.publishAllowedUsers(context.Background(), allowlistState(t, directory.URL), serverName); err != nil {
		t.Fatal(err)
	}
	got := secrets.GetAppContractValue(appName, matrixBotContract, "allowedUsers")
	if got != "@daniel:"+serverName {
		t.Errorf("allowedUsers = %q, want the grant shrunk to daniel", got)
	}
}

func TestPublishAllowedUsersKeepsTheLastValueWhenTheDirectoryIsUnreachable(t *testing.T) {
	serverName := "tuwunel.bloud.example.com"
	directory := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer directory.Close()
	server := homeserver(t, map[string]bool{"@daniel:" + serverName: true})
	defer server.Close()

	secrets := newStoreSecrets()
	if err := secrets.SetAppContractValue(appName, matrixBotContract, "allowedUsers", "@daniel:"+serverName); err != nil {
		t.Fatal(err)
	}
	c := configuratorFor(t, secrets, server.URL)

	if err := c.publishAllowedUsers(context.Background(), allowlistState(t, directory.URL), serverName); err != nil {
		t.Fatalf("an unreachable directory must not fail the node: %v", err)
	}
	if got := secrets.GetAppContractValue(appName, matrixBotContract, "allowedUsers"); got != "@daniel:"+serverName {
		t.Errorf("a provider outage rewrote the allowlist to %q", got)
	}
}

func TestPublishAllowedUsersPublishesAnEmptyListWhenNobodyHasSignedIn(t *testing.T) {
	// An empty allowlist reads as "do not enable the platform" on the consumer side,
	// which is the right reading of a server where no Bloud admin has an account yet.
	serverName := "tuwunel.bloud.example.com"
	directory := authentikDirectory(t, []map[string]any{
		{"pk": 1, "username": "daniel", "email": "daniel@bloud.example.com", "is_active": true, "type": "internal"},
	}, []int{1})
	defer directory.Close()
	server := homeserver(t, map[string]bool{})
	defer server.Close()

	secrets := newStoreSecrets()
	c := configuratorFor(t, secrets, server.URL)

	if err := c.publishAllowedUsers(context.Background(), allowlistState(t, directory.URL), serverName); err != nil {
		t.Fatal(err)
	}
	if got := secrets.GetAppContractValue(appName, matrixBotContract, "allowedUsers"); got != "" {
		t.Errorf("allowedUsers = %q, want empty", got)
	}
}

func TestPublishAllowedUsersWithoutAnIdentityProviderWritesNothing(t *testing.T) {
	serverName := "tuwunel.bloud.example.com"
	server := homeserver(t, map[string]bool{"@daniel:" + serverName: true})
	defer server.Close()

	secrets := newStoreSecrets()
	if err := secrets.SetAppContractValue(appName, matrixBotContract, "allowedUsers", "@daniel:"+serverName); err != nil {
		t.Fatal(err)
	}
	c := configuratorFor(t, secrets, server.URL)
	state := allowlistState(t, "http://127.0.0.1:1")
	state.Integrations.SSO = nil

	if err := c.publishAllowedUsers(context.Background(), state, serverName); err != nil {
		t.Fatal(err)
	}
	if got := secrets.GetAppContractValue(appName, matrixBotContract, "allowedUsers"); got != "@daniel:"+serverName {
		t.Errorf("with no identity provider the allowlist moved to %q", got)
	}
}
