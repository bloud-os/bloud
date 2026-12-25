// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/db"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These are the writes the API and the orchestrator delegate to the store and
// that no test reached: the rename, the recorded SSO strategy, the dashboard
// layout, the user delete and its cascade, and the runs of old sessions. Every
// one of them is a single SQL statement, and a wrong column name in one ships
// as a feature that answers 200 and changes nothing.

func TestAppStore_UpdateDisplayName(t *testing.T) {
	db := testdb.SetupTestDB(t)
	apps := NewAppStore(db)
	require.NoError(t, apps.Install("jellyfin", "Jellyfin", "1", nil, nil))

	notified := 0
	var last Change
	apps.SetOnChange(func(ch Change) {
		notified++
		last = ch
	})

	require.NoError(t, apps.UpdateDisplayName("jellyfin", "My Media"))
	app, err := apps.GetByCatalogID("jellyfin")
	require.NoError(t, err)
	require.NotNil(t, app)
	assert.Equal(t, "My Media", app.DisplayName)
	assert.Equal(t, 1, notified, "the SSE stream reads app state through this callback")
	assert.Equal(t, ChangeRename, last.Kind)
	assert.Equal(t, "jellyfin", last.ID)

	err = apps.UpdateDisplayName("gone", "x")
	assert.ErrorContains(t, err, "app not found", "a rename of a missing app must not report success")
}

func TestAppStore_SSOStrategyRoundTrip(t *testing.T) {
	db := testdb.SetupTestDB(t)
	apps := NewAppStore(db)
	require.NoError(t, apps.Install("radicale", "Radicale", "1", nil, nil))

	got, err := apps.GetSSOStrategy("radicale")
	require.NoError(t, err)
	assert.Empty(t, got, "no recorded strategy is empty, not an error")

	require.NoError(t, apps.SetSSOStrategy("radicale", "ldap"))
	got, err = apps.GetSSOStrategy("radicale")
	require.NoError(t, err)
	assert.Equal(t, "ldap", got)

	// The orchestrator compares this value with the catalog's strategy to decide
	// whether the app has to be reset, so clearing it has to read back empty.
	require.NoError(t, apps.SetSSOStrategy("radicale", ""))
	got, err = apps.GetSSOStrategy("radicale")
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = apps.GetSSOStrategy("not-installed")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestPositionStore_SetForUserReplacesTheLayout(t *testing.T) {
	db := testdb.SetupTestDB(t)
	require.NoError(t, NewPreferencesStore(db).EnsureUser("alice"))
	positions := NewPositionStore(db)

	x, y := 1, 2
	_, err := positions.SetForUser("alice", []Position{
		{ElementID: "jellyfin", ElementType: "app", X: &x, Y: &y, W: 2, H: 2},
		{ElementID: "clock", ElementType: "widget", W: 1, H: 1},
	}, 0)
	require.NoError(t, err)

	byID := storedPositions(t, positions, "alice")
	require.Len(t, byID, 2)
	assert.Equal(t, 1, *byID["jellyfin"].X)
	assert.Nil(t, byID["clock"].X, "a position with no coordinates stays NULL through the round trip")
	assert.Equal(t, 2, byID["jellyfin"].W)

	// A save is the whole layout, not a patch: a tile the operator removed must
	// not survive because the write only upserted the ones it still had.
	_, err = positions.SetForUser("alice", []Position{
		{ElementID: "bandcamp", ElementType: "launcher", W: 1, H: 1},
	}, 1)
	require.NoError(t, err)
	byID = storedPositions(t, positions, "alice")
	require.Len(t, byID, 1)
	assert.Contains(t, byID, "bandcamp")

	_, err = positions.SetForUser("alice", nil, 2)
	require.NoError(t, err)
	assert.Empty(t, storedPositions(t, positions, "alice"))
}

func TestPositionStore_RevisionIncrementsOnMatch(t *testing.T) {
	db := testdb.SetupTestDB(t)
	positions := NewPositionStore(db)

	got, revision, err := positions.GetForUser("alice")
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, 0, revision, "a user with no layout starts at revision 0")

	newRevision, err := positions.SetForUser("alice", []Position{{ElementID: "first", ElementType: "app", W: 1, H: 1}}, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, newRevision, "the first save creates the preferences row and returns 1")

	got, revision, err = positions.GetForUser("alice")
	require.NoError(t, err)
	assert.Equal(t, 1, revision)
	require.Len(t, got, 1)
	assert.Equal(t, "first", got[0].ElementID)

	newRevision, err = positions.SetForUser("alice", []Position{{ElementID: "second", ElementType: "app", W: 1, H: 1}}, 1)
	require.NoError(t, err)
	assert.Equal(t, 2, newRevision)
	got, revision, err = positions.GetForUser("alice")
	require.NoError(t, err)
	assert.Equal(t, 2, revision)
	require.Len(t, got, 1)
	assert.Equal(t, "second", got[0].ElementID)
}

