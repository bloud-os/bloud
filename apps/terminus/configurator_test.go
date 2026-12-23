// SPDX-License-Identifier: AGPL-3.0-only

package terminus

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// memorySecrets is an in-memory AppSecretsProvider. deleteAll records that the
// withdraw path ran, because that is the one call the configurator makes to take
// a credential back rather than only to publish one.
type memorySecrets struct {
	mu       sync.Mutex
	secrets  map[string]string
	deleted  int
	scopeDel string
}

func newMemorySecrets() *memorySecrets {
	return &memorySecrets{secrets: map[string]string{}}
}

func (s *memorySecrets) GenerateAppAdminPassword(string) (string, error) { return "", nil }

func (s *memorySecrets) GetAppSecret(_, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secrets[key]
}

func (s *memorySecrets) SetAppSecret(_, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets[key] = value
	return nil
}

func (s *memorySecrets) SetAppContractValue(_, contract, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets[contract+"/"+key] = value
	return nil
}

func (s *memorySecrets) GetAppContractValue(_, contract, key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.secrets[contract+"/"+key]
}

func (s *memorySecrets) DeleteAppSecrets(app string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets = map[string]string{}
	s.deleted++
	s.scopeDel = app
	return nil
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

// testState builds an AppState for one pass, with the instance address the
// configurator is expected to hand to the app.
func testState(t *testing.T, base string) *configurator.AppState {
	t.Helper()
	dir := t.TempDir()
	return &configurator.AppState{
		DataPath:       dir,
		BloudDataPath:  dir,
		PrimaryBaseURL: func() string { return base },
	}
}

// newAppConfigurator wires a configurator to a running fake instead of to the
// default localhost address.
func newAppConfigurator(t *testing.T, secrets configurator.AppSecretsProvider, srv *httptest.Server) *Configurator {
	t.Helper()
	return &Configurator{
		Base:    configurator.NewBase(0, defaultPort, nodeName),
		secrets: secrets,
		api:     newAPI(appclient.Factory{}, func() string { return srv.URL }),
		logger:  quietLogger(),
	}
}

func startFake(t *testing.T, fake *fakeTerminus) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return srv
}

// TestPostStartCreatesTheFirstAccount is the point of the contract: the value
// Bloud reveals and the value the app accepts are one value, and the account that
// holds it is the verified one.
func TestPostStartCreatesTheFirstAccount(t *testing.T) {
	fake := newFakeTerminus()
	srv := startFake(t, fake)
	secrets := newMemorySecrets()
	cfg := newAppConfigurator(t, secrets, srv)

	require.NoError(t, cfg.PostStart(context.Background(), testState(t, "http://bloud.example.com")))

	minted := secrets.GetAppSecret(appName, clientPasswordSecret)
	require.NotEmpty(t, minted, "the revealed credential has to be the one the app holds")

	held, ok := fake.passwordOf(accountLogin)
	require.True(t, ok, "the sign-in account was not created")
	assert.Equal(t, minted, held)

	assert.True(t, fake.verifiedFor(accountLogin),
		"only the first registrant is verified, and a verified account is the only one that can sign in")
	assert.Equal(t, accountName, fake.nameOf(accountLogin),
		"Terminus copies the name param onto the user row beside Rodauth's account row")
}

// TestSteadyStatePostStartMakesNoRequest is the resync contract: the pass that
// has nothing to do must not reach the app at all. Rodauth runs bcrypt over every
// password it is given, so an unguarded probe would spend a hash every minute on
// an install with nothing to change.
func TestSteadyStatePostStartMakesNoRequest(t *testing.T) {
	fake := newFakeTerminus()
	srv := startFake(t, fake)
	cfg := newAppConfigurator(t, newMemorySecrets(), srv)
	state := testState(t, "http://bloud.example.com")

	require.NoError(t, cfg.PostStart(context.Background(), state))
	before := fake.callCount()
	require.NoError(t, cfg.PostStart(context.Background(), state))

	assert.Equal(t, before, fake.callCount(), "a settled pass must make no request")
}

// TestPostStartSettlesWhenTheAppAlreadyAcceptsTheCredential covers a lost state
// file on a healthy install. The recovery is to record the outcome, never to
// register: a second account is one that can never sign in.
func TestPostStartSettlesWhenTheAppAlreadyAcceptsTheCredential(t *testing.T) {
	fake := newFakeTerminus()
	srv := startFake(t, fake)
	secrets := newMemorySecrets()
	cfg := newAppConfigurator(t, secrets, srv)
	state := testState(t, "http://bloud.example.com")

	require.NoError(t, cfg.PostStart(context.Background(), state))
	password := secrets.GetAppSecret(appName, clientPasswordSecret)

	// A fresh data dir stands for the state file being gone; the app still holds
	// the account Bloud made.
	require.NoError(t, cfg.PostStart(context.Background(), testState(t, "http://bloud.example.com")))
	assert.Equal(t, password, secrets.GetAppSecret(appName, clientPasswordSecret),
		"a re-run must not mint a second credential")
	assert.Equal(t, 1, fake.accountCount(), "a re-run must not register a second account")
}

