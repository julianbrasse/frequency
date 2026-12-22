package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/julianbrasse/frequency/internal/model"
	"github.com/julianbrasse/frequency/internal/store"
)

const sessionCookieName = "freq_session"

var handlePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,24}$`)

// Service manages WebAuthn Passkeys and HttpOnly HMAC-signed sessions.
type Service struct {
	store  *store.Store
	wa     *webauthn.WebAuthn
	secret []byte

	mu       sync.Mutex
	ceremony map[string]ceremonyEntry
}

type ceremonyEntry struct {
	user      *waUser
	session   *webauthn.SessionData
	expiresAt time.Time
}

// waUser adapts model.User to webauthn.User.
type waUser struct {
	user  model.User
	creds []webauthn.Credential
}

func (u *waUser) WebAuthnID() []byte                         { return []byte(u.user.ID) }
func (u *waUser) WebAuthnName() string                       { return u.user.Handle }
func (u *waUser) WebAuthnDisplayName() string                { return u.user.Handle }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// NewService configures WebAuthn Passkeys for the given Relying Party ID and origins.
func NewService(st *store.Store, rpID string, rpOrigins []string, secret []byte) (*Service, error) {
	if rpID == "" {
		rpID = "localhost"
	}
	if len(rpOrigins) == 0 {
		rpOrigins = []string{"http://localhost:8080", "https://localhost:8080"}
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "Frequency",
		RPID:          rpID,
		RPOrigins:     rpOrigins,
	})
	if err != nil {
		return nil, fmt.Errorf("init webauthn: %w", err)
	}
	return &Service{
		store:    st,
		wa:       wa,
		secret:   secret,
		ceremony: make(map[string]ceremonyEntry),
	}, nil
}

// BeginRegister starts a pseudonymous Passkey registration ceremony (no email/phone).
func (s *Service) BeginRegister(ctx context.Context, handle string) (string, *protocol.CredentialCreation, error) {
	handle = strings.TrimSpace(handle)
	if !handlePattern.MatchString(handle) {
		return "", nil, fmt.Errorf("handle must be 3-24 characters (letters, digits, _, -)")
	}
	existing, err := s.store.GetUserByHandle(ctx, handle)
	if err != nil {
		return "", nil, err
	}
	if existing != nil {
		return "", nil, fmt.Errorf("handle already registered — use Passkey Sign In")
	}

	user := &waUser{
		user: model.User{
			ID:         "usr_" + randomHex(12),
			Handle:     handle,
			AuthorTier: model.AuthorTierPseudonymous,
			CreatedAt:  time.Now().UTC(),
		},
	}

	creation, sess, err := s.wa.BeginRegistration(user)
	if err != nil {
		return "", nil, err
	}
	token := randomHex(16)
	s.putCeremony(token, user, sess)
	return token, creation, nil
}

// FinishRegister verifies the WebAuthn attestation, saves user + credential, and sets session cookie.
func (s *Service) FinishRegister(w http.ResponseWriter, r *http.Request, token string) (*model.User, error) {
	entry, ok := s.popCeremony(token)
	if !ok {
		return nil, fmt.Errorf("registration session expired or invalid")
	}
	cred, err := s.wa.FinishRegistration(entry.user, *entry.session, r)
	if err != nil {
		return nil, fmt.Errorf("passkey verification failed: %w", err)
	}

	if err := s.store.CreateUser(r.Context(), entry.user.user); err != nil {
		return nil, err
	}
	credBytes, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	credID := base64.RawURLEncoding.EncodeToString(cred.ID)
	if err := s.store.SaveCredential(r.Context(), credID, entry.user.user.ID, credBytes); err != nil {
		return nil, err
	}

	s.setSessionCookie(w, entry.user.user.ID)
	return &entry.user.user, nil
}

// BeginLogin starts a Passkey login ceremony for an existing handle.
func (s *Service) BeginLogin(ctx context.Context, handle string) (string, *protocol.CredentialAssertion, error) {
	u, err := s.store.GetUserByHandle(ctx, strings.TrimSpace(handle))
	if err != nil {
		return "", nil, err
	}
	if u == nil {
		return "", nil, fmt.Errorf("handle not found")
	}
	rawCreds, err := s.store.ListCredentialsByUser(ctx, u.ID)
	if err != nil {
		return "", nil, err
	}
	var creds []webauthn.Credential
	for _, b := range rawCreds {
		var c webauthn.Credential
		if json.Unmarshal(b, &c) == nil {
			creds = append(creds, c)
		}
	}
	wUser := &waUser{user: *u, creds: creds}
	assertion, sess, err := s.wa.BeginLogin(wUser)
	if err != nil {
		return "", nil, err
	}
	token := randomHex(16)
	s.putCeremony(token, wUser, sess)
	return token, assertion, nil
}

// FinishLogin verifies the Passkey assertion and issues a session cookie.
func (s *Service) FinishLogin(w http.ResponseWriter, r *http.Request, token string) (*model.User, error) {
	entry, ok := s.popCeremony(token)
	if !ok {
		return nil, fmt.Errorf("login session expired or invalid")
	}
	cred, err := s.wa.FinishLogin(entry.user, *entry.session, r)
	if err != nil {
		return nil, fmt.Errorf("passkey login failed: %w", err)
	}
	if credBytes, err := json.Marshal(cred); err == nil {
		credID := base64.RawURLEncoding.EncodeToString(cred.ID)
		_ = s.store.SaveCredential(r.Context(), credID, entry.user.user.ID, credBytes)
	}
	s.setSessionCookie(w, entry.user.user.ID)
	return &entry.user.user, nil
}

// CurrentUser verifies the HttpOnly session cookie and returns the signed-in User (or nil if anonymous).
func (s *Service) CurrentUser(r *http.Request) *model.User {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 2 {
		return nil
	}
	userID, sig := parts[0], parts[1]
	if !hmac.Equal([]byte(sig), []byte(s.signSession(userID))) {
		return nil
	}
	u, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		return nil
	}
	return u
}

// Logout clears the session cookie.
func (s *Service) Logout(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) setSessionCookie(w http.ResponseWriter, userID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    userID + "." + s.signSession(userID),
		Path:     "/",
		MaxAge:   int((14 * 24 * time.Hour).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) signSession(userID string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte("sess:" + userID))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) putCeremony(token string, u *waUser, sess *webauthn.SessionData) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for k, v := range s.ceremony {
		if now.After(v.expiresAt) {
			delete(s.ceremony, k)
		}
	}
	s.ceremony[token] = ceremonyEntry{user: u, session: sess, expiresAt: now.Add(5 * time.Minute)}
}

func (s *Service) popCeremony(token string) (ceremonyEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.ceremony[token]
	delete(s.ceremony, token)
	if !ok || time.Now().UTC().After(e.expiresAt) {
		return ceremonyEntry{}, false
	}
	return e, true
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
