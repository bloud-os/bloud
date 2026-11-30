// SPDX-License-Identifier: AGPL-3.0-only

// Package terminus configures Terminus, the TRMNL BYOS server for e-ink displays.
//
// Terminus takes almost all of its configuration from the environment, so
// metadata.yaml states most of it. PreStart writes the two values that cannot be
// declared there: the install's session signing key, and the address a display
// dials.
//
// What the environment cannot carry is the account. Terminus can seed no
// administrator from the environment and can set a password only for a caller who
// can already sign in. Its registration route is open, and only the first
// registrant is verified. So PostStart registers that account itself, with a
// password Bloud mints and stores. See INTEGRATION.md.
package terminus

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

const appName = "terminus"

// nodeName is this app's routed graph node and container name.
const nodeName = "apps-terminus"

// workerNode is the Sidekiq node. It gets its own configurator only because it
// creates a container from the same generated env file; see worker.go.
const workerNode = "apps-terminus-worker"

// defaultPort is the app's own web port, matching metadata.yaml's `port`.
const defaultPort = 2300

const (
	// accountName is the display name Terminus shows for the account it creates.
	accountName = "Bloud"
	// accountLogin is the account's sign-in name. Terminus labels this field
	// "Email" and stores it in the user's email column, so it has to look like an
	// address even though nothing is ever sent to it.
	//
	// It is a fixed literal rather than something derived from the instance
	// address on purpose: the value is written once, into a row Bloud can never
	// rewrite, and an address that later changed would leave the account named for
	// a host it does not answer on.
	accountLogin = "bloud@terminus.local"
)

// clientPasswordSecret is the key this app publishes under its clientPassword
// contract: the value a user reveals once and types into Terminus's sign-in form.
const clientPasswordSecret = "password"

// clientPasswordBytes is the entropy of the sign-in password a person reveals.
// It is typed by hand, so it is the value an attacker gets to guess at, and
// base64url costs it a character per 6 bits of entropy.
const clientPasswordBytes = 24

// stateFileName records how the account step ended, so a steady-state resync
// makes no request at all. See settle.
const stateFileName = "accounts.state"

const (
	// stateCreated, stateExisting, and stateBlocked are the three settled
	// outcomes: Bloud made the account, the app already accepted Bloud's
	// credential, or the app holds an account Bloud cannot own.
	stateCreated  = "created"
	stateExisting = "existing"
	stateBlocked  = "blocked"
)

type Configurator struct {
	configurator.Base
	secrets configurator.AppSecretsProvider
	api     *terminusAPI
	logger  *slog.Logger
}

// NewConfigurator builds the web node's configurator from host Deps.
func NewConfigurator(port int, deps configurator.Deps) *Configurator {
	c := &Configurator{
		Base:    configurator.NewBase(port, defaultPort, nodeName),
		secrets: deps.Secrets,
		logger:  configurator.AppLogger(deps.Logger, appName),
	}
	// Both are optional by contract: the CLI and the conformance harness build a
	// configurator with neither, and the app still has an env file to write.
	if deps.HTTP != nil {
		c.api = newAPI(deps.HTTP, c.BaseURLFn())
	}
	return c
}

// PreStart writes the env file both containers of this install are created from.
//
// It reports a recreate whenever this node's container was created from other
// bytes, because these values are read once, at container create: a rewritten
// file with a running container is a file that says one thing while the app runs
// with another.
func (c *Configurator) PreStart(_ context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	if err := ensureWritableDirs(state); err != nil {
		return configurator.NoRestart(), err
	}
	return writeEnvFile(nodeName, state, c.logger)
}

// PostStart makes sure the app has an account the operator can sign in with.
//
// A settled pass reads one small host file and makes no request. That is what
// keeps the ~60s resync from hammering the app's login route: Rodauth hashes
// every password it checks, so an unguarded probe would spend a bcrypt run every
// minute on an install that has nothing to do.
//
// The three settled outcomes are recorded rather than re-derived, because the
// app gives Bloud no way to tell them apart from the outside: nothing it serves
// unauthenticated says whether a user row exists yet.
func (c *Configurator) PostStart(ctx context.Context, state *configurator.AppState) error {
	if state == nil {
		return fmt.Errorf("%s: no app state", appName)
	}
	if c.api == nil || c.secrets == nil {
		c.logger.Warn("no HTTP client or secret store; skipping the sign-in account")
		return nil
	}
	if settled(state) {
		return nil
	}
	if err := c.api.waitServing(ctx); err != nil {
		return fmt.Errorf("%s: waiting for the app to serve: %w", appName, err)
	}
	password, err := c.credential()
	if err != nil || password == "" {
		return err
	}
	return c.settleAccount(ctx, state, password)
}