func TestPositionStore_StaleRevisionChangesNothing(t *testing.T) {
	db := testdb.SetupTestDB(t)
	positions := NewPositionStore(db)

	_, err := positions.SetForUser("alice", []Position{{ElementID: "saved", ElementType: "app", W: 1, H: 1}}, 0)
	require.NoError(t, err)

	_, err = positions.SetForUser("alice", []Position{{ElementID: "stale", ElementType: "app", W: 1, H: 1}}, 0)
	require.Error(t, err)
	var conflict *RevisionConflictError
	require.True(t, errors.As(err, &conflict))
	assert.Equal(t, 1, conflict.CurrentRevision)

	got, revision, err := positions.GetForUser("alice")
	require.NoError(t, err)
	assert.Equal(t, 1, revision, "a rejected write does not move the revision")
	require.Len(t, got, 1)
	assert.Equal(t, "saved", got[0].ElementID, "a rejected write leaves the stored layout alone")
}

func TestPositionStore_ConcurrentWritesFromSameRevisionSerialize(t *testing.T) {
	// Use the production file-backed DSN with two connections so the writers
	// contend on SQLite's write lock instead of serializing in a one-connection
	// test pool.
	database, err := db.InitDB(t.TempDir())
	require.NoError(t, err)
	database.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = database.Close() })
	positions := NewPositionStore(database)
	_, err = positions.SetForUser("alice", []Position{}, 0)
	require.NoError(t, err)

	const writers = 2
	start := make(chan struct{})
	results := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := positions.SetForUser("alice", []Position{
				{ElementID: string(rune('a' + i)), ElementType: "app", W: 1, H: 1},
			}, 1)
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)

	var wins, conflicts int
	for err := range results {
		if err == nil {
			wins++
			continue
		}
		var conflict *RevisionConflictError
		require.True(t, errors.As(err, &conflict), "a losing write must be a revision conflict, got %v", err)
		assert.Equal(t, 2, conflict.CurrentRevision)
		conflicts++
	}
	assert.Equal(t, 1, wins)
	assert.Equal(t, 1, conflicts)
}

func TestPositionStore_UsersDoNotShareALayout(t *testing.T) {
	db := testdb.SetupTestDB(t)
	prefs := NewPreferencesStore(db)
	require.NoError(t, prefs.EnsureUser("alice"))
	require.NoError(t, prefs.EnsureUser("bob"))
	positions := NewPositionStore(db)

	_, err := positions.SetForUser("alice", []Position{{ElementID: "alice-tile", ElementType: "app", W: 1, H: 1}}, 0)
	require.NoError(t, err)
	_, err = positions.SetForUser("bob", []Position{{ElementID: "bob-tile", ElementType: "app", W: 1, H: 1}}, 0)
	require.NoError(t, err)

	assert.Contains(t, storedPositions(t, positions, "alice"), "alice-tile")
	assert.Contains(t, storedPositions(t, positions, "bob"), "bob-tile")
}

