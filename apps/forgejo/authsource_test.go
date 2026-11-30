// SPDX-License-Identifier: AGPL-3.0-only

package forgejo

import (
	"context"
	"strings"
	"testing"

	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listOutput is what `forgejo admin auth list` prints: a tab-separated table, and
// the app's own log lines on the same stream.
const listOutput = `2026-07-21 09:14:02 INFO Forgejo version 17.0.1
ID	Name	Type	Enabled
1	ldap-in	LDAP	true
2	bloud	OAuth2	true
`

func TestFindAuthSourceID(t *testing.T) {
	t.Run("picks the row for the name", func(t *testing.T) {
		id, found := findAuthSourceID(listOutput)
		assert.True(t, found)
		assert.Equal(t, "2", id)
	})

	t.Run("reports a source that is absent", func(t *testing.T) {
		id, found := findAuthSourceID("ID\tName\tType\tEnabled\n")
		assert.False(t, found)
		assert.Empty(t, id)
	})

	t.Run("ignores a log line that names the source", func(t *testing.T) {
		_, found := findAuthSourceID("created source bloud\n")
		assert.False(t, found, "only a row whose first field is the id counts")
	})
}

func TestDiscoveryURL(t *testing.T) {
	assert.Equal(t,
		"http://sso.localhost:8080/application/o/forgejo/.well-known/openid-configuration",
		discoveryURL("http://sso.localhost:8080/application/o/forgejo/"))
}

func TestAuthSourceCommand(t *testing.T) {
	t.Run("creates when the source is absent", func(t *testing.T) {
		cmd := authSourceCommand(false)
		assert.Equal(t, []string{"sh", "-c", "forgejo admin auth add-oauth " + authSourceFlags}, cmd)
	})

	t.Run("updates by id when it exists", func(t *testing.T) {
		cmd := authSourceCommand(true)
		require.Len(t, cmd, 3)
		assert.Contains(t, cmd[2], "update-oauth")
		assert.Contains(t, cmd[2], `--id "$`+envAuthID+`"`)
	})

	// The exec wrapper reports the command it ran on failure, and that report
	// reaches the log. Every credential has to travel in the environment instead.
	t.Run("carries no credential in the command line", func(t *testing.T) {
		for _, found := range []bool{false, true} {
			joined := strings.Join(authSourceCommand(found), " ")
			assert.NotContains(t, joined, "super-secret")
			assert.Contains(t, joined, "$"+envClientSecret)
		}
	})
}

// execRecorder records every exec and answers with a canned `auth list`.
func execRecorder(list string) (*[]execCall, configurator.ExecFunc) {
	calls := &[]execCall{}
	return calls, func(_ context.Context, name string, env map[string]string, cmd []string) ([]byte, error) {
		*calls = append(*calls, execCall{name: name, env: env, cmd: cmd})
		if strings.Contains(strings.Join(cmd, " "), "auth list") {
			return []byte(list), nil
		}
		return nil, nil
	}
}

type execCall struct {
	name string
	env  map[string]string
	cmd  []string
}

func oidc() *configurator.OIDCOutput {
	return &configurator.OIDCOutput{
		ClientID:     "forgejo",
		ClientSecret: "super-secret",
		IssuerURL:    "http://sso.localhost:8080/application/o/forgejo/",
	}
}

func TestEnsureAuthSource_CreatesAMissingSource(t *testing.T) {
	calls, exec := execRecorder("ID\tName\tType\tEnabled\n")
	c := NewConfigurator(0, configurator.Deps{Runtime: configurator.RuntimeDeps{Exec: exec}})

	require.NoError(t, c.ensureAuthSource(t.Context(), oidc()))

	require.Len(t, *calls, 2)
	assert.Equal(t, nodeName, (*calls)[1].name)
	assert.Contains(t, strings.Join((*calls)[1].cmd, " "), "add-oauth")
	assert.Equal(t, "forgejo", (*calls)[1].env[envClientID])
	assert.Equal(t, "super-secret", (*calls)[1].env[envClientSecret])
	assert.Equal(t,
		"http://sso.localhost:8080/application/o/forgejo/.well-known/openid-configuration",
		(*calls)[1].env[envDiscovery])
}

func TestEnsureAuthSource_UpdatesAnExistingSource(t *testing.T) {
	calls, exec := execRecorder(listOutput)
	c := NewConfigurator(0, configurator.Deps{Runtime: configurator.RuntimeDeps{Exec: exec}})

	require.NoError(t, c.ensureAuthSource(t.Context(), oidc()))

	require.Len(t, *calls, 2)
	assert.Contains(t, strings.Join((*calls)[1].cmd, " "), "update-oauth")
	assert.Equal(t, "2", (*calls)[1].env[envAuthID])
}

func TestEnsureAuthSource_ReportsAFailedList(t *testing.T) {
	c := NewConfigurator(0, configurator.Deps{
		Runtime: configurator.RuntimeDeps{
			Exec: func(context.Context, string, map[string]string, []string) ([]byte, error) {
				return nil, context.DeadlineExceeded
			},
		},
	})

	err := c.ensureAuthSource(t.Context(), oidc())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list the sign-in sources")
}
