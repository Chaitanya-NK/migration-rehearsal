package app

import (
	"context"
	"crypto/rand"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// TokenStore keeps API tokens. It sees only the hash of a secret.
type TokenStore interface {
	AddToken(ctx context.Context, orgID, userID string, t account.Token, tokenHash []byte) error
	// Tokens returns those of one user, or of everybody if userID is empty.
	Tokens(ctx context.Context, orgID, userID string) ([]account.Token, error)
	// DeleteToken returns its name, or nothing when there is no such token. With a
	// userID, it deletes only a token of that user.
	DeleteToken(ctx context.Context, orgID, userID, id string) (name string, err error)
	// FindToken returns nil when the token does not work, or not any more.
	FindToken(ctx context.Context, tokenHash []byte, now time.Time) (*account.Identity, error)
}

// Tokens manages the access of programs.
type Tokens struct {
	Store TokenStore
	Now   Clock
	NewID func() string
	Audit Audit
}

const (
	maxTokenName = 60
	maxTokenDays = 365
)

// Create returns the secret of the new token, which nobody can see again.
func (t Tokens) Create(ctx context.Context, who account.Identity, name string, canRun bool, days int) (account.Token, string, error) {
	name = strings.TrimSpace(name)
	switch {
	case !who.CanRun():
		return account.Token{}, "", apperr.New(apperr.KindForbidden, "viewer", "Viewers cannot create tokens.")
	case name == "" || utf8.RuneCountInString(name) > maxTokenName || strings.ContainsRune(name, 0):
		return account.Token{}, "", apperr.New(apperr.KindInvalid, "invalid_token", "Give the token a name of at most 60 characters.")
	case days < 1 || days > maxTokenDays:
		return account.Token{}, "", apperr.New(apperr.KindInvalid, "invalid_token", "A token can last between 1 and 365 days.")
	}
	secret, now := account.TokenPrefix+rand.Text(), t.Now().UTC()
	token := account.Token{
		ID: t.NewID(), Name: name, Hint: secret[len(secret)-4:], CanRun: canRun, User: who.User.DisplayName(),
		CreatedAt: now, ExpiresAt: now.AddDate(0, 0, days),
	}
	if err := t.Store.AddToken(ctx, who.Organization.ID, who.User.ID, token, hash(secret)); err != nil {
		return account.Token{}, "", err
	}
	t.Audit.Record(ctx, who, audit.CreatedToken, name)
	return token, secret, nil
}

// List returns all tokens to an owner, and to others only their own.
func (t Tokens) List(ctx context.Context, who account.Identity) ([]account.Token, error) {
	return t.Store.Tokens(ctx, who.Organization.ID, mineOnly(who))
}

// Revoke ends a token at once. Owners can revoke every token of the team.
func (t Tokens) Revoke(ctx context.Context, who account.Identity, id string) error {
	name, err := t.Store.DeleteToken(ctx, who.Organization.ID, mineOnly(who), id)
	if err != nil {
		return err
	}
	if name == "" {
		return apperr.New(apperr.KindNotFound, "token_not_found", "There is no such token.")
	}
	t.Audit.Record(ctx, who, audit.RevokedToken, name)
	return nil
}

func mineOnly(who account.Identity) string {
	if who.Owns() {
		return ""
	}
	return who.User.ID
}

// Identify returns the person that a program works for, or nil. Their role is
// already the one of the token.
func (t Tokens) Identify(ctx context.Context, secret string) (*account.Identity, error) {
	if !strings.HasPrefix(secret, account.TokenPrefix) {
		return nil, nil //nolint:nilnil // documented above
	}
	return t.Store.FindToken(ctx, hash(secret), t.Now())
}
