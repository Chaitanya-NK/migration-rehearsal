package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// SessionLength is how long somebody stays signed in.
const SessionLength = 30 * 24 * time.Hour

// AccountStore keeps users, organizations and sessions. It never sees the token
// of a session, only its hash.
type AccountStore interface {
	// SignIn saves the user and the session. Somebody without an organization
	// gets one: an abandoned one if there is any, or else the new one.
	//
	// With an invitation, they join that organization instead, and the session starts
	// there. It returns ErrInvitation, and saves nothing, if somebody was quicker.
	SignIn(ctx context.Context, in SignIn) error
	// Invited reports whether an invitation has ever brought somebody to a team that
	// they still belong to.
	Invited(ctx context.Context, gitHubID int64) (bool, error)
	// FindInvitation returns nil when nobody can use it any more.
	FindInvitation(ctx context.Context, tokenHash []byte, now time.Time) (*account.Invitation, error)
	// Find returns nil when there is no such session, or when it has expired.
	Find(ctx context.Context, tokenHash []byte, now time.Time) (*account.Identity, error)
	SignOut(ctx context.Context, tokenHash []byte) error
}

// SignIn is everything that a sign-in saves.
type SignIn struct {
	User            account.User // the ID counts only if the user is new
	NewOrganization account.Organization
	TokenHash       []byte
	InvitationHash  []byte // nil without an invitation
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
	Audit   Audit
}

// ErrInvitation means that a link does not work, or not any more.
var ErrInvitation = apperr.New(apperr.KindNotFound, "invitation_over", "This invitation does not work any more. Ask for a new one.")

func errOtherAccount(login string) error {
	return apperr.New(apperr.KindForbidden, "other_account", "This invitation is for the GitHub account "+login+".")
}

// SignIn starts a session for somebody whom GitHub has identified. It returns the
// secret token of the session, and whether they have used the invitation, which is
// the secret of a link or empty.
func (a Accounts) SignIn(ctx context.Context, who account.Profile, invitation string) (token string, joined bool, err error) {
	var problem error = apperr.New(apperr.KindForbidden, "not_invited", "This account has no access yet. Ask the owner to add it.")
	if invitation != "" {
		found, err := a.Store.FindInvitation(ctx, hash(invitation), a.Now())
		switch {
		case err != nil:
			return "", false, err
		case found == nil:
			problem = ErrInvitation
		case !found.Fits(who):
			problem = errOtherAccount(found.Login)
		default:
			token, err := a.start(ctx, who, hash(invitation))
			if err != nil {
				return "", false, err
			}
			who := account.Identity{User: account.User{Profile: who}, Organization: found.Organization}
			a.Audit.Record(ctx, who, audit.Joined, "as "+string(found.Role))
			return token, true, nil
		}
	}
	if !a.allows(who.Login) {
		invited, err := a.Store.Invited(ctx, who.GitHubID)
		if err != nil {
			return "", false, err
		}
		if !invited {
			return "", false, problem
		}
	}
	token, err = a.start(ctx, who, nil)
	return token, false, err
}

// SignInLocally starts a session for the account for development. The caller must
// make sure that this is development.
func (a Accounts) SignInLocally(ctx context.Context) (string, error) {
	return a.start(ctx, account.Local(), nil)
}

func (a Accounts) allows(login string) bool {
	for _, allowed := range a.Allowed {
		if allowed = strings.TrimSpace(allowed); allowed == "*" || strings.EqualFold(allowed, login) && login != "" { // GitHub ignores the case too
			return true
		}
	}
	return false
}

func (a Accounts) start(ctx context.Context, who account.Profile, invitation []byte) (string, error) {
	token, now := rand.Text(), a.Now().UTC()
	err := a.Store.SignIn(ctx, SignIn{
		User:            account.User{ID: a.NewID(), Profile: who},
		NewOrganization: account.Organization{ID: a.NewID(), Name: who.DisplayName() + "'s team"},
		TokenHash:       hash(token), InvitationHash: invitation, Now: now, ExpiresAt: now.Add(SessionLength),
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
