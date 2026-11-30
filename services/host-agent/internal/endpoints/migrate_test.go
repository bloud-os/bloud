// SPDX-License-Identifier: AGPL-3.0-only

package endpoints

import (
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// legacyRecord builds the record shape each capability stored before the pool:
// the contract name in the source, and its own facts under that same namespace.
func legacyRecord(id, contract, name, url, values string) *store.ExternalApp {
	return &store.ExternalApp{
		ID:     id,
		Kind:   string(store.ExternalAppKindProvider),
		Source: store.ExternalAppSourceForContract(contract),
		Name:   name,
		URL:    url,
		Values: values,
	}
}

func TestMigrateFoldsInferenceUpstreamsIntoThePool(t *testing.T) {
	db := testdb.SetupTestDB(t)
	external := store.NewExternalAppStore(db)
	settings := store.NewSettingsStore(db)
	secrets := newFakeSecrets()
	r := New(settings, external, secrets)

	require.NoError(t, external.Upsert(legacyRecord("up-a", "inference", "OpenAI", "https://api.openai.com/v1",
		`{"inference":{"models":"gpt-4o\ngpt-4o-mini","enabled":"true"}}`)))
	require.NoError(t, external.Upsert(legacyRecord("up-b", "inference", "Ollama", "http://ollama.lan:11434/v1", `{}`)))
	require.NoError(t, settings.Set(inference.SettingDefaultModel, "gpt-4o"))
	require.NoError(t, secrets.SetAppSecret(store.ExternalSecretScope("up-a"), "inference", "sk-old"))

	summary, changed, err := Migrate(r, nil)
	require.NoError(t, err)
	require.True(t, changed, "summary: %q", summary)

	pool, err := r.Pool()
	require.NoError(t, err)
	require.Len(t, pool, 2, "both upstreams become endpoints")
	assert.Equal(t, []string{"gpt-4o", "gpt-4o-mini"}, pool[0].Models)

	// The enabled upstream plus the instance default model become the chat pick.
	assert.Equal(t, Selection{EndpointID: "up-a", Model: "gpt-4o"}, r.Selection(ContractInference))

	// The id is unchanged, so the token moves key, not scope.
	assert.Equal(t, "sk-old", r.APIKey("up-a"))
	assert.Equal(t, "", secrets.values[store.ExternalSecretScope("up-a")+"|inference"])

	// The retired keys read as empty, so a rolled-back build cannot resurrect them.
	defaultModel, err := settings.Get(inference.SettingDefaultModel)
	require.NoError(t, err)
	assert.Equal(t, "", defaultModel)

	// A second run finds nothing left to do.
	_, changed, err = Migrate(r, nil)
	require.NoError(t, err)
	assert.False(t, changed, "migration is idempotent")
}

// One upstream and no enabled flag is what an install that never touched the
// active control looks like, and there is only one thing it could mean.
func TestMigrateSingleUnflaggedUpstreamBecomesTheChatPick(t *testing.T) {
	db := testdb.SetupTestDB(t)
	external := store.NewExternalAppStore(db)
	r := New(store.NewSettingsStore(db), external, newFakeSecrets())

	require.NoError(t, external.Upsert(legacyRecord("only", "inference", "Ollama", "http://ollama.lan:11434/v1", `{}`)))

	_, changed, err := Migrate(r, nil)
	require.NoError(t, err)
	require.True(t, changed)
	assert.Equal(t, Selection{EndpointID: "only"}, r.Selection(ContractInference))
}

func TestMigrateFoldsTranscriptionAndEmbeddingsRecords(t *testing.T) {
	db := testdb.SetupTestDB(t)
	external := store.NewExternalAppStore(db)
	secrets := newFakeSecrets()
	r := New(store.NewSettingsStore(db), external, secrets)

	require.NoError(t, external.Upsert(legacyRecord("stt", "transcription", "Local whisper", "http://stt.lan:8000/v1",
		`{"transcription":{"model":"whisper-large"}}`)))
	require.NoError(t, external.Upsert(legacyRecord("embed", "embeddings", "OpenAI", "https://api.openai.com/v1",
		`{"embeddings":{"model":"embed-3"}}`)))
	require.NoError(t, secrets.SetAppSecret(store.ExternalSecretScope("stt"), "transcription", "stt-key"))

	_, changed, err := Migrate(r, nil)
	require.NoError(t, err)
	require.True(t, changed)

	assert.Equal(t, Selection{EndpointID: "stt", Model: "whisper-large"}, r.Selection(ContractTranscription))
	assert.Equal(t, Selection{EndpointID: "embed", Model: "embed-3"}, r.Selection(ContractEmbeddings))
	assert.Equal(t, "stt-key", r.APIKey("stt"))

	pool, err := r.Pool()
	require.NoError(t, err)
	assert.Len(t, pool, 2, "both records join the pool rather than being copied")

	// The old per-contract reads find nothing, so nothing can resolve half-migrated.
	stale, err := external.FindAllBySource(store.ExternalAppSourceForContract("transcription"))
	require.NoError(t, err)
	assert.Empty(t, stale)
}

// An install that never configured any AI surface has nothing to migrate, and a
// no-op must not write a selections row that claims otherwise.
func TestMigrateWithNothingToMigrate(t *testing.T) {
	db := testdb.SetupTestDB(t)
	r := New(store.NewSettingsStore(db), store.NewExternalAppStore(db), newFakeSecrets())

	_, changed, err := Migrate(r, nil)
	require.NoError(t, err)
	assert.False(t, changed)

	raw, err := r.settings.Get(SettingCapabilities)
	require.NoError(t, err)
	assert.Equal(t, "", raw)
}
