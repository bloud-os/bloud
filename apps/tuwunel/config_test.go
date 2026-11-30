// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func stateWith(dir string) *configurator.AppState {
	return &configurator.AppState{
		DataPath: dir,
		// AppExternalURL prefixes the app's own subdomain, so the routed host this
		// app gets is tuwunel.bloud.example.com.
		PrimaryBaseURL: func() string { return "https://bloud.example.com" },
	}
}

func TestFreezeServerNameKeepsTheFirstValue(t *testing.T) {
	paths := configPaths{stateDir: t.TempDir()}
	var warned [2]string
	warn := func(live, frozen string) { warned = [2]string{live, frozen} }

	got, err := freezeServerName(paths, "tuwunel.bloud.example.com", warn)
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if got != "tuwunel.bloud.example.com" {
		t.Errorf("first pass froze %q", got)
	}
	if warned[0] != "" {
		t.Errorf("a first freeze warned: %v", warned)
	}

	// The operator edits the public URL. Every Matrix id on the server is already
	// minted against the frozen name, so the value must not follow the setting.
	got, err = freezeServerName(paths, "elsewhere.example.com", warn)
	if err != nil {
		t.Fatalf("second freeze: %v", err)
	}
	if got != "tuwunel.bloud.example.com" {
		t.Errorf("the frozen server_name followed the address: %q", got)
	}
	if warned[0] != "elsewhere.example.com" || warned[1] != "tuwunel.bloud.example.com" {
		t.Errorf("the mismatch was not reported: %v", warned)
	}
}

func TestFreezeServerNameRefusesToGuess(t *testing.T) {
	paths := configPaths{stateDir: t.TempDir()}
	got, err := freezeServerName(paths, "", nil)
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if got != "" {
		t.Errorf("an address-less first pass invented %q", got)
	}
}

func TestRegistrationSharedSecretIsStable(t *testing.T) {
	paths := configPaths{configDir: t.TempDir()}
	first, err := registrationSharedSecret(paths)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := registrationSharedSecret(paths)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first != second {
		t.Error("the shared secret changed between passes, and every account Bloud minted with the old one is now unreachable")
	}
	if len(first) != 64 {
		t.Errorf("shared secret is %d hex chars", len(first))
	}
}

func TestRenderConfigShape(t *testing.T) {
	out := renderConfig("tuwunel.bloud.example.com", &oidcProvider{
		ClientID:     "tuwunel-client",
		ClientSecret: "s3cr3t",
		IssuerURL:    "https://sso.bloud.example.com/application/o/matrix/",
		CallbackURL:  "https://tuwunel.bloud.example.com/_matrix/client/unstable/login/sso/callback/tuwunel-client",
	})

	for _, want := range []string{
		`server_name = "tuwunel.bloud.example.com"`,
		`registration_shared_secret_file = "/etc/tuwunel/.reg_shared_secret"`,
		"allow_registration = false",
		"[[global.identity_provider]]",
		`brand = "Authentik"`,
		`name = "Bloud"`,
		`client_id = "tuwunel-client"`,
		`client_secret_file = "/etc/tuwunel/.oidc_secret"`,
		`userid_claims = ["preferred_username"]`,
		"unique_id_fallbacks = false",
		"trusted = true",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("config is missing %s:\n%s", want, out)
		}
	}
}

// TestRenderConfigKeepsTheClientSecretOutOfTheFile pins the reason the provider block
// names a file: this is the artifact most likely to be pasted into a bug report.
func TestRenderConfigKeepsTheClientSecretOutOfTheFile(t *testing.T) {
	out := renderConfig("tuwunel.bloud.example.com", &oidcProvider{
		ClientID:     "tuwunel-client",
		ClientSecret: "s3cr3t",
		IssuerURL:    "https://sso.bloud.example.com/application/o/matrix/",
		CallbackURL:  "https://tuwunel.bloud.example.com/cb",
	})
	if strings.Contains(out, "s3cr3t") {
		t.Errorf("the client secret was written inline:\n%s", out)
	}
}

// TestRenderConfigWithoutSSO pins the shape before Authentik exists: the server must
// still boot, because a pass that cannot render would park the node in ERROR and a
// homeserver with no SSO is a working homeserver.
func TestRenderConfigWithoutSSO(t *testing.T) {
	out := renderConfig("tuwunel.bloud.example.com", nil)
	if strings.Contains(out, "identity_provider") {
		t.Error("an identity provider was rendered with no OIDC output")
	}
	if !strings.Contains(out, `server_name = "tuwunel.bloud.example.com"`) {
		t.Error("the server_name is missing")
	}
}

func TestPreStartIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{Logger: quietLogger()})
	state := stateWith(dir)
	state.SSOEnabled = true
	state.OIDC = &configurator.OIDCOutput{
		ClientID: "tuwunel-client", ClientSecret: "s", IssuerURL: "https://sso/x/",
		RedirectURI: "https://tuwunel.bloud.example.com/cb",
	}

	first, err := c.PreStart(context.TODO(), state)
	if err != nil {
		t.Fatalf("first PreStart: %v", err)
	}
	if !first.RestartNeeded {
		t.Error("the first pass has to create a config the container can boot on")
	}
	second, err := c.PreStart(context.TODO(), state)
	if err != nil {
		t.Fatalf("second PreStart: %v", err)
	}
	if second.RestartNeeded {
		t.Error("a steady-state pass recreated the container, so every ~60s pass would restart the homeserver")
	}

	raw, err := os.ReadFile(filepath.Join(dir, "config", configFileName))
	if err != nil {
		t.Fatalf("config was not written: %v", err)
	}
	if !strings.Contains(string(raw), `server_name = "tuwunel.bloud.example.com"`) {
		t.Errorf("config:\n%s", raw)
	}
}

// TestPreStartWithoutABaseURLFreezesTheDevHost pins what happens on a dev install:
// AppExternalURL falls back to the localhost host, and that becomes the permanent
// server_name. It is worth pinning precisely because it is permanent. An install that
// later sets a real public URL keeps tuwunel.localhost in every Matrix id, and the
// mismatch warning is the only thing that will say so.
func TestPreStartWithoutABaseURLFreezesTheDevHost(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{Logger: quietLogger()})
	if _, err := c.PreStart(context.TODO(), &configurator.AppState{DataPath: dir}); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "config", configFileName))
	if err != nil {
		t.Fatalf("config was not written: %v", err)
	}
	if !strings.Contains(string(raw), `server_name = "tuwunel.localhost"`) {
		t.Errorf("the dev host was not frozen:\n%s", raw)
	}
}

func TestHostOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://tuwunel.bloud.example.com":    "tuwunel.bloud.example.com",
		"http://tuwunel.localhost:8080":        "tuwunel.localhost",
		"https://matrix.example.com/trailing/": "matrix.example.com",
		"":                                     "",
		"http://[::1]:8080":                    "::1",
		"not a url at all \x7f":                "",
	} {
		if got := hostOf(in); got != want {
			t.Errorf("hostOf(%q) = %q, want %q", in, got, want)
		}
	}
}
