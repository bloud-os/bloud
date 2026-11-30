// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const (
	configFileName = "tuwunel.toml"
	// secretFileName holds the registration shared secret. Tuwunel reads it
	// through registration_shared_secret_file so the value never appears in the
	// main config, which is the file most likely to be copied into a bug report.
	secretFileName = ".reg_shared_secret"
	// oidcSecretFileName holds the identity provider's client secret, read the same
	// way for the same reason.
	oidcSecretFileName = ".oidc_secret"
	stateDirName       = "state"
	// serverNameFile freezes the one value that cannot be changed later.
	serverNameFile = "server-name"
)

// configPaths are the host paths this app's state lives at. The container sees
// configDir mounted at /etc/tuwunel and dataDir at /var/lib/tuwunel, and the two
// must agree with metadata.yaml.
type configPaths struct {
	configDir string
	dataDir   string
	stateDir  string
}

func pathsFor(state *configurator.AppState) configPaths {
	return configPaths{
		configDir: filepath.Join(state.DataPath, "config"),
		dataDir:   filepath.Join(state.DataPath, "data"),
		stateDir:  filepath.Join(state.DataPath, stateDirName),
	}
}

// freezeServerName returns the server_name this homeserver is committed to.
//
// A Matrix user ID is `@localpart:server_name`, and the server_name is baked into
// every ID the server has ever issued, including the bot's and every room's. There
// is no rename: Tuwunel says so in its own generated config, and a wipe is the only
// way back. So the value is written once and read back forever.
//
// The live address is not the authority after that first write. The public URL is an
// operator-editable setting, so a later edit changes the routed host while every ID
// on the server stays where it was. That mismatch is reported, not repaired: there is
// nothing to repair it with.
func freezeServerName(paths configPaths, liveHost string, warn func(live, frozen string)) (string, error) {
	path := filepath.Join(paths.stateDir, serverNameFile)
	stored, err := os.ReadFile(path)
	if err == nil {
		frozen := strings.TrimSpace(string(stored))
		if frozen != "" {
			if liveHost != "" && liveHost != frozen && warn != nil {
				warn(liveHost, frozen)
			}
			return frozen, nil
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("reading the frozen server_name: %w", err)
	}

	if liveHost == "" {
		// Nothing to freeze from. The server starts without a server_name and the
		// catalog's own validation refuses it, which parks the node in ERROR with
		// a reason instead of letting it mint IDs under a guess.
		return "", nil
	}
	if err := os.MkdirAll(paths.stateDir, 0o755); err != nil {
		return "", fmt.Errorf("creating the state directory: %w", err)
	}
	if _, err := managedfile.Write(path, []byte(liveHost+"\n"), managedfile.ModeHostOnly); err != nil {
		return "", fmt.Errorf("freezing the server_name: %w", err)
	}
	return liveHost, nil
}

// storedServerName reads the frozen server_name, or "" when no pass has frozen one
// yet. PostStart needs the name the accounts on the server actually carry, and that
// is the frozen value rather than whatever the address says today.
func storedServerName(paths configPaths) string {
	raw, err := os.ReadFile(filepath.Join(paths.stateDir, serverNameFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// registrationSharedSecret returns the secret Bloud uses to mint accounts on its
// own homeserver. It is generated once and lives in the config directory, which is
// the directory Tuwunel is told to read it from.
func registrationSharedSecret(paths configPaths) (string, error) {
	path := filepath.Join(paths.configDir, secretFileName)
	if existing, err := os.ReadFile(path); err == nil {
		if secret := strings.TrimSpace(string(existing)); secret != "" {
			return secret, nil
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("reading the registration shared secret: %w", err)
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating the registration shared secret: %w", err)
	}
	secret := hex.EncodeToString(raw)
	if _, err := managedfile.Write(path, []byte(secret+"\n"), managedfile.ModeHostOnly); err != nil {
		return "", fmt.Errorf("writing the registration shared secret: %w", err)
	}
	return secret, nil
}

// oidcProvider is the identity provider block, filled from the OIDC output Bloud's
// own provider hands this app.
type oidcProvider struct {
	ClientID     string
	ClientSecret string
	IssuerURL    string
	CallbackURL  string
}

// writeOIDCSecret puts the client secret in its own file, so the TOML names a path
// rather than carrying the value. Tuwunel reads it through client_secret_file, which
// takes priority over the inline key.
func writeOIDCSecret(paths configPaths, secret string) error {
	if _, err := managedfile.Write(filepath.Join(paths.configDir, oidcSecretFileName),
		[]byte(secret+"\n"), managedfile.ModeHostOnly); err != nil {
		return fmt.Errorf("writing the identity provider secret: %w", err)
	}
	return nil
}

// renderConfig writes the TOML Tuwunel boots on.
//
// Bloud authors this file whole on every pass rather than merging into a file the
// operator might have edited. Tuwunel reads its one config file at startup and has
// no reload, so a partial edit cannot take effect anyway, and a second source of
// truth would let the two drift on the values that are permanent.
func renderConfig(serverName string, oidc *oidcProvider) string {
	var b strings.Builder
	b.WriteString("# Written by Bloud on every reconciliation pass. Edits here are overwritten.\n")
	b.WriteString("[global]\n")
	fmt.Fprintf(&b, "server_name = %q\n", serverName)
	b.WriteString(`database_path = "/var/lib/tuwunel"` + "\n")
	b.WriteString(`address = "0.0.0.0"` + "\n")
	b.WriteString("port = 8008\n")
	// Registration stays closed to anyone without the shared secret. The operator
	// gets a Matrix account by signing in through Bloud, not by an open form.
	b.WriteString("allow_registration = false\n")
	fmt.Fprintf(&b, "registration_shared_secret_file = %q\n", "/etc/tuwunel/"+secretFileName)
	// Tuwunel appends a heart to every new account's display name. Bloud names the
	// accounts it mints, and a person's name is their own, so the suffix is off.
	b.WriteString(`new_user_displayname_suffix = ""` + "\n")

	if oidc != nil && oidc.ClientID != "" {
		b.WriteString("\n[[global.identity_provider]]\n")
		// The brand is Authentik because that is what Bloud runs, and a known brand gets
		// Tuwunel's built-in defaults and workarounds. The display name is Bloud's, since
		// that is the name the operator recognises on a login page.
		b.WriteString(`brand = "Authentik"` + "\n")
		b.WriteString(`name = "Bloud"` + "\n")
		fmt.Fprintf(&b, "client_id = %q\n", oidc.ClientID)
		// The secret is a path, never the value. This is the file most likely to be
		// pasted into a bug report.
		fmt.Fprintf(&b, "client_secret_file = %q\n", "/etc/tuwunel/"+oidcSecretFileName)
		fmt.Fprintf(&b, "issuer_url = %q\n", oidc.IssuerURL)
		fmt.Fprintf(&b, "callback_url = %q\n", oidc.CallbackURL)
		// The localpart comes from the username claim and nothing else, and a missing
		// claim is an error rather than a random name. A silent random localpart would
		// mint an ID nobody can recognise or predict, on a server where the IDs cannot
		// be taken back.
		b.WriteString(`userid_claims = ["preferred_username"]` + "\n")
		b.WriteString("unique_id_fallbacks = false\n")
		// Bloud runs the identity provider, so a claim can be trusted to name an
		// existing account rather than only to mint a new one. Without this an
		// operator who signs in twice gets a second identity.
		b.WriteString("trusted = true\n")
		b.WriteString("registration = true\n")
	}
	return b.String()
}
