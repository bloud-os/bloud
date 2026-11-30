// SPDX-License-Identifier: AGPL-3.0-only

package terminus

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
)

// loginConfirmParam is the wire name rodauth reads the registration confirmation
// from. It is spelled out here so the fake can reject a client that sends any
// other key, which is the mistake this test exists to catch.
const loginConfirmParam = "login-confirm"

// fakeTerminus is a stand-in for Terminus's Rodauth routes, shaped by what the
// real ones do rather than by what is convenient: a JSON login answers 400 for a
// bad credential, registration is open to anyone until the first account makes
// its registrant the only verified user, and every later registration creates an
// account that cannot sign in. Those three facts are what the configurator
// branches on, so they are what a regression has to keep true.
type fakeTerminus struct {
	mu sync.Mutex

	// passwords maps a login to the password the app accepts for it.
	passwords map[string]string
	// verified records which logins Terminus would let past its after_login
	// check. Only the first registrant gets in; everyone else is Unverified.
	verified map[string]bool
	// names records the display name each account was created with, which is the
	// one Terminus-specific field Bloud sends that Rodauth would otherwise drop.
	names map[string]string

	// refuseWith, when set, is the rejection every registration returns. It
	// stands in for a refusal Bloud did not predict.
	refuseWith string
	// lastRegister records the decoded registration body of the last account the
	// app accepted, so a test can read what Bloud actually sent rather than only
	// that the app took it.
	lastRegister registerBody
	// failNextRegisterWith, when non-zero, is the status the next registration
	// answers with. It stands in for a server-side fault, which is a different
	// outcome from a refusal and must not settle anything.
	failNextRegisterWith int
	// failNextLoginWith is the same stand-in for the sign-in route. It matters on
	// the probe, where a 500 must not be read as "wrong password" and answered by
	// registering a second account.
	failNextLoginWith int

	requests []string
}

func newFakeTerminus() *fakeTerminus {
	return &fakeTerminus{
		passwords: map[string]string{},
		verified:  map[string]bool{},
		names:     map[string]string{},
	}
}

func (f *fakeTerminus) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/up":
		// Terminus mounts its health slice behind the authentication middleware, so
		// an unauthenticated /up redirects instead of reporting health.
		http.Redirect(w, r, loginPath, http.StatusFound)
	case r.Method == http.MethodGet && r.URL.Path == loginPath:
		// The sign-in form renders, which is what Bloud's probe waits for.
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && r.URL.Path == loginPath:
		f.login(w, r)
	case r.Method == http.MethodPost && r.URL.Path == registerPath:
		f.register(w, r)
	default:
		http.NotFound(w, r)
	}
}

// login answers the way Rodauth's JSON login does, with Terminus's after_login
// hook on top. A bad credential comes back 401, which is Rodauth's own
// login_error_status rather than the 400 a generic JSON error would use. An
// unverified account comes back 400 with the verification sentence, because
// Terminus reaches it through a redirect and Rodauth's JSON layer defaults a
// redirected error to 400. There is no case where a rejected sign-in answers 200.
func (f *fakeTerminus) login(w http.ResponseWriter, r *http.Request) {
	var body registerBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeRodauthError(w, "malformed request")
		return
	}
	held, known := f.passwords[body.Login]
	if f.failNextLoginWith != 0 {
		status := f.failNextLoginWith
		f.failNextLoginWith = 0
		writeRodauthStatus(w, status, "the server could not complete the request")
		return
	}
	if !known || held != body.Password {
		writeRodauthStatus(w, http.StatusUnauthorized, "There was an error signing in.")
		return
	}
	if !f.verified[body.Login] {
		writeRodauthError(w, "Your account requires verification before proceeding. Please contact administration for access.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"access_token": "fake-access-token"})
}

// register answers the way Rodauth's create_account does, with Terminus's
// after_create_account hook on top: the first account is verified and every later
// one is not, and a login that is already in use is refused. A later registration
// still succeeds, which is the trap: the account it creates cannot sign in.
func (f *fakeTerminus) register(w http.ResponseWriter, r *http.Request) {
	if f.failNextRegisterWith != 0 {
		status := f.failNextRegisterWith
		f.failNextRegisterWith = 0
		writeRodauthStatus(w, status, "the server could not complete the request")
		return
	}
	if f.refuseWith != "" {
		writeRodauthError(w, f.refuseWith)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeRodauthError(w, "malformed request")
		return
	}
	// Checked by wire name, before the struct is decoded. Rodauth reads the
	// confirm value from `login-confirm` and ignores any other key, so a client
	// that sends `confirm_login` has to fail here rather than in the comparison
	// below, where the cause would read as a typo.
	var wire map[string]string
	if err := json.Unmarshal(raw, &wire); err != nil {
		writeRodauthError(w, "malformed request")
		return
	}
	if _, ok := wire[loginConfirmParam]; !ok {
		writeRodauthStatus(w, http.StatusUnprocessableEntity, "logins do not match")
		return
	}
	var body registerBody
	if err := json.Unmarshal(raw, &body); err != nil {
		writeRodauthError(w, "malformed request")
		return
	}
	if body.Name == "" || body.Login == "" || body.Password == "" {
		writeRodauthError(w, "You must provide a value for the Name field")
		return
	}
	// Rodauth loads login confirmation with create_account, so the field is
	// required and a mismatch is refused before anything is written.
	if body.ConfirmLogin != body.Login {
		writeRodauthStatus(w, http.StatusUnprocessableEntity, "logins do not match")
		return
	}
	if _, taken := f.passwords[body.Login]; taken {
		writeRodauthError(w, "That email is already taken")
		return
	}
	f.passwords[body.Login] = body.Password
	f.names[body.Login] = body.Name
	f.lastRegister = body
	// The rule the whole account design rests on: exactly one verified account,
	// and it is whoever got there first.
	f.verified[body.Login] = len(f.passwords) == 1
	writeJSON(w, http.StatusOK, map[string]any{
		"data": map[string]string{"message": "An account has been created, you can login now"},
	})
}

// passwordOf reads back what the app holds for a login.
func (f *fakeTerminus) passwordOf(login string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	password, ok := f.passwords[login]
	return password, ok
}

// verifiedFor reports whether the app would let the login past its login check.
func (f *fakeTerminus) verifiedFor(login string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.verified[login]
}

// nameOf reads back the display name the account was created with.
func (f *fakeTerminus) nameOf(login string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names[login]
}

// seed installs an account the way something other than Bloud would have: a
// login, a password, and the verified status that comes with being first.
func (f *fakeTerminus) seed(login, password string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.passwords[login] = password
	f.verified[login] = len(f.passwords) == 1
}

// accountCount returns how many accounts the app holds.
func (f *fakeTerminus) accountCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.passwords)
}

// lastRegisterBody returns the body of the last accepted registration.
func (f *fakeTerminus) lastRegisterBody() registerBody {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastRegister
}

// callCount returns how many requests the fake has served.
func (f *fakeTerminus) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// writeRodauthError renders Rodauth's rejection shape: status 400 with one
// `error` string.
func writeRodauthError(w http.ResponseWriter, message string) {
	writeRodauthStatus(w, http.StatusBadRequest, message)
}

func writeRodauthStatus(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
