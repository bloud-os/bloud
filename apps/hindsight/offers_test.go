// SPDX-License-Identifier: AGPL-3.0-only

package hindsight

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMemoryOfferPublishesARevealableBearer binds the machine credential to the
// human surface.
//
// `memory` alone is enough for a harness Bloud wires: the orchestrator hands the
// bearer to the consumer and nobody reads it. A client that runs outside Bloud,
// such as pi with the hindsight plugin, cannot be wired at all, so the operator
// copies the address and the key once. That path exists only if the offer
// declares it, and the loader rejects a block naming a secret the offer does not
// publish, so this test is what stops the two from drifting.
func TestMemoryOfferPublishesARevealableBearer(t *testing.T) {
	meta := loadMetadata(t)
	offer := meta.Provides.Memory

	require.Contains(t, offer.Secrets, httpTokenKey,
		"the revealable credential is the same bearer the contract hands a harness")

	access := offer.ClientAccess
	require.NotNil(t, access, "the memory offer must declare client access for an outside client")

	assert.Equal(t, httpTokenKey, access.Secret,
		"the reveal surface must name the memory bearer, not the Control Plane key")
	assert.Equal(t, "once", access.Reveal,
		"one shared key for every bank is revealed once and rotated, not left readable")
	assert.Equal(t, "bloud", access.Rotate,
		"a leaked bearer has to be replaceable from Bloud")
	assert.Equal(t, "url-and-key", access.Snippet,
		"a memory client needs an origin and a key: it composes its own /v1 paths")
	assert.NotEmpty(t, access.Label)
}

// TestMemoryRevealSaysWhatItOpens keeps the disclosure sentence honest.
//
// The built-in tenant extension validates one key and answers every request from
// the public schema, so this credential reaches every bank on the instance. The
// sentence the operator reads before copying it must say so: a reveal surface
// that shows a secret without naming its reach is a surface that trains people
// to click through the warning.
func TestMemoryRevealSaysWhatItOpens(t *testing.T) {
	meta := loadMetadata(t)
	require.NotNil(t, meta.Provides.Memory.ClientAccess)

	reaches := strings.ToLower(meta.Provides.Memory.ClientAccess.Reaches)
	assert.Contains(t, reaches, "bank",
		"the disclosure must name what the key reaches: the memory banks")
	assert.Contains(t, reaches, "every",
		"the key is instance-wide, so the disclosure must not imply a single bank")
}

// TestTheTwoCredentialsAreNotTheSameSecret keeps the audiences apart.
//
// The memory bearer is for a machine and the Control Plane key is for a person.
// Handing either one out under the other's name would give away more than the
// label promised, and the surface lists them side by side.
func TestTheTwoCredentialsAreNotTheSameSecret(t *testing.T) {
	meta := loadMetadata(t)
	require.NotNil(t, meta.Provides.Memory.ClientAccess)
	require.NotNil(t, meta.Provides.ClientPassword.ClientAccess)

	assert.NotEqual(t, meta.Provides.Memory.ClientAccess.Secret,
		meta.Provides.ClientPassword.ClientAccess.Secret,
		"the memory API and the web UI sign in with different credentials")
}
