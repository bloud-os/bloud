// SPDX-License-Identifier: AGPL-3.0-only

package terminus

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// Terminus's own HTTP surface, as far as Bloud needs it. Everything here is the
// app's documented Rodauth routes: the app has no administrative API outside
// them, and Bloud never reaches past them into the PostgreSQL database it owns.
const (
	// loginPath doubles as the readiness probe. Terminus declares a health slice at
	// /up, but the authentication mount sits in front of it, so /up answers 302 to
	// /login and proves only that a socket is open. A GET of /login answers 200 once
	// Hanami has booted and Rodauth can render the form.
	loginPath    = "/login"
	registerPath = "/register"
)

// loginBody is the POST /login payload: the two fields Rodauth's login feature
// reads, named by its default params.
type loginBody struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// registerBody is the POST /register payload.
//
// ConfirmLogin is not a courtesy. Rodauth rejects the post when the confirm param
// does not equal the login, and it reads that param as `login-confirm`, from
// `login_confirm_param` in rodauth's login_password_requirements_base. Any other
// key is ignored and the answer is 422 "logins do not match"; see
// apps/terminus/INTEGRATION.md. No password confirmation is sent, because
// Terminus sets `require_password_confirmation? false`.
//
// Name is Terminus's own addition beside Rodauth's fields: its
// after_create_account hook copies it onto the user row written beside the
// account row.
type registerBody struct {
	Name         string `json:"name"`
	Login        string `json:"login"`
	ConfirmLogin string `json:"login-confirm"`
	Password     string `json:"password"`
}

// errorBody is the shape a Rodauth JSON rejection takes: {"error":"..."}, at 400
// for an auth refusal and at 422 for a field error. The message is written for a
// person, so it is logged rather than matched against, except for the cases below
// that change what Bloud does.
type errorBody struct {
	Error string `json:"error"`
}

// terminusAPI is the typed client for the Terminus web node.
//
// One anonymous client is enough. Bloud makes three calls, none of which needs a
// session: the health probe, a login attempt that only asks whether a credential
// is accepted, and the registration that creates the account in the first place.
type terminusAPI struct {
	cli *appclient.Client
}

func newAPI(f configurator.HTTPFactory, baseURLFn func() string) *terminusAPI {
	return &terminusAPI{cli: f.New(appclient.Spec{Name: appName, BaseURLFn: baseURLFn})}
}

// waitServing polls the app's own health endpoint until it answers 200.
//
// The container's health check already gates PostStart on this same path, so the
// wait is a formality kept short. It exists so a PostStart that somehow runs
// against a process that has not finished its migrations reports that, rather
// than reporting a 404 on /login as a broken credential.
func (a *terminusAPI) waitServing(ctx context.Context) error {
	return a.cli.GET(loginPath).
		Anonymous().
		Wait(appclient.StatusIs(http.StatusOK)).
		Interval(2 * time.Second).
		Within(2 * time.Minute).
		Do(ctx)
}

// login reports whether the app accepts this credential.
//
// A wrong password is an answer, not a failure: it comes back false with no
// error. Rodauth answers 400 for a bad credential on a JSON login, not the 401
// a bearer API would use, so both are read the same way. Anything else (a
// transport error or a 5xx) is returned as an error, because the caller cannot
// tell "wrong password" from "cannot tell" without the status.
func (a *terminusAPI) login(ctx context.Context, login, password string) (bool, error) {
	_, err := a.cli.POST(loginPath).
		Anonymous().
		JSON(loginBody{Login: login, Password: password}).
		Do(ctx)
	switch {
	case err == nil:
		return true, nil
	case appclient.StatusOf(err) == http.StatusBadRequest,
		appclient.StatusOf(err) == http.StatusUnauthorized:
		return false, nil
	default:
		return false, err
	}
}

// register creates the account, and returns the app's rejection message when it
// refuses. An empty message with a nil error means the account was created.
//
// The distinction matters because Terminus gives the first registrant its only
// verified account and marks every later one Unverified, so a second
// registration is not a retry: it creates an account that can never sign in. A
// refusal is therefore final, and the caller has to say so out loud rather than
// loop.
func (a *terminusAPI) register(ctx context.Context, name, login, password string) (string, error) {
	_, err := a.cli.POST(registerPath).
		Anonymous().
		JSON(registerBody{Name: name, Login: login, ConfirmLogin: login, Password: password}).
		Do(ctx)
	if err == nil {
		return "", nil
	}
	// A server-side fault is not a refusal. The caller must retry it rather than
	// settle for an account Bloud never made.
	if appclient.StatusOf(err) >= http.StatusInternalServerError {
		return "", err
	}
	return rejectionMessage(err), nil
}

// rejectionMessage pulls the human sentence out of a Rodauth rejection body.
// A body that is not the documented shape is passed through as it arrived: the
// message goes to the log, and an unparseable one is worth reading anyway.
func rejectionMessage(err error) string {
	body := appclient.BodyOf(err)
	var out errorBody
	if json.Unmarshal(body, &out) == nil && strings.TrimSpace(out.Error) != "" {
		return out.Error
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed != "" {
		return trimmed
	}
	return err.Error()
}

// expectedRejection reports whether a refusal is one Bloud predicted, which is
// the difference between an install to explain and an install to keep retrying.
//
// Two Rodauth sentences qualify, and each is matched on a fragment because the
// full sentence is built from a configured label and has changed wording between
// releases:
//
//   - "already": the login is taken, so a database Bloud did not create is here.
//   - "verification": the account was created and marked unverified, which is
//     what Terminus does to every registrant after the first. The app can answer
//     this on the registration or leave it for the sign-in check.
func expectedRejection(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "already") || strings.Contains(lower, "verification")
}
