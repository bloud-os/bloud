// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/bloud-os/bloud/pkg/managedfile"
)

// The Matrix gateway Hermes ships reads its credentials from the platform block,
// not from the `matrix:` section. That section's bridge table carries only the
// behavioural keys, so a homeserver URL written there is never read. See
// INTEGRATION.md.
const (
	platformsKey      = "platforms"
	matrixPlatformKey = "matrix"
	// matrixSectionKey is Hermes' top-level behavioural section. It shares the
	// platform block's spelling and nothing else.
	matrixSectionKey = "matrix"
)

// matrixBotBinding returns the bot Hermes should speak as.
//
// One, not many: a gateway with two homeserver credentials has no defined
// meaning, so the multi case is resolved here rather than pushed onto the
// config. A binding with an empty allowlist is rejected here rather than passed
// through, because Hermes reads an absent `allowed_users` as open access and an
// authorized sender holds the agent's full tool access.
func matrixBotBinding(state *configurator.AppState) (bindings.MatrixBotBinding, bool) {
	if state == nil {
		return bindings.MatrixBotBinding{}, false
	}
	for _, b := range state.Integrations.MatrixBots {
		if matrixHomeserverURL(b) == "" || b.AccessToken == "" || len(splitUserList(b.AllowedUsers)) == 0 {
			continue
		}
		return b, true
	}
	return bindings.MatrixBotBinding{}, false
}

// wireMatrixBot points the gateway at the bot the homeserver published, or removes
// what an earlier pass wrote when the app is gone. It returns the bot it wired, or
// "" when it unwired one, so the caller's log line can name it.
//
// The claim file is what makes removal safe. Bloud may only delete a platform block
// it can prove it wrote, because an operator who configured the gateway by hand owns
// a block that looks identical to one Bloud authored.
func wireMatrixBot(doc map[string]any, state *configurator.AppState) (string, error) {
	claim, err := readMatrixBotClaim(state)
	if err != nil {
		return "", err
	}
	bot, ok := matrixBotBinding(state)
	if !ok {
		if claim.owns(doc) {
			stripMatrixBot(doc)
			return "", clearMatrixBotClaim(state)
		}
		return "", nil
	}
	applyMatrixBot(doc, bot)
	return bot.Bot, writeMatrixBotClaim(state, matrixBotClaim{
		Homeserver: botHomeserverOf(doc),
		Bot:        bot.Bot,
	})
}

// matrixBotClaim records the gateway Bloud authored. An empty Homeserver means
// Bloud wrote nothing, so it may delete nothing.
//
// The homeserver URL is the identity of the write. A token rotates and a bot id can
// be renamed, but the block Bloud authored points at the address Bloud published.
type matrixBotClaim struct {
	Homeserver string `json:"homeserver"`
	Bot        string `json:"bot"`
}

// owns reports whether the live platform block is the one Bloud wrote.
func (c matrixBotClaim) owns(doc map[string]any) bool {
	return c.Homeserver != "" && c.Homeserver == botHomeserverOf(doc)
}

// botHomeserverOf reads the address the live block points at, or "" when the block
// is absent or shaped by something other than a mapping.
func botHomeserverOf(doc map[string]any) string {
	platforms, ok := doc[platformsKey].(map[string]any)
	if !ok {
		return ""
	}
	matrix, ok := platforms[matrixPlatformKey].(map[string]any)
	if !ok {
		return ""
	}
	homeserver, _ := matrix["homeserver"].(string)
	return homeserver
}

func matrixBotClaimPath(state *configurator.AppState) string {
	if state == nil || state.DataPath == "" {
		return ""
	}
	return filepath.Join(state.DataPath, "state", "matrix-bot.json")
}

func readMatrixBotClaim(state *configurator.AppState) (matrixBotClaim, error) {
	path := matrixBotClaimPath(state)
	if path == "" {
		return matrixBotClaim{}, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return matrixBotClaim{}, nil
	}
	if err != nil {
		return matrixBotClaim{}, fmt.Errorf("reading the matrix bot claim: %w", err)
	}
	var claim matrixBotClaim
	if err := json.Unmarshal(raw, &claim); err != nil {
		// A claim this process cannot read is a claim that proves nothing, and the
		// safe reading of "cannot prove it was ours" is "leave it alone".
		return matrixBotClaim{}, nil
	}
	return claim, nil
}

func writeMatrixBotClaim(state *configurator.AppState, claim matrixBotClaim) error {
	path := matrixBotClaimPath(state)
	if path == "" {
		return nil
	}
	raw, err := json.Marshal(claim)
	if err != nil {
		return fmt.Errorf("encoding the matrix bot claim: %w", err)
	}
	if _, err := managedfile.Write(path, raw, managedfile.ModeHostOnly); err != nil {
		return fmt.Errorf("writing the matrix bot claim: %w", err)
	}
	return nil
}

func clearMatrixBotClaim(state *configurator.AppState) error {
	path := matrixBotClaimPath(state)
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing the matrix bot claim: %w", err)
	}
	return nil
}

// applyMatrixBot wires the gateway to the bot and replaces the allowlist with the
// provider's.
//
// The replacement is deliberate and it is the opposite of what Bloud does with an
// operator's own keys. The homeserver app is the authority on which accounts
// exist, so an entry it no longer publishes is an account that lost the right to
// drive the agent, and appending would keep that right alive forever.
func applyMatrixBot(doc map[string]any, b bindings.MatrixBotBinding) {
	matrix := mapAt(mapAt(doc, platformsKey), matrixPlatformKey)
	matrix["enabled"] = true
	matrix["token"] = string(b.AccessToken)
	matrix["homeserver"] = matrixHomeserverURL(b)
	section := mapAt(doc, matrixSectionKey)
	section["allowed_users"] = splitUserList(b.AllowedUsers)
}

// matrixHomeserverURL is the address the gateway dials. LocalURL, not BaseURL:
// Hermes shares the host network namespace, where podman's network-scoped DNS
// for `http://<container>:<port>` does not resolve. Same reasoning as
// mcpServerEntry.
func matrixHomeserverURL(b bindings.MatrixBotBinding) string {
	base := strings.TrimSpace(b.LocalURL)
	if base == "" {
		base = strings.TrimSpace(b.BaseURL)
	}
	return strings.TrimRight(base, "/")
}

// splitUserList turns a comma-separated allowlist into the list shape Hermes
// reads, dropping blanks and surrounding space so a trailing comma cannot add an
// empty sender.
func splitUserList(csv string) []any {
	parts := strings.Split(csv, ",")
	out := make([]any, 0, len(parts))
	for _, part := range parts {
		if user := strings.TrimSpace(part); user != "" {
			out = append(out, user)
		}
	}
	return out
}

// stripMatrixBot removes what applyMatrixBot claims from the platform block. Only
// wireMatrixBot may call it, and only after a claim proved the block is Bloud's.
//
// `matrix.allowed_users` stays. With no provider there is no authority to replace
// it from, and clearing an allowlist an operator wrote by hand would take the
// gateway down rather than restore it.
func stripMatrixBot(doc map[string]any) {
	platforms, ok := doc[platformsKey].(map[string]any)
	if !ok {
		return
	}
	matrix, ok := platforms[matrixPlatformKey].(map[string]any)
	if !ok {
		return
	}
	for _, key := range []string{"enabled", "token", "homeserver"} {
		delete(matrix, key)
	}
	if len(matrix) == 0 {
		delete(platforms, matrixPlatformKey)
	}
	if len(platforms) == 0 {
		delete(doc, platformsKey)
	}
}
