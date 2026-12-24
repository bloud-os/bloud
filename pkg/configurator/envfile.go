// SPDX-License-Identifier: AGPL-3.0-only

package configurator

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/managedfile"
)

// NoCredentialKey is the non-empty placeholder an OpenAI-compatible client
// receives when the operator's endpoint needs no credential.
const NoCredentialKey = "placeholder"

// OrPlaceholder returns key, or NoCredentialKey when key is blank.
func OrPlaceholder(key string) string {
	if strings.TrimSpace(key) == "" {
		return NoCredentialKey
	}
	return key
}

// ReadEnvValue returns the value of key from a generated env file, without
// surrounding quotes. It returns "" when the key is absent.
func ReadEnvValue(content []byte, key string) string {
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(name) != key {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"'`)
	}
	return ""
}

// EnvDigest fingerprints generated env parts, separated by NUL, with a
// trailing newline. One node stamps the digest it created its container from.
func EnvDigest(parts ...string) string {
	h := sha256.New()
	for i, part := range parts {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil)) + "\n"
}

// UpdateEnvStamp compares digest with the stamp node last recorded in dir.
// It writes the new digest when they differ and reports whether it did.
func UpdateEnvStamp(dir, node, digest string) (bool, error) {
	path := filepath.Join(dir, node+".env-stamp")
	if previous, err := os.ReadFile(path); err == nil && string(previous) == digest {
		return false, nil
	}
	if _, err := managedfile.Write(path, []byte(digest), managedfile.ModeHostOnly); err != nil {
		return false, err
	}
	return true, nil
}
