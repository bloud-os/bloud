// SPDX-License-Identifier: AGPL-3.0-only

package secrets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManager_GeneratesOnFirstLoad(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	// Verify secrets were generated
	if m.GetPostgresPassword() == "" {
		t.Error("postgresPassword not generated")
	}
	if m.GetAuthentikSecretKey() == "" {
		t.Error("authentikSecretKey not generated")
	}
	if m.GetAuthentikBootstrapPassword() == "" {
		t.Error("authentikBootstrapPassword not generated")
	}
	if m.GetAuthentikBootstrapToken() == "" {
		t.Error("authentikBootstrapToken not generated")
	}
	if m.GetLDAPOutpostToken() == "" {
		t.Error("ldapOutpostToken not generated")
	}
	if m.GetLDAPBindPassword() == "" {
		t.Error("ldapBindPassword not generated")
	}
	if m.GetSSOHostSecret() == "" {
		t.Error("ssoHostSecret not generated")
	}

	// Verify file was created
	if _, err := os.Stat(secretsPath); os.IsNotExist(err) {
		t.Error("secrets file not created")
	}
}

func TestManager_PersistsSecrets(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	// Generate secrets
	m1 := NewManager(secretsPath)
	if err := m1.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	origPassword := m1.GetPostgresPassword()
	origSecretKey := m1.GetAuthentikSecretKey()

	// Load again with a new manager
	m2 := NewManager(secretsPath)
	if err := m2.Load(); err != nil {
		t.Fatalf("failed to load second time: %v", err)
	}

	// Verify secrets are the same
	if m2.GetPostgresPassword() != origPassword {
		t.Error("postgresPassword changed on reload")
	}
	if m2.GetAuthentikSecretKey() != origSecretKey {
		t.Error("authentikSecretKey changed on reload")
	}
}

func TestManager_SecretsAreUnique(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	// All secrets should be different
	secrets := []string{
		m.GetPostgresPassword(),
		m.GetAuthentikSecretKey(),
		m.GetAuthentikBootstrapPassword(),
		m.GetAuthentikBootstrapToken(),
		m.GetLDAPOutpostToken(),
		m.GetLDAPBindPassword(),
		m.GetSSOHostSecret(),
	}

	seen := make(map[string]bool)
	for i, s := range secrets {
		if seen[s] {
			t.Errorf("secret at index %d is a duplicate", i)
		}
		seen[s] = true
	}
}

func TestManager_SecretsHaveCorrectLength(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	tests := []struct {
		name   string
		secret string
		minLen int
	}{
		{"postgresPassword", m.GetPostgresPassword(), 32},
		{"authentikSecretKey", m.GetAuthentikSecretKey(), 64},
		{"authentikBootstrapPassword", m.GetAuthentikBootstrapPassword(), 32},
		{"authentikBootstrapToken", m.GetAuthentikBootstrapToken(), 48},
		{"ldapOutpostToken", m.GetLDAPOutpostToken(), 48},
		{"ldapBindPassword", m.GetLDAPBindPassword(), 32},
		{"ssoHostSecret", m.GetSSOHostSecret(), 64},
	}

	for _, tc := range tests {
		if len(tc.secret) < tc.minLen {
			t.Errorf("%s: expected length >= %d, got %d", tc.name, tc.minLen, len(tc.secret))
		}
	}
}

func TestManager_AppSecrets(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	// Set an app secret
	if err := m.SetAppSecret("miniflux", "oauthClientSecret", "test-secret-123"); err != nil {
		t.Fatalf("failed to set app secret: %v", err)
	}

	// Verify it can be retrieved
	if got := m.GetAppSecret("miniflux", "oauthClientSecret"); got != "test-secret-123" {
		t.Errorf("expected 'test-secret-123', got '%s'", got)
	}

	// Verify persistence
	m2 := NewManager(secretsPath)
	if err := m2.Load(); err != nil {
		t.Fatalf("failed to load second time: %v", err)
	}

	if got := m2.GetAppSecret("miniflux", "oauthClientSecret"); got != "test-secret-123" {
		t.Errorf("after reload: expected 'test-secret-123', got '%s'", got)
	}
}