// Uninstall deletes the app for everyone, so its position row must go for
// every user, and only that element. A leftover row would resurface if the
// app were reinstalled under the same catalog id.
func TestPositionStore_DeleteForElementRemovesEveryUsersRow(t *testing.T) {
	db := testdb.SetupTestDB(t)
	prefs := NewPreferencesStore(db)
	require.NoError(t, prefs.EnsureUser("alice"))
	require.NoError(t, prefs.EnsureUser("bob"))
	positions := NewPositionStore(db)

	_, err := positions.SetForUser("alice", []Position{
		{ElementID: "jellyfin", ElementType: "app", W: 1, H: 1},
		{ElementID: "clock", ElementType: "widget", W: 1, H: 1},
	}, 0)
	require.NoError(t, err)
	_, err = positions.SetForUser("bob", []Position{
		{ElementID: "jellyfin", ElementType: "app", W: 1, H: 1},
	}, 0)
	require.NoError(t, err)

	require.NoError(t, positions.DeleteForElement("jellyfin", "app"))

	assert.NotContains(t, storedPositions(t, positions, "alice"), "jellyfin")
	assert.NotContains(t, storedPositions(t, positions, "bob"), "jellyfin")
	assert.Contains(t, storedPositions(t, positions, "alice"), "clock", "an unrelated widget is untouched")
}

// The delete is scoped by element type, so an element that shares an id with
// the uninstalled app but is a different kind survives.
func TestPositionStore_DeleteForElementMatchesType(t *testing.T) {
	db := testdb.SetupTestDB(t)
	prefs := NewPreferencesStore(db)
	require.NoError(t, prefs.EnsureUser("alice"))
	require.NoError(t, prefs.EnsureUser("bob"))
	positions := NewPositionStore(db)

	_, err := positions.SetForUser("alice", []Position{{ElementID: "shared", ElementType: "app", W: 1, H: 1}}, 0)
	require.NoError(t, err)
	_, err = positions.SetForUser("bob", []Position{{ElementID: "shared", ElementType: "launcher", W: 1, H: 1}}, 0)
	require.NoError(t, err)

	require.NoError(t, positions.DeleteForElement("shared", "app"))

	assert.NotContains(t, storedPositions(t, positions, "alice"), "shared")
	assert.Contains(t, storedPositions(t, positions, "bob"), "shared")
}

// Deleting a user removes the layout with them. The cascade is the only thing
// that keeps a deleted account's rows out of the next user's home payload.
func TestPreferencesStore_DeleteUserCascadesToPositions(t *testing.T) {
	db := testdb.SetupTestDB(t)
	prefs := NewPreferencesStore(db)
	positions := NewPositionStore(db)
	require.NoError(t, prefs.EnsureUser("alice"))
	require.NoError(t, prefs.EnsureUser("bob"))
	_, err := positions.SetForUser("alice", []Position{{ElementID: "a", ElementType: "app", W: 1, H: 1}}, 0)
	require.NoError(t, err)
	_, err = positions.SetForUser("bob", []Position{{ElementID: "b", ElementType: "app", W: 1, H: 1}}, 0)
	require.NoError(t, err)

	require.NoError(t, prefs.DeleteUser("alice"))
	hasUsers, err := prefs.HasUsers()
	require.NoError(t, err)
	assert.True(t, hasUsers)
	assert.Empty(t, storedPositions(t, positions, "alice"))
	assert.Contains(t, storedPositions(t, positions, "bob"), "b")

	require.NoError(t, prefs.DeleteUser("bob"))
	hasUsers, err = prefs.HasUsers()
	require.NoError(t, err)
	assert.False(t, hasUsers, "the setup wizard keys off this answer")
}