// TestPostStartWithdrawsItsCredentialWhenTheAppHoldsAnotherAccount is the honest
// answer to a database Bloud did not create. The app takes the registration and
// then refuses to sign in with the account it made, because only the first
// registrant is verified. Bloud cannot take the existing account over, so it
// offers no credential rather than one that opens nothing.
func TestPostStartWithdrawsItsCredentialWhenTheAppHoldsAnotherAccount(t *testing.T) {
	fake := newFakeTerminus()
	fake.seed("operator@example.com", "chosen-by-a-person")
	srv := startFake(t, fake)
	secrets := newMemorySecrets()
	cfg := newAppConfigurator(t, secrets, srv)
	state := testState(t, "http://bloud.example.com")

	require.NoError(t, cfg.PostStart(context.Background(), state))

	assert.Empty(t, secrets.GetAppSecret(appName, clientPasswordSecret),
		"a password the app never accepted must not sit in the reveal surface")
	assert.Equal(t, stateBlocked, readSettlement(state))
	assert.False(t, fake.verifiedFor(accountLogin),
		"the registration succeeded and left an account that cannot sign in; that is the case this pass must catch")
	assert.Equal(t, "chosen-by-a-person", func() string { p, _ := fake.passwordOf("operator@example.com"); return p }(),
		"the account that was already there must be left alone")
}

// TestPostStartFailsOnARefusalItCannotExplain keeps an unexplained "no" from
// becoming a converged install with no account.
func TestPostStartFailsOnARefusalItCannotExplain(t *testing.T) {
	fake := newFakeTerminus()
	fake.refuseWith = "You must provide a value for the Name field"
	srv := startFake(t, fake)
	cfg := newAppConfigurator(t, newMemorySecrets(), srv)
	state := testState(t, "http://bloud.example.com")

	err := cfg.PostStart(context.Background(), state)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "Name field")
	assert.False(t, settled(state), "an unexplained refusal is not an outcome to settle on")
}

// TestPostStartRetriesAServerFault separates "the app refused" from "the app
// could not be asked": only the first is final.
func TestPostStartRetriesAServerFault(t *testing.T) {
	fake := newFakeTerminus()
	srv := startFake(t, fake)
	cfg := newAppConfigurator(t, newMemorySecrets(), srv)
	state := testState(t, "http://bloud.example.com")

	fake.failNextRegisterWith = 503
	require.Error(t, cfg.PostStart(context.Background(), state))
	assert.False(t, settled(state))

	require.NoError(t, cfg.PostStart(context.Background(), state))
	assert.True(t, settled(state), "the next pass must be able to finish what the fault interrupted")
}

// TestRegisterSendsTheLoginConfirmationField pins the one wire detail the shipped
// gem settled: rodauth reads the confirmation from the param `login-confirm`, and
// a payload that names any other key is refused with 422 before anything is
// written.
func TestRegisterSendsTheLoginConfirmationField(t *testing.T) {
	fake := newFakeTerminus()
	srv := startFake(t, fake)
	cfg := newAppConfigurator(t, newMemorySecrets(), srv)

	require.NoError(t, cfg.PostStart(context.Background(), testState(t, "http://bloud.example.com")))

	sent := fake.lastRegisterBody()
	assert.Equal(t, accountLogin, sent.Login)
	assert.Equal(t, accountLogin, sent.ConfirmLogin,
		"rodauth refuses a registration whose login-confirm does not equal login")
	assert.NotEmpty(t, sent.Password)
}

// TestPostStartSettlesWhenTheAppRefusesTheRegistrationOutright covers the other
// route to the same outcome. Terminus marks a second registrant unverified inside
// after_create_account, and depending on how it renders that redirect the refusal
// can arrive on the registration itself instead of on the sign-in check after it.
func TestPostStartSettlesWhenTheAppRefusesTheRegistrationOutright(t *testing.T) {
	fake := newFakeTerminus()
	fake.refuseWith = "Your account requires verification before proceeding. Please contact administration for access."
	srv := startFake(t, fake)
	secrets := newMemorySecrets()
	cfg := newAppConfigurator(t, secrets, srv)
	state := testState(t, "http://bloud.example.com")

	require.NoError(t, cfg.PostStart(context.Background(), state))

	assert.Empty(t, secrets.GetAppSecret(appName, clientPasswordSecret))
	assert.Equal(t, stateBlocked, readSettlement(state))
}

