// SPDX-License-Identifier: AGPL-3.0-only

package endpoints

import (
	"testing"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSecrets stands in for the secrets manager. It is a map, not a mock of the
// whole Manager, because the pool only ever touches one key in one scope.
type fakeSecrets struct {
	values map[string]string
}

func newFakeSecrets() *fakeSecrets {
	return &fakeSecrets{values: map[string]string{}}
}

func (f *fakeSecrets) scope(scope, key string) string { return scope + "|" + key }

func (f *fakeSecrets) GetAppSecret(scope, key string) string {
	return f.values[f.scope(scope, key)]
}

func (f *fakeSecrets) SetAppSecret(scope, key, value string) error {
	f.values[f.scope(scope, key)] = value
	return nil
}

func newReader(t *testing.T) (*Reader, *fakeSecrets) {
	t.Helper()
	db := testdb.SetupTestDB(t)
	secrets := newFakeSecrets()
	return New(store.NewSettingsStore(db), store.NewExternalAppStore(db), secrets), secrets
}

func TestSaveAndPoolRoundTrip(t *testing.T) {
	r, _ := newReader(t)

	require.NoError(t, r.Save(Endpoint{
		ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1",
		Models: []string{"gpt-4o", "text-embedding-3-small"},
	}))

	pool, err := r.Pool()
	require.NoError(t, err)
	require.Len(t, pool, 1)
	assert.Equal(t, "OpenAI", pool[0].Name)
	assert.Equal(t, "https://api.openai.com/v1", pool[0].BaseURL)
	assert.Equal(t, []string{"gpt-4o", "text-embedding-3-small"}, pool[0].Models)
}

func TestPoolIgnoresOtherExternalRecords(t *testing.T) {
	r, _ := newReader(t)
	db := testdb.SetupTestDB(t)

	// A launcher and a remote catalog app share the table. Neither is an endpoint.
	require.NoError(t, store.NewExternalAppStore(db).Upsert(&store.ExternalApp{
		ID: "launcher", Kind: string(store.ExternalAppKindLauncher), Name: "Link", URL: "https://link.example.com",
	}))
	require.NoError(t, store.NewExternalAppStore(db).Upsert(&store.ExternalApp{
		ID: "remote-ollama", Kind: string(store.ExternalAppKindProvider),
		Source: store.ExternalAppSourceForApp("ollama"), Name: "Ollama", URL: "http://ollama.lan:11434",
	}))

	pool, err := r.Pool()
	require.NoError(t, err)
	assert.Empty(t, pool)
}

func TestAPIKeyIsStoredPerEndpoint(t *testing.T) {
	r, secrets := newReader(t)

	require.NoError(t, r.Save(Endpoint{ID: "ep1", Name: "One", BaseURL: "https://one.example.com/v1"}))
	require.NoError(t, r.SaveAPIKey("ep1", "sk-secret"))

	assert.Equal(t, "sk-secret", r.APIKey("ep1"))
	assert.Equal(t, "sk-secret", secrets.values[store.ExternalSecretScope("ep1")+"|"+SecretAPIKey])

	require.NoError(t, r.SaveAPIKey("ep1", ""))
	assert.Equal(t, "", r.APIKey("ep1"))
}

func TestSetSelectionLeavesOtherCapabilitiesAlone(t *testing.T) {
	r, _ := newReader(t)

	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1", Model: "gpt-4o"}))
	require.NoError(t, r.SetSelection(ContractEmbeddings, Selection{EndpointID: "ep2", Model: "embed-1"}))

	assert.Equal(t, Selection{EndpointID: "ep1", Model: "gpt-4o"}, r.Selection(ContractInference))
	assert.Equal(t, Selection{EndpointID: "ep2", Model: "embed-1"}, r.Selection(ContractEmbeddings))
	assert.Equal(t, Selection{}, r.Selection(ContractSpeech))
}

func TestResolveNeedsBothAnEndpointAndAModelSource(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "ep1", Name: "One", BaseURL: "https://one.example.com/v1", Models: []string{"m1"}}))

	// No selection at all.
	_, sel, ok := r.Resolve(ContractTranscription)
	assert.False(t, ok)
	assert.Equal(t, Selection{}, sel)

	require.NoError(t, r.SetSelection(ContractTranscription, Selection{EndpointID: "ep1", Model: "whisper"}))
	e, sel, ok := r.Resolve(ContractTranscription)
	require.True(t, ok)
	assert.Equal(t, "https://one.example.com/v1", e.BaseURL)
	assert.Equal(t, "whisper", sel.Model)

	// A selection that names a gone endpoint is not configured.
	require.NoError(t, r.SetSelection(ContractTranscription, Selection{EndpointID: "gone", Model: "whisper"}))
	_, _, ok = r.Resolve(ContractTranscription)
	assert.False(t, ok)
}

func TestRemoveClearsEveryCapabilityThatPointedAtIt(t *testing.T) {
	r, secrets := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "ep1", Name: "One", BaseURL: "https://one.example.com/v1"}))
	require.NoError(t, r.SaveAPIKey("ep1", "sk-secret"))
	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1", Model: "gpt-4o"}))
	require.NoError(t, r.SetSelection(ContractSpeech, Selection{EndpointID: "ep1", Model: "tts-1"}))
	require.NoError(t, r.SetSelection(ContractEmbeddings, Selection{EndpointID: "other"}))

	require.NoError(t, r.Remove("ep1"))

	pool, err := r.Pool()
	require.NoError(t, err)
	assert.Empty(t, pool)
	assert.Equal(t, Selection{}, r.Selection(ContractInference), "a capability must not name a removed endpoint")
	assert.Equal(t, Selection{}, r.Selection(ContractSpeech))
	assert.Equal(t, Selection{EndpointID: "other"}, r.Selection(ContractEmbeddings), "an untouched capability is untouched")
	assert.Equal(t, "", secrets.values[store.ExternalSecretScope("ep1")+"|"+SecretAPIKey])
}

