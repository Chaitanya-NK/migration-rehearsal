package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

// GitHub identifies people. See the adapter with the same name.
type GitHub interface {
	AuthorizeURL(state, challenge string) string
	Identify(ctx context.Context, code, verifier string) (account.Profile, error)
}

// Auth holds what is needed to let people in.
type Auth struct {
	Accounts app.Accounts
	Tokens   app.Tokens
	GitHub   GitHub // nil if it is not set up
	// Local allows the account for development. Never use it on a public server.
	Local bool
	// Secure is for a site with HTTPS. Browsers then protect the cookies better.
	Secure bool
}

const (
	gitHubStart    = "/api/v1/auth/github"
	gitHubCallback = "/api/v1/auth/github/callback"
	signInPage     = "/sign-in"
	handshakeTime  = 10 * time.Minute
)

// Everything else needs an account. A new operation is therefore safe by default.
var public = map[string]bool{"GetSystemStatus": true, "GetSignInOptions": true, "SignInLocally": true, "SignOut": true, "LookAtInvitation": true}

// These are all that a program can do with a token. A new operation is therefore only
// for people, until somebody adds it here.
var forTokens = map[string]bool{
	"GetMe": true, "ListProjects": true, "GetProject": true, "UploadSchema": true, "GetHints": true,
	"CreateRehearsal": true, "GetRehearsal": true, "ListRehearsals": true, "GetRehearsalStats": true, "CancelRehearsal": true,
	"RehearseSafer": true, "WatchRehearsal": true, "GetReport": true,
}

type contextKey string

const (
	identityKey contextKey = "identity"
	tokenKey    contextKey = "token"
)

// who returns whoever sent this request. The middleware has already made sure
// that there is somebody.
func who(ctx context.Context) account.Identity {
	identity, _ := ctx.Value(identityKey).(account.Identity)
	return identity
}

// requireAccount runs before every operation of the API.
func (a Auth) requireAccount(next oas.StrictHandlerFunc, operation string) oas.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		if secret, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); found && !public[operation] {
			identity, err := a.program(ctx, strings.TrimSpace(secret), operation)
			if err != nil {
				return nil, err
			}
			return next(context.WithValue(ctx, identityKey, identity), w, r, request)
		}
		token := ""
		if cookie, err := r.Cookie(a.sessionCookie()); err == nil {
			token = cookie.Value
		}
		ctx = context.WithValue(ctx, tokenKey, token)
		if public[operation] {
			return next(ctx, w, r, request)
		}
		if token == "" {
			return nil, errSignedOut()
		}
		identity, err := a.Accounts.Identify(ctx, token)
		if err != nil {
			return nil, err
		}
		if identity == nil {
			return nil, errSignedOut()
		}
		return next(context.WithValue(ctx, identityKey, *identity), w, r, request)
	}
}

func (a Auth) program(ctx context.Context, secret, operation string) (account.Identity, error) {
	identity, err := a.Tokens.Identify(ctx, secret)
	switch {
	case err != nil:
		return account.Identity{}, err
	case identity == nil:
		return account.Identity{}, apperr.New(apperr.KindUnauthorized, "bad_token", "This API token does not work. It may have expired, or somebody has revoked it.")
	case !forTokens[operation]:
		return account.Identity{}, apperr.New(apperr.KindForbidden, "not_for_tokens", "An API token cannot do this. Use the console.")
	}
	return *identity, nil
}

func errSignedOut() error {
	return apperr.New(apperr.KindUnauthorized, "signed_out", "Sign in first.")
}

// GetSignInOptions implements GET /api/v1/auth.
func (s server) GetSignInOptions(context.Context, oas.GetSignInOptionsRequestObject) (oas.GetSignInOptionsResponseObject, error) {
	return oas.GetSignInOptions200JSONResponse{Github: s.deps.Auth.GitHub != nil, Local: s.deps.Auth.Local}, nil
}

// SignInLocally implements POST /api/v1/auth/local.
func (s server) SignInLocally(ctx context.Context, _ oas.SignInLocallyRequestObject) (oas.SignInLocallyResponseObject, error) {
	if !s.deps.Auth.Local {
		return nil, apperr.New(apperr.KindForbidden, "no_local_account", "The local account exists only in development.")
	}
	token, err := s.deps.Auth.Accounts.SignInLocally(ctx)
	if err != nil {
		return nil, err
	}
	return oas.SignInLocally204Response{Headers: oas.SignInLocally204ResponseHeaders{SetCookie: s.deps.Auth.session(token).String()}}, nil
}