// TestPreStartWritesTheEnvFileAndConverges is the invariant-2 contract for the
// generated file: the first pass asks for a recreate, the next one is a read.
func TestPreStartWritesTheEnvFileAndConverges(t *testing.T) {
	cfg := NewConfigurator(0, configurator.Deps{Logger: quietLogger()})
	state := testState(t, "http://bloud.example.com")

	first, err := cfg.PreStart(context.Background(), state)
	require.NoError(t, err)
	assert.True(t, first.RestartNeeded, "the values are read at container create")

	second, err := cfg.PreStart(context.Background(), state)
	require.NoError(t, err)
	assert.False(t, second.RestartNeeded, "a steady-state pass must recreate nothing")

	content := readEnvFile(t, state)
	assert.Contains(t, content, "API_URI=http://terminus.bloud.example.com")
	assert.Contains(t, content, "APP_SECRET=")
}

// TestPreStartFollowsTheInstanceAddressAndKeepsTheSigningKey pins both halves of
// the trade the env file makes: the address the device dials tracks the instance
// address, and the signing key must not move, because Terminus derives its session
// and JWT keys from it and a new one logs out every session on every pass.
func TestPreStartFollowsTheInstanceAddressAndKeepsTheSigningKey(t *testing.T) {
	cfg := NewConfigurator(0, configurator.Deps{Logger: quietLogger()})
	state := testState(t, "http://bloud.example.com")
	_, err := cfg.PreStart(context.Background(), state)
	require.NoError(t, err)
	before := configurator.ReadEnvValue(readEnvFileBytes(t, state), "APP_SECRET")
	require.NotEmpty(t, before)

	moved := testState(t, "https://home.example.net")
	// The same data dir, a different address: what an address change looks like.
	moved.DataPath = state.DataPath
	moved.BloudDataPath = state.BloudDataPath
	result, err := cfg.PreStart(context.Background(), moved)
	require.NoError(t, err)
	assert.True(t, result.RestartNeeded)

	content := readEnvFile(t, state)
	assert.Contains(t, content, "API_URI=https://terminus.home.example.net")
	assert.Equal(t, before, configurator.ReadEnvValue([]byte(content), "APP_SECRET"),
		"a new signing key invalidates every session and every device token")
}

// TestWorkerPreStartAsksForItsOwnRecreate is why the worker has a configurator.
// The env file is one file for two containers, and a recreate signal is per node.
func TestWorkerPreStartAsksForItsOwnRecreate(t *testing.T) {
	deps := configurator.Deps{Logger: quietLogger()}
	web := NewConfigurator(0, deps)
	worker := newWorkerConfigurator(deps)
	state := testState(t, "http://bloud.example.com")

	_, err := web.PreStart(context.Background(), state)
	require.NoError(t, err)

	first, err := worker.PreStart(context.Background(), state)
	require.NoError(t, err)
	assert.True(t, first.RestartNeeded,
		"the worker's own container was created from no bytes at all, so it must be created")

	second, err := worker.PreStart(context.Background(), state)
	require.NoError(t, err)
	assert.False(t, second.RestartNeeded)

	// The web node's stamp cannot carry the worker's decision: the file is
	// unchanged for it, and the worker's container still has the old bytes.
	webAgain, err := web.PreStart(context.Background(), state)
	require.NoError(t, err)
	assert.False(t, webAgain.RestartNeeded)
}

// TestPostStartDoesNotRegisterWhenTheSignInProbeFailsToAnswer is the other half of
// separating "the app said no" from "the app could not be asked". A 500 on the
// probe is not a wrong password, and treating it as one would register a second
// account into an install that already has a working one.
func TestPostStartDoesNotRegisterWhenTheSignInProbeFailsToAnswer(t *testing.T) {
	fake := newFakeTerminus()
	srv := startFake(t, fake)
	cfg := newAppConfigurator(t, newMemorySecrets(), srv)
	state := testState(t, "http://bloud.example.com")

	require.NoError(t, cfg.PostStart(context.Background(), state))
	require.Equal(t, 1, fake.accountCount())

	// A fresh data dir stands for the state file being gone, so the probe runs.
	fake.failNextLoginWith = 500
	require.Error(t, cfg.PostStart(context.Background(), testState(t, "http://bloud.example.com")))

	assert.Equal(t, 1, fake.accountCount(), "a probe that could not be answered must not register")
}

func readEnvFile(t *testing.T, state *configurator.AppState) string {
	t.Helper()
	return string(readEnvFileBytes(t, state))
}

func readEnvFileBytes(t *testing.T, state *configurator.AppState) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(state.DataPath, configDir, envFileName))
	require.NoError(t, err)
	return raw
}

// TestRenderEnvIsAParsableEnvFile keeps the generated file inside what the runtime
// accepts: one KEY=value per line, no quoting surprises. A line with no `=` is a
// container-create failure, not a warning.
func TestRenderEnvIsAParsableEnvFile(t *testing.T) {
	content := renderEnv("secret/value+with_symbols", "http://terminus.localhost:8080")
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		require.True(t, ok, "env file line without `=`: %q", line)
		assert.NotEmpty(t, key)
	}
	assert.Equal(t, "secret/value+with_symbols", configurator.ReadEnvValue([]byte(content), "APP_SECRET"))
}
