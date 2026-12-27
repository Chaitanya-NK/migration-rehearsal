package app_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

type fakeAccounts struct{ saved []app.SignIn }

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

func (f *fakeAccounts) SignOut(context.Context, []byte) error { return nil }

func TestSignIn(t *testing.T) {
	store := &fakeAccounts{}
	uc := app.Accounts{
		Store: store, Now: func() time.Time { return now }, NewID: func() string { return "id" }, Allowed: []string{"asha", " Daniel", ""},
	}
	for login, allowed := range map[string]bool{"Asha": true, "daniel": true, "mallory": false, "local": false, "": false, "*": false} {
		token, err := uc.SignIn(t.Context(), account.Profile{GitHubID: 7, Login: login})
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
	if _, err := uc.SignIn(t.Context(), account.Profile{GitHubID: 8, Login: "anybody"}); err != nil {
		t.Errorf("SignIn() = %v, but everybody is allowed", err)
	}
}
