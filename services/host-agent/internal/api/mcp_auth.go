// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// withBearer gates the endpoint on the published bearer. An empty published
// bearer disables the endpoint entirely: the listener fails closed, the same
// rule the operator token path follows.
func (m *mcpModule) withBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := m.secrets.GetAppSecret(mcpAppName, "httpToken")
		if want == "" || !bearerMatches(r, want) {
			respondError(w, http.StatusUnauthorized, "not authorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearerMatches(r *http.Request, want string) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
