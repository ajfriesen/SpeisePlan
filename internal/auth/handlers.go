package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	db "speiseplan/internal/db/gen"
)

// Routes registers the auth JSON/API endpoints on the mux. Page routes (GET
// /login, /setup, /account) are served by the server package (templ).
func (a *Auth) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/register/begin", a.registerBegin)
	mux.HandleFunc("POST /auth/register/finish", a.registerFinish)
	mux.HandleFunc("POST /auth/login/begin", a.loginBegin)
	mux.HandleFunc("POST /auth/login/finish", a.loginFinish)
	mux.HandleFunc("POST /auth/password", a.passwordLogin)
	mux.HandleFunc("POST /auth/logout", a.logout)
	mux.HandleFunc("POST /account/passkey/begin", a.accountPasskeyBegin)
	mux.HandleFunc("DELETE /account/passkey/{id}", a.deletePasskey)
}

// Middleware gates the app: valid session passes; otherwise redirect page loads
// to /login and fail API/fetch requests with 401.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.isPublic(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if _, ok := a.SessionUser(r); ok {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet || isFetchPath(r.URL.Path) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="SpeisePlan"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}

func (a *Auth) isPublic(p string) bool {
	switch p {
	case "/login", "/setup", "/favicon.ico":
		return true
	}
	return strings.HasPrefix(p, "/auth/") || strings.HasPrefix(p, "/static/")
}

// isFetchPath marks paths whose callers are code, not a browser navigating:
// they get a 401 rather than a redirect to the login page. /api/ is included so
// a client presenting no (or a wrong) token sees the failure instead of a 303.
func isFetchPath(p string) bool {
	for _, pre := range []string{"/fragments/", "/stage", "/staged", "/recipe", "/photos/", "/api/"} {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

// --- registration (bootstrap / new device / recovery: gated by shared password) ---

type registerReq struct {
	Username string `json:"username"`
	Display  string `json:"display"`
	Password string `json:"password"`
	Label    string `json:"label"`
}

func (a *Auth) registerBegin(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || len(req.Username) > 64 {
		writeErr(w, http.StatusBadRequest, "username required")
		return
	}
	if !a.checkPassword(req.Password) {
		time.Sleep(300 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "wrong password")
		return
	}
	u, err := a.getOrCreateUser(r.Context(), req.Username, req.Display)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "user error")
		log.Printf("getOrCreateUser: %v", err)
		return
	}
	a.beginRegistration(w, r, u, req.Label)
}

// accountPasskeyBegin adds a passkey to the already-logged-in user (no password).
func (a *Auth) accountPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.SessionUser(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "not logged in")
		return
	}
	var req registerReq
	_ = json.NewDecoder(r.Body).Decode(&req)
	u, err := a.q.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "user error")
		return
	}
	a.beginRegistration(w, r, u, req.Label)
}

func (a *Auth) beginRegistration(w http.ResponseWriter, r *http.Request, u db.User, label string) {
	wu, err := a.loadWebUser(r.Context(), u)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "load user")
		return
	}
	creation, session, err := a.wa.BeginRegistration(wu, webauthn.WithExclusions(wu.exclusions()))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "begin registration")
		log.Printf("BeginRegistration: %v", err)
		return
	}
	a.putCeremony(w, ceremonyEntry{data: session, userID: u.ID, label: label})
	writeJSON(w, http.StatusOK, creation.Response) // inner PublicKeyCredentialCreationOptions
}

func (a *Auth) registerFinish(w http.ResponseWriter, r *http.Request) {
	entry, ok := a.takeCeremony(w, r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "no ceremony")
		return
	}
	u, err := a.q.GetUserByID(r.Context(), entry.userID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "user error")
		return
	}
	wu, err := a.loadWebUser(r.Context(), u)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "load user")
		return
	}
	cred, err := a.wa.FinishRegistration(wu, *entry.data, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "registration failed")
		log.Printf("FinishRegistration: %v", err)
		return
	}
	data, _ := json.Marshal(cred)
	if err := a.q.InsertCredential(r.Context(), db.InsertCredentialParams{
		UserID: u.ID, CredentialID: cred.ID, Data: string(data), Label: entry.label,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "store credential")
		log.Printf("InsertCredential: %v", err)
		return
	}
	if err := a.createSession(r.Context(), w, u.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- discoverable (usernameless) login ---

func (a *Auth) loginBegin(w http.ResponseWriter, r *http.Request) {
	assertion, session, err := a.wa.BeginDiscoverableLogin()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "begin login")
		log.Printf("BeginDiscoverableLogin: %v", err)
		return
	}
	a.putCeremony(w, ceremonyEntry{data: session})
	writeJSON(w, http.StatusOK, assertion.Response) // inner PublicKeyCredentialRequestOptions
}

func (a *Auth) loginFinish(w http.ResponseWriter, r *http.Request) {
	entry, ok := a.takeCeremony(w, r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "no ceremony")
		return
	}
	var matchedUserID int64
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := a.q.GetUserByHandle(r.Context(), userHandle)
		if err != nil {
			return nil, err
		}
		wu, err := a.loadWebUser(r.Context(), u)
		if err != nil {
			return nil, err
		}
		matchedUserID = u.ID
		return wu, nil
	}
	cred, err := a.wa.FinishDiscoverableLogin(handler, *entry.data, r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "login failed")
		log.Printf("FinishDiscoverableLogin: %v", err)
		return
	}
	data, _ := json.Marshal(cred)
	_ = a.q.UpdateCredentialData(r.Context(), db.UpdateCredentialDataParams{
		Data: string(data), CredentialID: cred.ID,
	})
	if err := a.createSession(r.Context(), w, matchedUserID); err != nil {
		writeErr(w, http.StatusInternalServerError, "session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- password fallback / recovery login ---

type passwordReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (a *Auth) passwordLogin(w http.ResponseWriter, r *http.Request) {
	var req passwordReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if !a.checkPassword(req.Password) {
		time.Sleep(300 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	u, err := a.q.GetUserByUsername(r.Context(), strings.TrimSpace(req.Username))
	if err != nil {
		time.Sleep(300 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	if err := a.createSession(r.Context(), w, u.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) logout(w http.ResponseWriter, r *http.Request) {
	a.clearSession(r.Context(), w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) deletePasskey(w http.ResponseWriter, r *http.Request) {
	sess, ok := a.SessionUser(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "not logged in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := a.q.DeleteCredential(r.Context(), db.DeleteCredentialParams{ID: id, UserID: sess.UserID}); err != nil {
		writeErr(w, http.StatusInternalServerError, "delete failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- helpers ---

func (a *Auth) checkPassword(pw string) bool {
	return subtle.ConstantTimeCompare([]byte(pw), []byte(a.password)) == 1
}

func (a *Auth) getOrCreateUser(ctx context.Context, username, display string) (db.User, error) {
	u, err := a.q.GetUserByUsername(ctx, username)
	if err == nil {
		return u, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return db.User{}, err
	}
	if display == "" {
		display = username
	}
	return a.q.CreateUser(ctx, db.CreateUserParams{
		Username: username, DisplayName: display, Handle: randBytes(16),
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