// credential returns the password this install signs in with, and mints and stores
// one when the store holds none.
//
// The empty answer with no error is the CLI and conformance shape: no store, so no
// credential, and nothing to hand the app. The caller leaves the account step undone
// rather than inventing a password no store can read back.
func (c *Configurator) credential() (string, error) {
	password, minted, err := configurator.EnsureSecret(
		c.secrets, appName, clientPasswordSecret, clientPasswordBytes, "client password")
	if err != nil {
		return "", err
	}
	if password == "" {
		c.logger.Warn("no secret store entry; cannot create the sign-in account")
		return "", nil
	}
	if minted {
		c.logger.Info("minted the sign-in password", "secret", clientPasswordSecret)
	}
	return password, nil
}

// settleAccount drives the app to one of the three recorded outcomes.
//
// The probe runs before the registration, and that order is the safety of the whole
// step. A pass that lost its state file must not register: Terminus verifies only
// the first registrant, so a second account is one that can never sign in, and a
// user row that claims the install has two owners when it has one.
func (c *Configurator) settleAccount(ctx context.Context, state *configurator.AppState, password string) error {
	accepted, err := c.api.login(ctx, accountLogin, password)
	if err != nil {
		return fmt.Errorf("%s: probing the sign-in account: %w", appName, err)
	}
	if accepted {
		if err := settle(state, stateExisting); err != nil {
			return err
		}
		c.logger.Info("the app already accepts the sign-in account", "account", accountLogin)
		return nil
	}

	rejected, err := c.api.register(ctx, accountName, accountLogin, password)
	if err != nil {
		return fmt.Errorf("%s: creating the sign-in account: %w", appName, err)
	}
	if rejected != "" {
		return c.block(state, rejected, expectedRejection(rejected))
	}

	// A created account is not yet a usable one. Terminus marks every registrant
	// after the first Unverified, and it does that without telling anyone: the
	// registration succeeds, and nothing the app serves unauthenticated says
	// whether a user row already existed. The only way to ask is to try to sign in
	// with what was just created.
	accepted, err = c.api.login(ctx, accountLogin, password)
	if err != nil {
		return fmt.Errorf("%s: confirming the sign-in account: %w", appName, err)
	}
	if !accepted {
		return c.block(state, "the app created the account and then refused to sign in with it, "+
			"which is what Terminus does to every account after the first", true)
	}
	if err := settle(state, stateCreated); err != nil {
		return err
	}
	c.logger.Info("created the sign-in account", "account", accountLogin)
	return nil
}

// block settles a pass that cannot leave the operator with a working account, and
// says so.
//
// Bloud cannot take an existing account over: Terminus sets a password only for a
// caller who can already sign in. So a database Bloud did not create (a restored
// backup, or a hand-made account from before Bloud got here) is not one Bloud can
// own. The honest move is to withdraw the minted credential rather than leave a
// reveal surface showing a password that opens nothing.
//
// An unexpected refusal is returned as an error instead. The app understood the
// request and said no for a reason Bloud cannot guess at, and an install with no
// account is not an install to mark as converged.
func (c *Configurator) block(state *configurator.AppState, reason string, expected bool) error {
	if !expected {
		return fmt.Errorf("%s: the app refused the sign-in account: %s", appName, reason)
	}
	// This app publishes exactly one secret, so clearing the app's scope is the
	// same as withdrawing that one value.
	if err := c.secrets.DeleteAppSecrets(appName); err != nil {
		return fmt.Errorf("%s: withdrawing a credential the app never accepted: %w", appName, err)
	}
	if err := settle(state, stateBlocked); err != nil {
		return err
	}
	c.logger.Warn("no sign-in credential was created for this install; "+
		"sign in with the account that is already there, or clear the app's database to let Bloud create one",
		"reason", reason)
	return nil
}

// settled reports whether the account step has an outcome on record.
func settled(state *configurator.AppState) bool {
	return readSettlement(state) != ""
}

// readSettlement reads the recorded outcome. A missing or malformed file is the
// empty answer, which the caller treats as "not settled yet": the login probe
// makes a re-run harmless, and registering is the only outcome it could get wrong.
func readSettlement(state *configurator.AppState) string {
	raw, err := os.ReadFile(filepath.Join(state.DataPath, configDir, stateFileName))
	if err != nil {
		return ""
	}
	kind := strings.TrimSpace(string(raw))
	switch kind {
	case stateCreated, stateExisting, stateBlocked:
		return kind
	}
	return ""
}

// settle records the outcome. It stores the word alone: nothing reads a password
// back out of this file, and a value no code reads is a value no reviewer can trust
// to stay true.
func settle(state *configurator.AppState, kind string) error {
	path := filepath.Join(state.DataPath, configDir, stateFileName)
	if _, err := managedfile.Write(path, []byte(kind+"\n"), managedfile.ModeHostOnly); err != nil {
		return fmt.Errorf("%s: record account outcome: %w", appName, err)
	}
	return nil
}
