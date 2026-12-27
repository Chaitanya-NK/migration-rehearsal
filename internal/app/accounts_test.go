package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

type fakeAccounts struct {
	saved       []app.SignIn
	invitations map[string]*account.Invitation // by the hash
}

const invitedID = 77

func (f *fakeAccounts) SignIn(_ context.Context, in app.SignIn) error {
	f.saved = append(f.saved, in)
	return nil
}

func (f *fakeAccounts) Find(_ context.Context, hash []byte, _ time.Time) (*account.Identity, error) {
	for _, s := range f.saved {
		if bytes.Equal(s.TokenHash, hash) {
			return &account.Identity{User: s.User}, nil
		}
	}
	return nil, nil //nolint:nilnil // documented on the port
}

func (f *fakeAccounts) Invited(_ context.Context, id int64) (bool, error) {
	return id == invitedID, nil
}

func (f *fakeAccounts) FindInvitation(_ context.Context, h []byte, _ time.Time) (*account.Invitation, error) {
	return f.invitations[string(h)], nil
}

func (f *fakeAccounts) SignOut(context.Context, []byte) error { return nil }

func TestSignIn(t *testing.T) {
	store := &fakeAccounts{}
	uc := app.Accounts{
		Store: store, Now: func() time.Time { return now }, NewID: func() string { return "id" }, Allowed: []string{"asha", " Daniel", ""},
	}
	for login, allowed := range map[string]bool{"Asha": true, "daniel": true, "mallory": false, "local": false, "": false, "*": false} {
		token, _, err := uc.SignIn(t.Context(), account.Profile{GitHubID: 7, Login: login}, "")
		if allowed != (err == nil) || (!allowed && apperr.From(err).Kind != apperr.KindForbidden) {
			t.Errorf("SignIn(%q) = %v, want allowed %t", login, err, allowed)
		}
		if !allowed {
			continue
		}
		saved := store.saved[len(store.saved)-1]
		if bytes.Contains(saved.TokenHash, []byte(token)) || len(token) < 26 || !saved.ExpiresAt.Equal(now.Add(app.SessionLength)) ||
			saved.NewOrganization.Name != login+"'s team" {
			t.Errorf("saved %+v for token %q", saved, token)
		}
		if got, err := uc.Identify(t.Context(), token); err != nil || got == nil || got.User.Login != login {
			t.Errorf("Identify() = %+v, %v", got, err)
		}
	}
	if got, err := uc.Identify(t.Context(), "guess"); err != nil || got != nil {
		t.Errorf("Identify(guess) = %+v, %v", got, err)
	}
	uc.Allowed = []string{"*"}
	if _, _, err := uc.SignIn(t.Context(), account.Profile{GitHubID: 8, Login: "anybody"}, ""); err != nil {
		t.Errorf("SignIn() = %v, but everybody is allowed", err)
	}
}

func TestSignInWithAnInvitation(t *testing.T) {
	hash := func(s string) string { sum := sha256.Sum256([]byte(s)); return string(sum[:]) }
	store := &fakeAccounts{invitations: map[string]*account.Invitation{hash("open"): {}, hash("mei"): {Login: "Mei"}}}
	uc := app.Accounts{Store: store, Now: func() time.Time { return now }, NewID: func() string { return "id" }, Allowed: []string{"asha"}}
	for name, c := range map[string]struct {
		who        account.Profile
		invitation string
		joined     bool
		code       string // empty if they get in
	}{
		"stranger":                {account.Profile{GitHubID: 1, Login: "tom"}, "", false, "not_invited"},
		"stranger with a link":    {account.Profile{GitHubID: 1, Login: "tom"}, "open", true, ""},
		"stranger with a bad one": {account.Profile{GitHubID: 1, Login: "tom"}, "guess", false, "invitation_over"},
		"right account":           {account.Profile{GitHubID: 1, Login: "mei"}, "mei", true, ""},
		"wrong account":           {account.Profile{GitHubID: 1, Login: "tom"}, "mei", false, "other_account"},
		"on the list, bad link":   {account.Profile{GitHubID: 1, Login: "asha"}, "guess", false, ""},
		"came earlier":            {account.Profile{GitHubID: invitedID, Login: "tom"}, "", false, ""},
	} {
		token, joined, err := uc.SignIn(t.Context(), c.who, c.invitation)
		if (err == nil) != (c.code == "") || joined != c.joined || (token == "") != (err != nil) {
			t.Errorf("%s: %q, %t, %v", name, token, joined, err)
		} else if err != nil && apperr.From(err).Code != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
}
