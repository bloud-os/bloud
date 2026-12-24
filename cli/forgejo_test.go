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

func TestDefaultPRBodyReadsTheOriginRemoteOnce(t *testing.T) {
	calls := 0
	run := func(name string, args ...string) (string, error) {
		calls++
		return "https://github.com/bloud-os/bloud.git", nil
	}
	reader, err := defaultPRBody(run, t.TempDir())
	if err != nil || reader == nil {
		t.Fatalf("defaultPRBody() = (%v, %v), want a reader", reader, err)
	}
	if calls != 1 {
		t.Errorf("defaultPRBody ran git %d time(s), want 1", calls)
	}
}
