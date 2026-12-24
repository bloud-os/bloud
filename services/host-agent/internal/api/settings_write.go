// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"

	"github.com/bloud-os/bloud/services/host-agent/internal/engine/orchestrator"
)

// requestConvergence asks for a convergence pass after a settings write.
//
// The request carries nothing. The write is the change, and a pass reads current
// settings, so there is no value to deliver and no step to lose. A handler checks
// its orchestrator before it writes and answers 503 when none is wired: a stored
// row that nothing will apply is not a saved setting.
//
// The idle timer would reach the same pass on its own within
// BLOUD_RECONCILE_INTERVAL. This is not the correctness mechanism. It is the
// reason a save in Settings is not followed by a minute of waiting, and the
// reason `off` stays a supported value for that interval.
func requestConvergence(orch orchestratorCaller) {
	if orch == nil {
		return
	}
	orch.Submit(orchestrator.NewReconcileIntent())
}

// errSettingsUnavailable reports that a settings write cannot run right now:
// the orchestrator or the settings store is not wired. A handler answers it
// with 503, and an MCP tool returns it as the tool error.
var errSettingsUnavailable = errors.New("settings cannot be applied right now")

// errSettingStoreFailed wraps a settings row write that the store refused.
// The wrapped error keeps the store's own text for the log; the caller answers
// with its own generic message, because the store's error is not the caller's
// to echo.
var errSettingStoreFailed = errors.New("could not store the setting")

// respondSettingsWriteError maps a settings write error to the HTTP answer:
// unavailable is 503, a store failure is 500 with the caller's message, and a
// validation error is 400 with its own text.
func respondSettingsWriteError(w http.ResponseWriter, err error, storeFailure string) {
	switch {
	case errors.Is(err, errSettingsUnavailable):
		respondErrorCode(w, http.StatusServiceUnavailable, "settings_unavailable", err.Error())
	case errors.Is(err, errSettingStoreFailed):
		respondErrorCode(w, http.StatusInternalServerError, "settings_store_failed", storeFailure)
	default:
		respondErrorCode(w, http.StatusBadRequest, "settings_invalid", err.Error())
	}
}
