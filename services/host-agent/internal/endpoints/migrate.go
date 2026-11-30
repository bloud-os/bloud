// SPDX-License-Identifier: AGPL-3.0-only

package endpoints

import (
	"log/slog"
	"strings"

	"github.com/bloud-os/bloud/services/host-agent/internal/inference"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The source and value names each capability used before the pool existed, when
// one contract owned its own record. They are here so the fold has exactly one
// place that names them; nothing reads them once every install has migrated.
// The inference record's own value keys come from the inference package, because
// that package wrote them.
const (
	legacyContractInference     = inference.ContractName
	legacyContractTranscription = "transcription"
	legacyContractEmbeddings    = "embeddings"

	legacyValueModel = "model"
)

// Migrate folds the pre-pool shapes into the pool and returns what it did, for
// the log line. It runs at startup, before the first convergence pass, so no
// consumer ever resolves half a migration, and a second run reports no changes.
//
// Three shapes arrive: inference upstreams, which carried an enabled flag and a
// model list; the transcription and embeddings records, one each, each holding
// its own model; and the instance default model, which named a choice among
// upstreams and so belongs to the chat capability, not to any endpoint.
//
// Each record is rewritten in place under its own id, so a stored token keeps
// working and a capability that already pointed at that id needs no edit.
func Migrate(reader *Reader, logger *slog.Logger) (string, bool, error) {
	if reader == nil || reader.external == nil {
		return "", false, error(nil)
	}

	moved, err := migrateInference(reader)
	if err != nil {
		return "", false, err
	}
	legacy, err := migrateContractRecords(reader)
	if err != nil {
		return "", false, err
	}
	moved = append(moved, legacy...)

	if len(moved) == 0 {
		return "", false, nil
	}
	if logger != nil {
		logger.Info("AI settings migrated to the endpoint pool", "changes", strings.Join(moved, ", "))
	}
	return strings.Join(moved, "; "), true, nil
}

// migrateInference retags every inference upstream and points the chat capability
// at the one the install had marked active.
func migrateInference(reader *Reader) ([]string, error) {
	upstreams, err := reader.external.FindAllBySource(store.ExternalAppSourceForContract(legacyContractInference))
	if err != nil {
		return nil, err
	}

	moved := []string{}
	chatEndpoint := ""
	for _, rec := range upstreams {
		if err := reader.retagAsEndpoint(rec, legacyContractInference); err != nil {
			return nil, err
		}
		moved = append(moved, "inference upstream "+rec.Name)
		if rec.Value(legacyContractInference, inference.ValueEnabled) == "true" {
			chatEndpoint = rec.ID
		}
	}
	if chatEndpoint == "" && len(upstreams) == 1 {
		// One upstream and no flag is what an install that never touched the
		// "active" control looks like. There is only one thing it could mean.
		chatEndpoint = upstreams[0].ID
	}
	if chatEndpoint == "" || reader.settings == nil {
		return moved, nil
	}

	chatModel, _ := reader.settings.Get(inference.SettingDefaultModel)
	sel := Selection{EndpointID: chatEndpoint, Model: strings.TrimSpace(chatModel)}
	if err := reader.SetSelection(ContractInference, sel); err != nil {
		return nil, err
	}
	if err := reader.settings.Set(inference.SettingDefaultModel, ""); err != nil {
		return nil, err
	}
	return moved, nil
}

// migrateContractRecords retags the one-record-per-contract shapes and points
// each capability at the record that used to own it.
func migrateContractRecords(reader *Reader) ([]string, error) {
	moved := []string{}
	for _, legacy := range []struct{ contract, capability string }{
		{legacyContractTranscription, ContractTranscription},
		{legacyContractEmbeddings, ContractEmbeddings},
	} {
		records, err := reader.external.FindAllBySource(store.ExternalAppSourceForContract(legacy.contract))
		if err != nil {
			return nil, err
		}
		for _, rec := range records {
			model := strings.TrimSpace(rec.Value(legacy.contract, legacyValueModel))
			if err := reader.retagAsEndpoint(rec, legacy.contract); err != nil {
				return nil, err
			}
			if err := reader.SetSelection(legacy.capability, Selection{EndpointID: rec.ID, Model: model}); err != nil {
				return nil, err
			}
			moved = append(moved, legacy.contract+" endpoint "+rec.Name)
		}
	}
	return moved, nil
}

// retagAsEndpoint rewrites one legacy record as a pool endpoint under the same id,
// and moves its token from the contract-named key to the endpoint-named one.
func (r *Reader) retagAsEndpoint(rec *store.ExternalApp, contract string) error {
	models := splitModels(rec.Value(contract, inference.ValueModels))
	if err := r.Save(Endpoint{ID: rec.ID, Name: rec.Name, BaseURL: rec.URL, Models: models}); err != nil {
		return err
	}
	if r.secrets == nil {
		return nil
	}
	if stored := r.secrets.GetAppSecret(store.ExternalSecretScope(rec.ID), SecretAPIKey); stored != "" {
		return nil
	}
	old := r.secrets.GetAppSecret(store.ExternalSecretScope(rec.ID), contract)
	if old == "" {
		return nil
	}
	if err := r.secrets.SetAppSecret(store.ExternalSecretScope(rec.ID), SecretAPIKey, old); err != nil {
		return err
	}
	return r.secrets.SetAppSecret(store.ExternalSecretScope(rec.ID), contract, "")
}
