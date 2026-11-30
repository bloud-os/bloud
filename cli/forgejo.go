// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// This file reads pull-request bodies from a self-hosted Forgejo. `gh` reads
// only GitHub, so a fork that keeps its pull requests on Forgejo needs this
// path to fetch a body. GitHub is the primary case and it goes through `gh`.
// See docs/operations/releases.md.

// remoteHost reads the host of an origin remote URL, in the https form, the
// ssh:// form, or the scp-like form git accepts. Two of them name the user
// before the host, and an ssh:// URL carries it after the scheme.
func remoteHost(raw string) string {
	path := strings.TrimSpace(raw)
	if i := strings.Index(path, "://"); i >= 0 {
		path = path[i+3:]
	}
	if i := strings.Index(path, "@"); i >= 0 {
		path = path[i+1:]
	}
	if i := strings.IndexAny(path, "/:"); i >= 0 {
		path = path[:i]
	}
	return path
}

// forgejoCreds returns the user and secret for a forge host. An empty user
// means the secret is an API token, which the Forgejo API takes in place of
// basic auth. BLOUD_FORGE_TOKEN wins so a headless run needs no keychain; the
// git credential store is what a developer machine already has.
func forgejoCreds(host string) (string, string, error) {
	if tok := strings.TrimSpace(os.Getenv("BLOUD_FORGE_TOKEN")); tok != "" {
		return "", tok, nil
	}
	cmd := exec.Command("git", "credential", "fill")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=" + host + "\n\n")
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("no credential for %s: set BLOUD_FORGE_TOKEN or store one with git", host)
	}
	var user, secret string
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "username":
			user = value
		case "password":
			secret = value
		}
	}
	if secret == "" {
		return "", "", fmt.Errorf("no credential for %s: set BLOUD_FORGE_TOKEN or store one with git", host)
	}
	return user, secret, nil
}

// forgejoPRBody reads one pull request body over the Forgejo API. The
// credential is read at call time, so a run that reads nothing asks for
// nothing.
func forgejoPRBody(baseURL, repo string, creds func(string) (string, string, error), host string) prBodyReader {
	return func(n int) (string, error) {
		user, secret, err := creds(host)
		if err != nil {
			return "", err
		}
		url := fmt.Sprintf("%s/api/v1/repos/%s/pulls/%d", baseURL, repo, n)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		if user == "" {
			req.Header.Set("Authorization", "token "+secret)
		} else {
			req.SetBasicAuth(user, secret)
		}
		client := &http.Client{Timeout: 30 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("%s returned %s for PR #%d", url, resp.Status, n)
		}
		var payload struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return "", fmt.Errorf("read the %s response for PR #%d: %w", baseURL, n, err)
		}
		return payload.Body, nil
	}
}

// defaultPRBody picks the reader for the forge the origin remote names, so
// `collect` reads the pull requests where they are.
func defaultPRBody(run changelogCmd, root string) (prBodyReader, error) {
	repo, err := repoSlug(run, root)
	if err != nil {
		return nil, err
	}
	url, err := run("git", "-C", root, "remote", "get-url", "origin")
	if err != nil {
		return nil, err
	}
	host := remoteHost(url)
	if host == "github.com" {
		return ghPRBody(run, repo), nil
	}
	scheme := "https"
	return forgejoPRBody(scheme+"://"+host, repo, forgejoCreds, host), nil
}