func TestManager_GenerateAppAdminPassword(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	// Generate password for app
	password1, err := m.GenerateAppAdminPassword("jellyseerr")
	if err != nil {
		t.Fatalf("failed to generate password: %v", err)
	}

	if len(password1) < 24 {
		t.Errorf("password too short: %d", len(password1))
	}

	// Calling again should return the same password
	password2, err := m.GenerateAppAdminPassword("jellyseerr")
	if err != nil {
		t.Fatalf("failed to get password second time: %v", err)
	}

	if password1 != password2 {
		t.Error("password changed on second call")
	}

	// Verify via GetAppSecret
	if got := m.GetAppSecret("jellyseerr", "adminPassword"); got != password1 {
		t.Errorf("GetAppSecret returned different value: %s", got)
	}
}

func TestManager_DeleteAppSecrets(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	// Set some secrets
	if err := m.SetAppSecret("testapp", "adminPassword", "pass123"); err != nil {
		t.Fatalf("failed to set secret: %v", err)
	}
	if err := m.SetAppSecret("testapp", "oauthClientSecret", "oauth123"); err != nil {
		t.Fatalf("failed to set secret: %v", err)
	}

	// Delete
	if err := m.DeleteAppSecrets("testapp"); err != nil {
		t.Fatalf("failed to delete secrets: %v", err)
	}

	// Verify deleted
	if got := m.GetAppSecret("testapp", "adminPassword"); got != "" {
		t.Errorf("expected empty string, got '%s'", got)
	}
	if got := m.GetAppSecret("testapp", "oauthClientSecret"); got != "" {
		t.Errorf("expected empty string, got '%s'", got)
	}

	// Verify persisted
	m2 := NewManager(secretsPath)
	if err := m2.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}
	if got := m2.GetAppSecret("testapp", "adminPassword"); got != "" {
		t.Error("secret not deleted from file")
	}

	// A second delete of the same scope is a no-op, not an error: the
	// uninstall retry path calls DeleteAppSecrets again, and a scope that is
	// already gone must not turn a completed uninstall into a failure.
	if err := m.DeleteAppSecrets("testapp"); err != nil {
		t.Fatalf("second delete of an already-deleted scope failed: %v", err)
	}
	// Deleting a scope that never existed is also a no-op.
	if err := m.DeleteAppSecrets("never-installed"); err != nil {
		t.Fatalf("delete of a never-existing scope failed: %v", err)
	}
}

func TestManager_GetAllSecrets(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	if err := m.SetAppSecret("app1", "adminPassword", "pass1"); err != nil {
		t.Fatalf("failed to set secret: %v", err)
	}

	all := m.GetAllSecrets()
	if all == nil {
		t.Fatal("GetAllSecrets returned nil")
	}

	if all.PostgresPassword != m.GetPostgresPassword() {
		t.Error("PostgresPassword mismatch")
	}

	if all.AppSecrets["app1"].AdminPassword != "pass1" {
		t.Error("AppSecrets not included")
	}

	// Verify it's a copy (modification doesn't affect original)
	all.PostgresPassword = "modified"
	if m.GetPostgresPassword() == "modified" {
		t.Error("GetAllSecrets returned mutable reference")
	}
}

func TestManager_MigratesPartialSecrets(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	// Write a partial secrets file (simulating old version)
	partialSecrets := `{
		"postgresPassword": "existing-password"
	}`
	if err := os.WriteFile(secretsPath, []byte(partialSecrets), 0600); err != nil {
		t.Fatalf("failed to write partial secrets: %v", err)
	}

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	// Existing secret should be preserved
	if m.GetPostgresPassword() != "existing-password" {
		t.Errorf("expected 'existing-password', got '%s'", m.GetPostgresPassword())
	}

	// New secrets should be generated
	if m.GetAuthentikSecretKey() == "" {
		t.Error("authentikSecretKey not migrated")
	}
	if m.GetSSOHostSecret() == "" {
		t.Error("ssoHostSecret not migrated")
	}
}

