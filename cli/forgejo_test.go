// SPDX-License-Identifier: AGPL-3.0-only

package main

import "testing"

func TestRemoteHostNamesTheHostOfEveryRemoteForm(t *testing.T) {
	// The host keys the credential lookup, so a value that keeps `git@` finds
	// nothing and collect cannot read a pull request body.
	cases := map[string]string{
		"ssh://git@forge.example.com/acme/bloud.git": "forge.example.com",
		"git@forge.example.com:acme/bloud.git":       "forge.example.com",
		"https://forge.example.com/acme/bloud.git":   "forge.example.com",
		"https://github.com/bloud-os/bloud.git":      "github.com",
	}
	for raw, want := range cases {
		if got := remoteHost(raw); got != want {
			t.Errorf("remoteHost(%q) = %q, want %q", raw, got, want)
		}
	}
}