// SignOut implements POST /api/v1/auth/sign-out.
func (s server) SignOut(ctx context.Context, _ oas.SignOutRequestObject) (oas.SignOutResponseObject, error) {
	if token, _ := ctx.Value(tokenKey).(string); token != "" {
		if err := s.deps.Auth.Accounts.SignOut(ctx, token); err != nil {
			return nil, err
		}
	}
	gone := s.deps.Auth.cookie(s.deps.Auth.sessionCookie(), "", -time.Second)
	return oas.SignOut204Response{Headers: oas.SignOut204ResponseHeaders{SetCookie: gone.String()}}, nil
}

// GetMe implements GET /api/v1/me.
func (s server) GetMe(ctx context.Context, _ oas.GetMeRequestObject) (oas.GetMeResponseObject, error) {
	me := who(ctx)
	mine, err := s.deps.Teams.Mine(ctx, me)
	if err != nil {
		return nil, err
	}
	teams := make([]oas.Organization, 0, len(mine))
	for _, t := range mine {
		teams = append(teams, oas.Organization{Id: uuid.MustParse(t.ID), Name: t.Name})
	}
	return oas.GetMe200JSONResponse{
		User: toUser(me.User), Teams: teams,
		Organization: oas.Organization{Id: uuid.MustParse(me.Organization.ID), Name: me.Organization.Name},
		Role:         oas.Role(me.Role),
	}, nil
}

// startGitHub sends the browser to GitHub. A cookie remembers what we asked for,
// so nobody can finish a sign-in that this browser did not start.
func (a Auth) startGitHub(w http.ResponseWriter, r *http.Request) {
	state, verifier := rand.Text(), rand.Text()+rand.Text() // at least 43 characters
	next := localPath(r.URL.Query().Get("next"))
	handshake := url.Values{"state": {state}, "verifier": {verifier}, "next": {next}}.Encode()
	http.SetCookie(w, a.cookie(a.handshakeCookie(), base64.RawURLEncoding.EncodeToString([]byte(handshake)), handshakeTime))
	challenge := sha256.Sum256([]byte(verifier))
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, a.GitHub.AuthorizeURL(state, base64.RawURLEncoding.EncodeToString(challenge[:])), http.StatusFound)
}

// finishGitHub is where GitHub sends the browser back to. A person looks at the
// result, so a problem leads to the sign-in page and not to JSON.
func (a Auth) finishGitHub(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	var handshake url.Values
	if cookie, err := r.Cookie(a.handshakeCookie()); err == nil {
		if text, err := base64.RawURLEncoding.DecodeString(cookie.Value); err == nil {
			handshake, _ = url.ParseQuery(string(text)) // a broken one has no state
		}
	}
	http.SetCookie(w, a.cookie(a.handshakeCookie(), "", -time.Second)) // it works only once
	fail := func(code string) { http.Redirect(w, r, signInPage+"?problem="+url.QueryEscape(code), http.StatusFound) }

	query, state := r.URL.Query(), handshake.Get("state")
	if state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(query.Get("state"))) != 1 {
		fail("expired")
		return nil
	}
	if query.Get("code") == "" { // they chose Cancel
		fail("cancelled")
		return nil
	}
	profile, err := a.GitHub.Identify(r.Context(), query.Get("code"), handshake.Get("verifier"))
	if err != nil {
		fail("github")
		return err
	}
	next := localPath(handshake.Get("next"))
	invitation, _ := strings.CutPrefix(next, app.InvitationPath)
	if invitation == next {
		invitation = ""
	}
	token, joined, err := a.Accounts.SignIn(r.Context(), profile, invitation)
	if err != nil {
		if e := apperr.From(err); e.Kind == apperr.KindForbidden || e.Kind == apperr.KindNotFound {
			fail(e.Code)
			return nil
		}
		fail("internal")
		return err
	}
	http.SetCookie(w, a.session(token))
	if joined {
		next = "/" // the invitation is used up
	}
	http.Redirect(w, r, next, http.StatusFound) //nolint:gosec // localPath keeps it on our site
	return nil
}

// localPath keeps a path on our own site. Anything else could lead people to a
// copy of it somewhere else.
func localPath(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	return next
}

func (a Auth) sessionCookie() string   { return a.prefix() + "rehearsal" }
func (a Auth) handshakeCookie() string { return a.prefix() + "rehearsal_github" }

// prefix makes browsers refuse such a cookie from another subdomain.
func (a Auth) prefix() string {
	if a.Secure {
		return "__Host-"
	}
	return ""
}

func (a Auth) session(token string) *http.Cookie {
	return a.cookie(a.sessionCookie(), token, app.SessionLength)
}

// cookie returns one that scripts cannot read, and that other websites cannot
// use. With a negative age, it removes the cookie.
func (a Auth) cookie(name, value string, age time.Duration) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure is off only on a site without HTTPS
		Name: name, Value: value, Path: "/", MaxAge: max(-1, int(age.Seconds())),
		HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteLaxMode,
	}
}