// A settings row that does not parse reads as empty rather than as an error, so
// one corrupt row cannot make every AI consumer resolve as unconfigured and
// strand the dashboard.
func TestSelectionsUnreadableRowReadsAsEmpty(t *testing.T) {
	db := testdb.SetupTestDB(t)
	settings := store.NewSettingsStore(db)
	require.NoError(t, settings.Set(SettingCapabilities, "{not json"))

	r := New(settings, store.NewExternalAppStore(db), newFakeSecrets())
	sels, err := r.Selections()
	require.NoError(t, err)
	assert.Empty(t, sels)
}

// An endpoint with no address is a row the operator cleared, and a consumer
// dialing "" is worse than a consumer with no binding.
func TestResolveRejectsAnEndpointWithNoAddress(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "ep1", Name: "One"}))
	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1"}))

	_, _, ok := r.Resolve(ContractInference)
	assert.False(t, ok)
}

func TestWriteSelectionsDropsUnknownContracts(t *testing.T) {
	r, _ := newReader(t)

	require.NoError(t, r.writeSelections(map[string]Selection{"nonsense": {EndpointID: "x"}}))
	sels, err := r.Selections()
	require.NoError(t, err)
	assert.NotContains(t, sels, "nonsense")
}

func TestEndpointParsedUsesTheSharedURLRule(t *testing.T) {
	ep := Endpoint{BaseURL: "HTTPS://Example.COM:443//v1//"}
	parsed, err := ep.Parsed()
	require.NoError(t, err)
	assert.Equal(t, "https", parsed.Scheme)
	assert.Equal(t, "example.com", parsed.Host)
	assert.Equal(t, 443, parsed.Port)
	assert.Equal(t, "/v1", parsed.Path)
	assert.Equal(t, "https://example.com:443/v1", parsed.String())

	if _, err := (Endpoint{BaseURL: "ftp://example.com/v1"}).Parsed(); err == nil {
		t.Fatal("an endpoint with a bad scheme must not parse")
	}
}

func TestResolvedRecordsProjectsOnlyConfiguredCapabilities(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{
		ID: "ep1", Name: "One", BaseURL: "https://one.example.com/v1",
		Models: []string{"m1", "m2"},
	}))
	require.NoError(t, r.Save(Endpoint{ID: "ep2", Name: "Two", BaseURL: "https://two.example.com/v1"}))
	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1", Model: "m2"}))
	require.NoError(t, r.SetSelection(ContractTranscription, Selection{EndpointID: "ep2"}))

	records := r.ResolvedRecords()
	require.Len(t, records, 2, "only capabilities with a configured endpoint project")

	byContract := map[string]*store.ExternalApp{}
	for _, rec := range records {
		kind, contract, ok := store.ParseExternalAppSource(rec.Source)
		require.True(t, ok)
		assert.Equal(t, store.ExternalAppSourceKindContract, kind)
		byContract[contract] = rec
	}

	chat := byContract[ContractInference]
	require.NotNil(t, chat)
	assert.Equal(t, "ep1", chat.ID)
	assert.Equal(t, "One", chat.Name)
	assert.Equal(t, "https://one.example.com/v1", chat.URL)
	assert.Equal(t, "m2", chat.Value(ContractInference, "model"))

	transcription := byContract[ContractTranscription]
	require.NotNil(t, transcription)
	assert.Equal(t, "ep2", transcription.ID)
	assert.Equal(t, "", transcription.Value(ContractTranscription, "model"))
	assert.NotContains(t, byContract, ContractEmbeddings)
}

func TestResolveInferenceNeedsAnEndpointAndAModelSource(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "ep1", Name: "One", BaseURL: "https://one.example.com/v1"}))

	_, _, ok := r.ResolveInference()
	assert.False(t, ok, "nothing selected")

	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1"}))
	_, _, ok = r.ResolveInference()
	assert.False(t, ok, "endpoint has neither a selected model nor a discovered model list")

	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1", Model: "gpt-4o"}))
	_, sel, ok := r.ResolveInference()
	require.True(t, ok)
	assert.Equal(t, "gpt-4o", sel.Model)

	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1"}))
	require.NoError(t, r.Save(Endpoint{ID: "ep1", Name: "One", BaseURL: "https://one.example.com/v1", Models: []string{"m1"}}))
	_, _, ok = r.ResolveInference()
	assert.True(t, ok, "a discovered model list is a model source")

	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "gone", Model: "gpt-4o"}))
	_, _, ok = r.ResolveInference()
	assert.False(t, ok, "the endpoint must exist in the pool")
}

func TestResolvedRecordsOmitsInferenceWithoutAModelSource(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "ep1", Name: "One", BaseURL: "https://one.example.com/v1"}))
	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "ep1"}))

	assert.Empty(t, r.ResolvedRecords())
}

func TestResolveInferenceRejectsAnUnparseableEndpoint(t *testing.T) {
	r, _ := newReader(t)
	require.NoError(t, r.Save(Endpoint{ID: "bad", Name: "Bad", BaseURL: "ftp://example.com/v1"}))
	require.NoError(t, r.SetSelection(ContractInference, Selection{EndpointID: "bad", Model: "m"}))

	_, _, ok := r.ResolveInference()
	assert.False(t, ok)
}