func TestManager_FilePermissions(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	info, err := os.Stat(secretsPath)
	if err != nil {
		t.Fatalf("failed to stat secrets file: %v", err)
	}

	// File should be owner read/write only (0600)
	perm := info.Mode().Perm()
	if perm != 0600 {
		t.Errorf("expected permissions 0600, got %o", perm)
	}
}

// The API token is the credential the CLI and e2e helpers present to reach the
// admin surface from a trusted position (PR 4). It must exist on every install,
// including ones whose secrets.json predates the field.
func TestManager_APITokenGeneratedAndPersisted(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}
	token := m.GetAPIToken()
	if token == "" {
		t.Fatal("apiToken not generated")
	}
	if len(token) < 32 {
		t.Errorf("apiToken too short to be a credential: %d chars", len(token))
	}

	// The token must survive a reload with the same value, or every running
	// CLI invocation would be invalidated by a host-agent restart.
	again := NewManager(secretsPath)
	if err := again.Load(); err != nil {
		t.Fatalf("failed to reload: %v", err)
	}
	if again.GetAPIToken() != token {
		t.Error("apiToken changed across reload")
	}
}

func TestManager_APITokenBackfilledOnLegacyFile(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	// A file written before the field existed.
	legacy := `{"postgresPassword":"p","authentikSecretKey":"a","authentikBootstrapPassword":"b",` +
		`"authentikBootstrapToken":"c","ldapOutpostToken":"d","ldapBindPassword":"e","ssoHostSecret":"f"}`
	if err := os.WriteFile(secretsPath, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load legacy file: %v", err)
	}
	if m.GetAPIToken() == "" {
		t.Fatal("apiToken was not backfilled into an existing secrets file")
	}
	if m.GetPostgresPassword() != "p" {
		t.Error("backfill must not rotate existing secrets")
	}
}

// The token file is the CLI's read path (a plain cat, so the CLI never parses
// JSON or holds the whole secrets file). It must be owner-only, like
// secrets.json.
func TestManager_WritesAPITokenFile(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}

	tokenPath := filepath.Join(tmpDir, APITokenFileName)
	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatalf("API token file missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Errorf("API token file mode = %o, want 600", perm)
	}
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != m.GetAPIToken()+"\n" {
		t.Errorf("API token file content mismatch: %q", got)
	}
}

// A crash between the secrets file and the derived token file must not leave
// the CLI without a credential: the next load repairs a missing token file
// without rewriting secrets.json.
func TestManager_LoadRepairsMissingAPITokenFile(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}
	tokenPath := filepath.Join(tmpDir, APITokenFileName)
	if err := os.Remove(tokenPath); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(secretsPath)
	if err != nil {
		t.Fatal(err)
	}

	again := NewManager(secretsPath)
	if err := again.Load(); err != nil {
		t.Fatalf("failed to reload: %v", err)
	}
	if got := again.GetAPIToken(); got != m.GetAPIToken() {
		t.Errorf("apiToken changed across reload: %q != %q", got, m.GetAPIToken())
	}
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatalf("API token file was not repaired: %v", err)
	}
	if string(data) != m.GetAPIToken()+"\n" {
		t.Errorf("repaired API token file content mismatch: %q", string(data))
	}
	after, err := os.Stat(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("repairing the token file rewrote secrets.json")
	}
}

