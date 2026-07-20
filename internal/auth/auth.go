// Package auth adds passkey (WebAuthn) login with a shared-password fallback.
//
// Accounts are per-user; day-to-day login is usernameless/discoverable. The
// shared household password (Config.Password) bootstraps accounts, adds passkeys
// to a new device, and is the recovery/fallback login. HTTPS is terminated by a
// reverse proxy, so the RP ID and origins are configured (not derived from the
// request).
package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	db "speiseplan/internal/db/gen"
	"speiseplan/internal/store"
)

const (
	sessionCookie  = "sp_session"
	ceremonyCookie = "sp_ceremony"
	sessionTTL     = 30 * 24 * time.Hour
	ceremonyTTL    = 5 * time.Minute
)

// Config configures the auth layer. Passkeys are enabled when RPID is set.
type Config struct {
	RPID          string
	RPOrigins     []string
	RPName        string
	Password      string // shared household secret (required when passkeys are enabled)
	SecureCookies bool
}

// Auth holds the WebAuthn engine, the query set, and the in-memory ceremony store.
type Auth struct {
	wa         *webauthn.WebAuthn
	q          *db.Queries
	db         *sql.DB
	password   string
	secure     bool
	ceremonies *ceremonyStore
}

func New(st *store.Store, cfg Config) (*Auth, error) {
	if cfg.Password == "" {
		return nil, fmt.Errorf("SPEISEPLAN_PASSWORD is required when passkeys are enabled")
	}
	name := cfg.RPName
	if name == "" {
		name = "SpeisePlan"
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          cfg.RPID,
		RPDisplayName: name,
		RPOrigins:     cfg.RPOrigins,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("webauthn config: %w", err)
	}
	return &Auth{
		wa:         wa,
		q:          st.Q,
		db:         st.DB,
		password:   cfg.Password,
		secure:     cfg.SecureCookies,
		ceremonies: &ceremonyStore{m: map[string]ceremonyEntry{}},
	}, nil
}

// --- webauthn.User adapter ---

type webUser struct {
	u     db.User
	creds []webauthn.Credential
}

func (w *webUser) WebAuthnID() []byte   { return w.u.Handle }
func (w *webUser) WebAuthnName() string { return w.u.Username }
func (w *webUser) WebAuthnDisplayName() string {
	if w.u.DisplayName != "" {
		return w.u.DisplayName
	}
	return w.u.Username
}
func (w *webUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func (w *webUser) exclusions() []protocol.CredentialDescriptor {
	out := make([]protocol.CredentialDescriptor, 0, len(w.creds))
	for _, c := range w.creds {
		out = append(out, protocol.CredentialDescriptor{
			Type:         protocol.PublicKeyCredentialType,
			CredentialID: c.ID,
			Transport:    c.Transport,
		})
	}
	return out
}

func (a *Auth) loadWebUser(ctx context.Context, u db.User) (*webUser, error) {
	rows, err := a.q.ListCredentialsByUser(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	creds := make([]webauthn.Credential, 0, len(rows))
	for _, row := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(row.Data), &c); err != nil {
			return nil, fmt.Errorf("decode credential %d: %w", row.ID, err)
		}
		creds = append(creds, c)
	}
	return &webUser{u: u, creds: creds}, nil
}

// --- sessions ---

// createSession issues a session for userID and sets the cookie.
func (a *Auth) createSession(ctx context.Context, w http.ResponseWriter, userID int64) error {
	token := randToken(32)
	expires := time.Now().UTC().Add(sessionTTL)
	if err := a.q.CreateSession(ctx, db.CreateSessionParams{
		Token: token, UserID: userID, ExpiresAt: sqlTime(expires),
	}); err != nil {
		return err
	}
	a.setCookie(w, sessionCookie, token, sessionTTL)
	return nil
}

// SessionUser returns the logged-in user for the request, if any.
func (a *Auth) SessionUser(r *http.Request) (db.GetSessionRow, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return db.GetSessionRow{}, false
	}
	row, err := a.q.GetSession(r.Context(), c.Value)
	if err != nil {
		return db.GetSessionRow{}, false
	}
	return row, true
}

func (a *Auth) clearSession(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = a.q.DeleteSession(ctx, c.Value)
	}
	a.setCookie(w, sessionCookie, "", -time.Hour)
}

func (a *Auth) setCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// --- ceremony store (WebAuthn SessionData between begin and finish) ---

type ceremonyEntry struct {
	data   *webauthn.SessionData
	userID int64  // set for registration; 0 for discoverable login
	label  string // set for registration
	exp    time.Time
}

type ceremonyStore struct {
	mu sync.Mutex
	m  map[string]ceremonyEntry
}

func (a *Auth) putCeremony(w http.ResponseWriter, e ceremonyEntry) {
	id := randToken(24)
	e.exp = time.Now().Add(ceremonyTTL)
	a.ceremonies.mu.Lock()
	for k, v := range a.ceremonies.m { // opportunistic cleanup
		if time.Now().After(v.exp) {
			delete(a.ceremonies.m, k)
		}
	}
	a.ceremonies.m[id] = e
	a.ceremonies.mu.Unlock()
	a.setCookie(w, ceremonyCookie, id, ceremonyTTL)
}

func (a *Auth) takeCeremony(w http.ResponseWriter, r *http.Request) (ceremonyEntry, bool) {
	c, err := r.Cookie(ceremonyCookie)
	if err != nil || c.Value == "" {
		return ceremonyEntry{}, false
	}
	a.ceremonies.mu.Lock()
	e, ok := a.ceremonies.m[c.Value]
	delete(a.ceremonies.m, c.Value)
	a.ceremonies.mu.Unlock()
	a.setCookie(w, ceremonyCookie, "", -time.Hour)
	if !ok || time.Now().After(e.exp) {
		return ceremonyEntry{}, false
	}
	return e, true
}

// --- helpers ---

func randToken(n int) string {
	return base64.RawURLEncoding.EncodeToString(randBytes(n))
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func sqlTime(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") }