// The purge runs at startup and then on a ticker. Only rows whose expiry has
// passed are removed.
func TestPurgeExpiredSessionsRemovesOnlyExpiredRows(t *testing.T) {
	db := testdb.SetupTestDB(t)
	sessions := NewSessionStore(db)

	live, err := sessions.Create("1", "alice", RoleMember)
	require.NoError(t, err)
	expired, err := sessions.Create("2", "bob", RoleMember)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE sessions SET expires_at = ? WHERE id = ?",
		formatSessionTime(time.Now().Add(-time.Hour)), expired.ID)
	require.NoError(t, err)

	purgeExpiredSessions(sessions, slog.New(slog.NewTextHandler(io.Discard, nil)))

	got, err := sessions.Get(live.ID)
	require.NoError(t, err)
	assert.NotNil(t, got, "a live session must survive the purge")
	got, err = sessions.Get(expired.ID)
	require.NoError(t, err)
	assert.Nil(t, got)
}

// The source string is the only thing that ties a record to the contract or
// app it satisfies, and both halves have one writer.
func TestParseExternalAppSource(t *testing.T) {
	assert.Equal(t, "app:radarr", ExternalAppSourceForApp("radarr"))
	assert.Equal(t, "contract:inference", ExternalAppSourceForContract("inference"))
	assert.Equal(t, "external/remote-radarr", ExternalSecretScope("remote-radarr"))

	cases := []struct {
		source string
		kind   ExternalAppSourceKind
		ref    string
		ok     bool
	}{
		{"app:radarr", ExternalAppSourceKindApp, "radarr", true},
		{"contract:inference", ExternalAppSourceKindContract, "inference", true},
		{" contract:inference ", ExternalAppSourceKindContract, "inference", true},
		{"", "", "", false},
		{"radarr", "", "", false},
		{"app:", "", "", false},
		{"service:radarr", "", "", false},
	}
	for _, tc := range cases {
		kind, ref, ok := ParseExternalAppSource(tc.source)
		assert.Equal(t, tc.ok, ok, "source %q", tc.source)
		assert.Equal(t, tc.kind, kind, "source %q", tc.source)
		assert.Equal(t, tc.ref, ref, "source %q", tc.source)
	}
}

func TestExternalApp_Value(t *testing.T) {
	app := &ExternalApp{Values: `{"inference":{"model":"gpt-4"},"chat":{"model":"other"}}`}
	assert.Equal(t, "gpt-4", app.Value("inference", "model"))
	assert.Empty(t, app.Value("missing", "model"))
	assert.Empty(t, app.Value("inference", "missing"))

	assert.Empty(t, (&ExternalApp{Values: "not json"}).Value("inference", "model"))
	var nilApp *ExternalApp
	assert.Empty(t, nilApp.Value("inference", "model"))
}

// The remote-provider lookup is how a consumer finds an operator-registered
// provider, and the API keeps one record per source.
func TestExternalAppStore_FindBySource(t *testing.T) {
	db := testdb.SetupTestDB(t)
	apps := NewExternalAppStore(db)
	notified := 0
	var last Change
	apps.SetOnChange(func(ch Change) {
		notified++
		last = ch
	})

	require.NoError(t, apps.Upsert(&ExternalApp{
		ID: "remote-radarr", Kind: string(ExternalAppKindProvider),
		Source: ExternalAppSourceForApp("radarr"), Name: "Radarr", URL: "https://radarr.example.com",
	}))

	got, err := apps.FindBySource(ExternalAppSourceForApp("radarr"))
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "remote-radarr", got.ID)
	assert.Equal(t, 1, notified, "the home payload is re-snapshotted from this callback")
	assert.Equal(t, ChangeUpsert, last.Kind)
	assert.Equal(t, "remote-radarr", last.ID)

	got, err = apps.FindBySource(ExternalAppSourceForApp("sonarr"))
	require.NoError(t, err)
	assert.Nil(t, got, "a missing provider is nil, not an error")

	got, err = apps.FindBySource("")
	require.NoError(t, err)
	assert.Nil(t, got)

	all, err := apps.FindAllBySource(ExternalAppSourceForApp("radarr"))
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func storedPositions(t *testing.T, positions *PositionStore, username string) map[string]Position {
	t.Helper()
	got, _, err := positions.GetForUser(username)
	require.NoError(t, err)
	byID := make(map[string]Position, len(got))
	for _, p := range got {
		byID[p.ElementID] = p
	}
	return byID
}