// A failed token-file write must surface as an error rather than report the
// secret as saved.
func TestManager_SaveReportsAPITokenFileError(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load: %v", err)
	}
	tokenPath := filepath.Join(tmpDir, APITokenFileName)
	if err := os.Remove(tokenPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(tokenPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.SetAppSecret("app", "adminPassword", "secret"); err == nil {
		t.Fatal("expected save to fail when the token path is a directory")
	}
}

// The CLI (a separate Go module) mirrors this filename in
// cli/executor.DataDirs.APITokenPath, and e2e/lib/api.ts reads the same file.
// Renaming it here means updating both.
func TestAPITokenFileNameIsStable(t *testing.T) {
	if APITokenFileName != "host-agent-api-token" {
		t.Fatalf("APITokenFileName changed to %q: update cli/executor.DataDirs.APITokenPath "+
			"and e2e/lib/api.ts, then this guard", APITokenFileName)
	}
}

// A secrets file from a newer Bloud carries a version this build does not
// understand. Loading it must fail rather than drop fields or overwrite the
// file with an older schema.
func TestManager_RefusesNewerVersion(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")

	newer := `{"version":2,"postgresPassword":"p"}`
	if err := os.WriteFile(secretsPath, []byte(newer), 0600); err != nil {
		t.Fatal(err)
	}

	m := NewManager(secretsPath)
	err := m.Load()
	if err == nil {
		t.Fatal("expected an error loading a secrets file from a newer version")
	}
	for _, want := range []string{"2", "1", secretsPath} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	data, err := os.ReadFile(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != newer {
		t.Errorf("loading a newer file modified it: %q", string(data))
	}
}

const legacySecretsJSON = `{"postgresPassword":"p","authentikSecretKey":"a",` +
	`"authentikBootstrapPassword":"b","authentikBootstrapToken":"c",` +
	`"ldapOutpostToken":"d","ldapBindPassword":"e",` +
	`"caldavServicePassword":"f","calendarServicePassword":"g",` +
	`"ssoHostSecret":"h","apiToken":"i",` +
	`"appSecrets":{"sonarr":{"adminPassword":"app-pass","published":{"apiKey":"key"}}}}`

// A legacy file with no version loads unchanged.
func TestManager_LegacyFileLoadsUnchanged(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")
	if err := os.WriteFile(secretsPath, []byte(legacySecretsJSON), 0600); err != nil {
		t.Fatal(err)
	}

	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load legacy file: %v", err)
	}
	if m.GetPostgresPassword() != "p" || m.GetAppSecret("sonarr", "adminPassword") != "app-pass" ||
		m.GetAppSecret("sonarr", "apiKey") != "key" {
		t.Error("loading the legacy file changed its secrets")
	}
	afterLoad, err := os.ReadFile(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterLoad) != legacySecretsJSON {
		t.Error("loading a complete legacy file rewrote it")
	}
}

// The next write after loading a legacy file stamps version 1 and keeps every
// secret.
func TestManager_LegacyFileGainsVersionOnNextWrite(t *testing.T) {
	tmpDir := t.TempDir()
	secretsPath := filepath.Join(tmpDir, "secrets.json")
	if err := os.WriteFile(secretsPath, []byte(legacySecretsJSON), 0600); err != nil {
		t.Fatal(err)
	}
	m := NewManager(secretsPath)
	if err := m.Load(); err != nil {
		t.Fatalf("failed to load legacy file: %v", err)
	}

	if err := m.SetAppSecret("sonarr", "apiKey", "rotated"); err != nil {
		t.Fatalf("failed to write after loading legacy file: %v", err)
	}
	data, err := os.ReadFile(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if got, ok := raw["version"]; !ok || got != float64(1) {
		t.Errorf("version after write = %v, want 1", got)
	}

	m2 := NewManager(secretsPath)
	if err := m2.Load(); err != nil {
		t.Fatalf("failed to load written file: %v", err)
	}
	if m2.GetPostgresPassword() != "p" || m2.GetAppSecret("sonarr", "apiKey") != "rotated" {
		t.Error("secrets did not round-trip through the versioned file")
	}
}
