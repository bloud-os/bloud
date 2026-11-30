// SPDX-License-Identifier: AGPL-3.0-only

package tuwunel

import "testing"

// TestRegistrationMAC pins the handshake against a value computed independently of
// this package. The convention came from a live Tuwunel 1.9.4: the parts are joined
// by NUL in the order nonce, username, password, admin flag, the flag is the literal
// "admin" or "notadmin", and the digest is HMAC-SHA1 as lowercase hex.
//
// Every one of those is a place the format could silently differ, and a wrong one
// answers "HMAC check failed" with nothing more.
func TestRegistrationMAC(t *testing.T) {
	got := registrationMAC("test-secret", "nonce-1", "bloud-bot", "pw", "notadmin")
	const want = "cb7bd455c8afe4c3f9c2c60a92996eb9e4b229ed"
	if got != want {
		t.Errorf("registrationMAC = %q, want %q", got, want)
	}
}

func TestRegistrationMACSeparatesTheParts(t *testing.T) {
	// Without the separators a username ending in the password's first characters
	// would collide with a different (username, password) pair.
	a := registrationMAC("s", "n", "ab", "cd", "notadmin")
	b := registrationMAC("s", "n", "abc", "d", "notadmin")
	if a == b {
		t.Error("the fields are not delimited, so different credentials can share a MAC")
	}
}
