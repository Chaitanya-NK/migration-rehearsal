// Package github talks to GitHub.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
)

// SignIn identifies people through a GitHub App.
type SignIn struct {
	ClientID     string
	ClientSecret string
	// CallbackURL is where GitHub sends people back to. GitHub knows it too.
	CallbackURL string
	WebURL      string // https://github.com
	APIURL      string // https://api.github.com
	HTTP        *http.Client
}

// NewSignIn returns a SignIn for github.com.
func NewSignIn(clientID, clientSecret, callbackURL string) SignIn {
	return SignIn{
		ClientID: clientID, ClientSecret: clientSecret, CallbackURL: callbackURL,
		WebURL: "https://github.com", APIURL: "https://api.github.com", HTTP: &http.Client{Timeout: 10 * time.Second},
	}
}

// AuthorizeURL is the page at GitHub that asks for permission. GitHub returns the
// state unchanged, and the challenge proves later that we started this ourselves.
func (s SignIn) AuthorizeURL(state, challenge string) string {
	return s.WebURL + "/login/oauth/authorize?" + url.Values{
		"client_id": {s.ClientID}, "redirect_uri": {s.CallbackURL}, "state": {state},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}.Encode()
}

// Identify exchanges the code that GitHub gave to the browser. We use the access
// token once, and forget it.
func (s SignIn) Identify(ctx context.Context, code, verifier string) (account.Profile, error) {
	var token struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	form := url.Values{
		"client_id": {s.ClientID}, "client_secret": {s.ClientSecret}, "redirect_uri": {s.CallbackURL},
		"code": {code}, "code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.WebURL+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return account.Profile{}, fmt.Errorf("prepare the request to GitHub: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := s.do(req, &token); err != nil {
		return account.Profile{}, fmt.Errorf("exchange the code: %w", err)
	}
	if token.AccessToken == "" {
		return account.Profile{}, fmt.Errorf("GitHub refused the code: %q", token.Error)
	}

	var user struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := s.get(ctx, "/user", token.AccessToken, &user); err != nil {
		return account.Profile{}, fmt.Errorf("read the user: %w", err)
	}
	if user.ID <= 0 || user.Login == "" { // 0 would be the local account
		return account.Profile{}, errors.New("GitHub did not say who this is")
	}
	who := account.Profile{GitHubID: user.ID, Login: user.Login, Name: user.Name, AvatarURL: user.AvatarURL}

	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	// The app may not have the permission for this, and an email is optional.
	if err := s.get(ctx, "/user/emails", token.AccessToken, &emails); err == nil {
		for _, e := range emails {
			if e.Primary && e.Verified {
				who.Email = e.Email
			}
		}
	}
	return who, nil
}

func (s SignIn) get(ctx context.Context, path, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.APIURL+path, nil)
	if err != nil {
		return fmt.Errorf("prepare the request to GitHub: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return s.do(req, out)
}

func (s SignIn) do(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	res, err := s.HTTP.Do(req) //nolint:gosec // both addresses are constants
	if err != nil {
		return fmt.Errorf("reach GitHub: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s", res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("understand GitHub: %w", err)
	}
	return nil
}
