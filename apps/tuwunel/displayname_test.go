// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// profileServer answers the two profile calls nameBot makes and records what a
// write carried.
func profileServer(t *testing.T, current string, puts *int, wrote *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, displayNameSuffix):
			_ = json.NewEncoder(w).Encode(map[string]string{"displayname": current})
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, displayNameSuffix):
			body, _ := io.ReadAll(r.Body)
			var payload map[string]string
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Errorf("the write body is not the JSON object the client-server API asks for: %v", err)
			}
			*wrote = payload["displayname"]
			*puts++
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func nameBotConfigurator(t *testing.T, homeserverURL string) *Configurator {
	t.Helper()
	f := appclient.Factory{}
	c := NewConfigurator(0, configurator.Deps{
		Logger: quietLogger(),
		HTTP:   configurator.HTTPFactory(&f),
	})
	c.SetBaseURL(homeserverURL)
	return c
}

// TestNameBotRenamesAnAccountThatCarriesAnotherName covers the case this exists
// for: an account registered before Bloud named it, which a live Tuwunel named
// from the localpart and its own display-name suffix.
func TestNameBotRenamesAnAccountThatCarriesAnotherName(t *testing.T) {
	puts, wrote := 0, ""
	srv := profileServer(t, "bloud-bot 💕", &puts, &wrote)
	defer srv.Close()

	if err := nameBotConfigurator(t, srv.URL).nameBot(context.Background(),
		botAccount{UserID: "@bloud-bot:tuwunel.example.com", AccessToken: "tok"}); err != nil {
		t.Fatalf("nameBot: %v", err)
	}
	if puts != 1 {
		t.Fatalf("the name was written %d times, want once", puts)
	}
	if wrote != botDisplayName {
		t.Errorf("the name written is %q, want %q", wrote, botDisplayName)
	}
}

// TestNameBotLeavesANameThatAlreadyMatches keeps a steady-state resync a read, as
// invariant 2 asks of every configurator.
func TestNameBotLeavesANameThatAlreadyMatches(t *testing.T) {
	puts, wrote := 0, ""
	srv := profileServer(t, botDisplayName, &puts, &wrote)
	defer srv.Close()

	if err := nameBotConfigurator(t, srv.URL).nameBot(context.Background(),
		botAccount{UserID: "@bloud-bot:tuwunel.example.com", AccessToken: "tok"}); err != nil {
		t.Fatalf("nameBot: %v", err)
	}
	if puts != 0 {
		t.Errorf("a matching name was rewritten %d times, want no write", puts)
	}
}
