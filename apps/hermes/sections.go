// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"github.com/bloud-os/bloud/pkg/configurator"
)

// managedSections names what one pass wired, so the log line can say it.
type managedSections struct {
	sso       bool
	inference bool
	stt       bool
	tts       bool
	matrixBot string
}

// applyManagedSections writes every section Bloud owns into the operator's
// document. Each one strips when its provider is gone, so the whole sequence has to
// run on every pass, which is what invariant 2 asks of a configurator.
func (c *Configurator) applyManagedSections(doc map[string]any, state *configurator.AppState) (managedSections, error) {
	var out managedSections
	out.sso = state != nil && state.SSOEnabled && state.OIDC != nil
	if out.sso {
		applyOIDC(doc, state.OIDC, state.AppExternalURL(appName))
	} else {
		stripOIDC(doc)
	}

	binding, hasInference := inferenceBinding(state)
	out.inference = hasInference
	if hasInference {
		applyInference(doc, binding)
		c.publishAgentModelName(binding.DefaultModel)
	} else {
		stripInference(doc)
	}

	// The two ends of a voice conversation. Each strips when its capability row is
	// cleared, so an agent whose operator stopped declaring an audio endpoint goes
	// back to Hermes' own default rather than dialing an address that is gone.
	stt, hasSTT := transcriptionService(state)
	out.stt = hasSTT
	if hasSTT {
		applyAudio(doc, sttSection, stt)
	} else {
		stripAudio(doc, sttSection)
	}

	speech, hasTTS := speechService(state)
	out.tts = hasTTS
	if hasTTS {
		applyAudio(doc, ttsSection, speech)
	} else {
		stripAudio(doc, ttsSection)
	}

	applyMCPServers(doc, state)
	pruneRetiredMCPServers(doc, state)
	applyApprovalRules(doc, len(mcpServerNames(state)) > 0)
	// After applyMCPServers: the pin is written only when a namespace survives
	// this pass, so the two managed sections cannot disagree about what the
	// agent actually has.
	applyToolSearch(doc, state)
	applyEnvironmentHint(doc, state)
	applyMemoryProvider(doc, state)

	matrixBot, err := wireMatrixBot(doc, state)
	out.matrixBot = matrixBot
	if err != nil {
		return out, err
	}
	return out, nil
}
