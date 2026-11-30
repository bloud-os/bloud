// SPDX-License-Identifier: AGPL-3.0-only

//go:build live

// This test needs podman and network access to pull the homeserver image, so it is
// excluded from the normal suite. Run it with `go test -tags live ./matrix/` after
// a change to the rendered config or to the registration handshake: it is the only
// check that the two agree with what the real server accepts.

package tuwunel

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

func TestLiveTuwunelBootsOnTheRenderedConfig(t *testing.T) {
	const serverName = "matrix.test.local"
	dir := t.TempDir()
	paths := configPaths{
		configDir: filepath.Join(dir, "config"),
		dataDir:   filepath.Join(dir, "data"),
		stateDir:  filepath.Join(dir, "state"),
	}
	for _, d := range []string{paths.configDir, paths.dataDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	secret, err := registrationSharedSecret(paths)
	if err != nil {
		t.Fatal(err)
	}
	// The identity provider block is the part of the config the docs describe but the
	// image disagrees with, so the boot that matters is the one with a provider in it.
	// The issuer is unreachable on purpose: Tuwunel discovers a provider at login, not
	// at boot, and a live test must not need a network.
	oidc := &oidcProvider{
		ClientID:     "tuwunel-client",
		ClientSecret: "live-test-secret",
		IssuerURL:    "https://sso.invalid.example/application/o/matrix/",
		CallbackURL:  "https://matrix.test.local/_matrix/client/unstable/login/sso/callback/tuwunel-client",
	}
	if err := writeOIDCSecret(paths, oidc.ClientSecret); err != nil {
		t.Fatal(err)
	}
	// The container paths stay as rendered: configDir is mounted at /etc/tuwunel
	// and dataDir at /var/lib/tuwunel, so the file the server reads names the
	// container path rather than this host's temp directory. Only the port is local.
	cfg := strings.ReplaceAll(renderConfig(serverName, oidc), `port = 8008`, `port = 18008`)
	if err := os.WriteFile(filepath.Join(paths.configDir, configFileName), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	// The container is named and removed by this test. Killing the `podman run`
	// process does not stop the container it started, so a run that fails early
	// would otherwise leave a server on the port and the next run would talk to it.
	const container = "bloud-matrix-livetest"
	_ = exec.Command("podman", "rm", "-f", container).Run()
	if resp, err := http.Get("http://127.0.0.1:18008/_matrix/client/versions"); err == nil {
		_ = resp.Body.Close()
		t.Fatal("something already answers on 18008; stop it before running this test")
	}

	cmd := exec.Command("podman", "run", "--rm", "--name", container, "-p", "18008:18008",
		"-v", paths.configDir+":/etc/tuwunel:ro", "-v", paths.dataDir+":/var/lib/tuwunel",
		"ghcr.io/matrix-construct/tuwunel:v1.9.4", "-c", "/etc/tuwunel/"+configFileName)
	out := &strings.Builder{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = exec.Command("podman", "rm", "-f", container).Run()
	}()

	const base = "http://127.0.0.1:18008"
	deadline := time.Now().Add(60 * time.Second)
	for {
		resp, err := http.Get(base + "/_matrix/client/versions")
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the homeserver never answered:\n%s", out.String())
		}
		time.Sleep(500 * time.Millisecond)
	}

	// The server offers the provider Bloud wrote. A required key the block is missing
	// stops the boot, and a key named wrongly leaves the provider off this list with a
	// healthy server, which is the failure a config-only test cannot see.
	loginResp, err := http.Get(base + "/_matrix/client/v3/login")
	if err != nil {
		t.Fatalf("the login flow list did not answer: %v", err)
	}
	defer loginResp.Body.Close()
	flows, err := io.ReadAll(loginResp.Body)
	if err != nil {
		t.Fatalf("reading the login flow list: %v", err)
	}
	if !strings.Contains(string(flows), `"id":"tuwunel-client"`) {
		t.Errorf("the identity provider Bloud wrote is not offered for login:\n%s", flows)
	}

	f := appclient.Factory{}
	api := newAPI(configurator.HTTPFactory(&f), func() string { return base })
	ctx := context.Background()

	bot, err := api.registerBot(ctx, secret, "bloud-bot", "testpass123", false)
	if err != nil {
		t.Fatalf("registerBot: %v\nserver output:\n%s", err, out.String())
	}
	if !strings.HasPrefix(bot.UserID, "@bloud-bot:matrix.test.local") {
		t.Errorf("unexpected user id %q", bot.UserID)
	}
	who, err := api.whoami(ctx, bot.AccessToken)
	if err != nil {
		t.Fatalf("whoami: %v", err)
	}
	if who != bot.UserID {
		t.Errorf("whoami says %q, registration said %q", who, bot.UserID)
	}

	// The allowlist probe runs on the bot's own token, which is not a server admin.
	// A live check is the only thing that keeps it honest: the admin user list answers
	// 403 to that token, so the profile endpoint is the only way to learn that an
	// account exists.
	if ok, err := api.userExists(ctx, bot.UserID); err != nil || !ok {
		t.Errorf("the server denies its own account: ok=%v err=%v", ok, err)
	}
	if ok, err := api.userExists(ctx, "@nobody:"+serverName); err != nil || ok {
		t.Errorf("the server answered for an account that does not exist: ok=%v err=%v", ok, err)
	}

	// A second registration of the same localpart must not mint a second bot.
	if _, err := api.registerBot(ctx, secret, "bloud-bot", "other", false); err == nil {
		t.Error("re-registering the same localpart succeeded")
	}
	again, err := api.login(ctx, "bloud-bot", "testpass123")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if again.UserID != bot.UserID {
		t.Errorf("login returned %q, want %q", again.UserID, bot.UserID)
	}
}
