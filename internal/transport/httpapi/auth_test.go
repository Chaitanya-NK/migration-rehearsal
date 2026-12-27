package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
)

// fakeGitHub accepts the code "good", if the verifier belongs to the challenge.
type fakeGitHub struct{ login string }

func (fakeGitHub) AuthorizeURL(state, challenge string) string {
	return "https://github/authorize?" + url.Values{"state": {state}, "challenge": {challenge}}.Encode()
}

func (g fakeGitHub) Identify(_ context.Context, code, verifier string) (account.Profile, error) {
	if code != "good" || len(verifier) < 43 {
		return account.Profile{}, errors.New("bad code")
	}
	return account.Profile{GitHubID: 1, Login: g.login}, nil
}

type fakeAccounts struct{ app.AccountStore }

func (fakeAccounts) SignIn(context.Context, app.SignIn) error { return nil }

func (fakeAccounts) Invited(context.Context, int64) (bool, error) { return false, nil }

func (fakeAccounts) FindInvitation(_ context.Context, hash []byte, _ time.Time) (*account.Invitation, error) {
	if sum := sha256.Sum256([]byte("SECRET")); bytes.Equal(hash, sum[:]) {
		return &account.Invitation{Login: "tom"}, nil
	}
	return nil, nil //nolint:nilnil // documented on the port
}

func (fakeAccounts) Find(context.Context, []byte, time.Time) (*account.Identity, error) {
	return nil, nil //nolint:nilnil // documented on the port
}

func testAuth(login string) Auth {
	return Auth{
		GitHub: fakeGitHub{login}, Secure: true,
		Accounts: app.Accounts{Store: fakeAccounts{}, Now: time.Now, NewID: func() string { return "id" }, Allowed: []string{"asha"}},
	}
}

func TestSignInWithGitHub(t *testing.T) {
	cases := map[string]struct {
		login, next, query string
		keepCookie         bool
		want               string // where the browser ends up
	}{
		"works":            {"asha", "/rehearsals/1?view=run", "code=good&state=STATE", true, "/rehearsals/1?view=run"},
		"without next":     {"asha", "", "code=good&state=STATE", true, "/"},
		"elsewhere":        {"asha", "https://evil.example", "code=good&state=STATE", true, "/"},
		"elsewhere, short": {"asha", "//evil.example", "code=good&state=STATE", true, "/"},
		"elsewhere, odd":   {"asha", `/\evil.example`, "code=good&state=STATE", true, "/"},
		"not invited":      {"mallory", "", "code=good&state=STATE", true, "/sign-in?problem=not_invited"},
		"with a link":      {"tom", "/invite/SECRET", "code=good&state=STATE", true, "/"},
		"link of another":  {"mallory", "/invite/SECRET", "code=good&state=STATE", true, "/sign-in?problem=other_account"},
		"used link":        {"mallory", "/invite/USED", "code=good&state=STATE", true, "/sign-in?problem=invitation_over"},
		"used, but known":  {"asha", "/invite/USED", "code=good&state=STATE", true, "/invite/USED"},
		"cancelled":        {"asha", "", "error=access_denied&state=STATE", true, "/sign-in?problem=cancelled"},
		"refused code":     {"asha", "", "code=bad&state=STATE", true, "/sign-in?problem=github"},
		"wrong state":      {"asha", "", "code=good&state=other", true, "/sign-in?problem=expired"},
		"no state":         {"asha", "", "code=good", true, "/sign-in?problem=expired"},
		// Somebody else started this sign-in, and sent us the link.
		"other browser": {"asha", "", "code=good&state=STATE", false, "/sign-in?problem=expired"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHandlerWithAuth(nil, testAuth(c.login))
			start := get(t, h, gitHubStart+"?next="+url.QueryEscape(c.next))
			toGitHub, err := url.Parse(start.Header().Get("Location"))
			if err != nil || start.Code != http.StatusFound || toGitHub.Host != "github" {
				t.Fatalf("start = %d, %s", start.Code, toGitHub)
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				gitHubCallback+"?"+strings.ReplaceAll(c.query, "STATE", toGitHub.Query().Get("state")), nil)
			if c.keepCookie {
				for _, cookie := range start.Result().Cookies() {
					req.AddCookie(cookie)
				}
			}
			end := httptest.NewRecorder()
			h.ServeHTTP(end, req)
			if got := end.Header().Get("Location"); end.Code != http.StatusFound || got != c.want {
				t.Fatalf("ended at %d %q, want %q", end.Code, got, c.want)
			}

			var session *http.Cookie
			for _, cookie := range end.Result().Cookies() {
				if cookie.Name == "__Host-rehearsal" {
					session = cookie
				}
			}
			if signedIn := !strings.HasPrefix(c.want, signInPage); signedIn != (session != nil) {
				t.Fatalf("session = %v, want one: %t", session, signedIn)
			}
			if session != nil && (!session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode || session.Path != "/" || session.MaxAge <= 0) {
				t.Errorf("the cookie is not protected: %+v", session)
			}
		})
	}
}

// Every operation needs an account, unless it is on the short list.
func TestOnlyAFewOperationsArePublic(t *testing.T) {
	h := newHandlerWithAuth(nil, testAuth("asha"))
	const id = "/api/v1/rehearsals/0194f0a0-0000-7000-8000-000000000000"
	const project = "/api/v1/projects/0194f0a0-0000-7000-8000-000000000000"
	for path, status := range map[string]int{
		"GET /api/v1/system":           200,
		"GET /api/v1/auth":             200,
		"POST /api/v1/auth/local":      403, // this is not development
		"POST /api/v1/auth/sign-out":   204,
		"GET /api/v1/me":               401,
		"POST /api/v1/hints":           401,
		"GET /api/v1/rehearsals":       401,
		"GET /api/v1/rehearsal-stats":  401,
		"POST /api/v1/rehearsals":      401,
		"GET " + id:                    401,
		"GET " + id + "/report":        401,
		"GET " + id + "/events":        401,
		"POST " + id + "/cancel":       401,
		"GET /api/v1/projects":         401,
		"POST /api/v1/projects":        401,
		"GET " + project:               401,
		"PATCH " + project:             401,
		"DELETE " + project:            401,
		"POST " + project + "/schemas": 401,
		"POST " + id + "/safer":        401,
	} {
		for _, cookie := range []string{"", "guess"} {
			method, address, _ := strings.Cut(path, " ")
			body := `{"name":"n","schemaSql":"s","migrationSql":"m"}`
			req := httptest.NewRequestWithContext(t.Context(), method, address, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if cookie != "" && !strings.HasSuffix(path, "sign-out") {
				req.AddCookie(&http.Cookie{Name: "__Host-rehearsal", Value: cookie})
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != status {
				t.Errorf("%s with cookie %q = %d, want %d: %s", path, cookie, rec.Code, status, rec.Body)
			}
		}
	}
}
