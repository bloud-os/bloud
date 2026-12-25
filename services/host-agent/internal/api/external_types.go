// SPDX-License-Identifier: AGPL-3.0-only

package api

// ExternalAppAcceptedResponse is the 202 answer for a submitted add intent.
type ExternalAppAcceptedResponse struct {
	App      externalAppResponse `json:"app"`
	IntentID string              `json:"intentId"`
	Status   string              `json:"status"`
}

// ExternalAppIntentAcceptedResponse is the 202 answer for update and delete intents.
type ExternalAppIntentAcceptedResponse struct {
	IntentID string `json:"intentId"`
	Status   string `json:"status"`
}

// CredentialsResponse is the GET /api/apps/{name}/client-credentials body.
type CredentialsResponse struct {
	Credentials []credentialDescriptor `json:"credentials"`
}

// CredentialRevealResponse is the reveal body.
type CredentialRevealResponse struct {
	Secret  string `json:"secret"`
	Snippet string `json:"snippet"`
	Value   string `json:"value"`
}

// CredentialRotateResponse is the rotate body.
type CredentialRotateResponse struct {
	EndsAllSessions bool   `json:"endsAllSessions"`
	Secret          string `json:"secret"`
	Snippet         string `json:"snippet"`
	Value           string `json:"value"`
}

// CredentialRevokeResponse is the 202 revoke body.
type CredentialRevokeResponse struct {
	EndsAllSessions bool   `json:"endsAllSessions"`
	IntentID        string `json:"intentId"`
	Secret          string `json:"secret"`
}
