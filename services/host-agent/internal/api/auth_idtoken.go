// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// iatFutureTolerance is the clock skew the ID token's iat claim may run ahead
// of this host's clock before the token is refused. The provider and
// host-agent usually share one clock; the tolerance only absorbs small drift.
const iatFutureTolerance = 5 * time.Minute

// idTokenClaims are the claims the dashboard validates on the ID token the
// token endpoint returns. The dashboard reads its identity from the userinfo
// endpoint, but a session may only be opened for a token this instance's
// login earned: the right issuer, the right client, a live lifetime, and the
// nonce this login asked for.
type idTokenClaims struct {
	Iss   string          `json:"iss"`
	Aud   json.RawMessage `json:"aud"`
	Exp   float64         `json:"exp"`
	Iat   float64         `json:"iat"`
	Nonce string          `json:"nonce"`
	Azp   string          `json:"azp"`
}

// validateIDToken checks the claims of an ID token against what this login
// asked for. It returns a descriptive error for the first claim that fails;
// a nil error means the token may open a session.
//
// The token's signature is not verified here: the token arrives over the
// internal channel from the same provider that signed it, and this check's
// job is to refuse a token minted for another client, host, or login. A
// forged response on that channel is a compromised host, not a claim problem.
func validateIDToken(raw, expectedIssuer, clientID, nonce string, now time.Time) error {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return fmt.Errorf("ID token is not a JWT")
	}
	payload, err := base64URLDecode(parts[1])
	if err != nil {
		return fmt.Errorf("ID token payload is not base64url: %w", err)
	}
	var claims idTokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return fmt.Errorf("ID token payload is not JSON: %w", err)
	}

	if normalizeIssuer(claims.Iss) != normalizeIssuer(expectedIssuer) {
		return fmt.Errorf("ID token issuer %q does not match %q", claims.Iss, expectedIssuer)
	}
	if !audienceContains(claims.Aud, clientID) {
		return fmt.Errorf("ID token audience does not include %q", clientID)
	}
	// azp is required by OIDC Core only when the audience is a list. When the
	// provider sends it, it must name this client; when it omits it, a single
	// audience needs no authorized party.
	if claims.Azp != "" && claims.Azp != clientID {
		return fmt.Errorf("ID token authorized party %q does not match %q", claims.Azp, clientID)
	}
	if claims.Exp == 0 || !now.Before(time.Unix(int64(claims.Exp), 0)) {
		return fmt.Errorf("ID token is expired (exp %v)", claims.Exp)
	}
	if claims.Iat == 0 {
		return fmt.Errorf("ID token has no issued-at claim")
	}
	if time.Unix(int64(claims.Iat), 0).After(now.Add(iatFutureTolerance)) {
		return fmt.Errorf("ID token issued-at %v is too far in the future", claims.Iat)
	}
	if subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 {
		return fmt.Errorf("ID token nonce does not match the login nonce")
	}
	return nil
}

// normalizeIssuer trims the trailing slash so an issuer written with or
// without one compares equal; the claim and the configured value may differ
// in that one character.
func normalizeIssuer(issuer string) string {
	return strings.TrimSuffix(issuer, "/")
}

// audienceContains reports whether the aud claim, a string or a list of
// strings, contains the client ID.
func audienceContains(aud json.RawMessage, clientID string) bool {
	if len(aud) == 0 {
		return false
	}
	var single string
	if err := json.Unmarshal(aud, &single); err == nil {
		return subtle.ConstantTimeCompare([]byte(single), []byte(clientID)) == 1
	}
	var list []string
	if err := json.Unmarshal(aud, &list); err != nil {
		return false
	}
	for _, a := range list {
		if subtle.ConstantTimeCompare([]byte(a), []byte(clientID)) == 1 {
			return true
		}
	}
	return false
}

// base64URLDecode decodes an unpadded base64url segment, tolerating the
// padded form some issuers emit.
func base64URLDecode(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}
