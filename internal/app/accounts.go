package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// SessionLength is how long somebody stays signed in.
const SessionLength = 30 * 24 * time.Hour

// AccountStore keeps users, organizations and sessions. It never sees the token
// of a session, only its hash.
type AccountStore interface {
	// SignIn saves the user and the session. Somebody without an organization
	// gets one: an abandoned one if there is any, or else the new one.
	SignIn(ctx context.Context, in SignIn) error
	// Find returns nil when there is no such session, or when it has expired.
	Find(ctx context.Context, tokenHash []byte, now time.Time) (*account.Identity, error)
	SignOut(ctx context.Context, tokenHash []byte) error
}

// SignIn is everything that a sign-in saves.
type SignIn struct {
	User            account.User // the ID counts only if the user is new
	NewOrganization account.Organization
	TokenHash       []byte
	Now             time.Time
	ExpiresAt       time.Time
}

// Accounts lets people in and out.
type Accounts struct {
	Store AccountStore
	Now   Clock
	NewID func() string
	// Allowed lists the GitHub logins that may sign in. A single "*" allows everybody.
	Allowed []string
}

// SignIn starts a session for somebody whom GitHub has identified. It returns the
// secret token of the session.
func (a Accounts) SignIn(ctx context.Context, who account.Profile) (string, error) {
	if !a.allows(who.Login) {
		return "", apperr.New(apperr.KindForbidden, "not_invited", "This account has no access yet. Ask the owner to add it.")
	}
	return a.start(ctx, who)
}

// SignInLocally starts a session for the account for development. The caller must
// make sure that this is development.
func (a Accounts) SignInLocally(ctx context.Context) (string, error) {
	return a.start(ctx, account.Local())
}

func (a Accounts) allows(login string) bool {
	for _, allowed := range a.Allowed {
		if allowed = strings.TrimSpace(allowed); allowed == "*" || strings.EqualFold(allowed, login) && login != "" { // GitHub ignores the case too
			return true
		}
	}
	return false
}

func (a Accounts) start(ctx context.Context, who account.Profile) (string, error) {
	token, now := rand.Text(), a.Now().UTC()
	err := a.Store.SignIn(ctx, SignIn{
		User:            account.User{ID: a.NewID(), Profile: who},
		NewOrganization: account.Organization{ID: a.NewID(), Name: who.DisplayName() + "'s team"},
		TokenHash:       hash(token), Now: now, ExpiresAt: now.Add(SessionLength),
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// Identify returns whoever has this token, or nil if it is not valid.
func (a Accounts) Identify(ctx context.Context, token string) (*account.Identity, error) {
	return a.Store.Find(ctx, hash(token), a.Now())
}

// SignOut ends a session. An unknown token is fine.
func (a Accounts) SignOut(ctx context.Context, token string) error {
	return a.Store.SignOut(ctx, hash(token))
}

// hash needs no salt, because the tokens are long and random.
func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
