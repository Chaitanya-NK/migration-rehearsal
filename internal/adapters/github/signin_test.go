package github

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
)

func TestIdentify(t *testing.T) {
	seeEmails := true
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_secret") != "secret" || r.FormValue("code_verifier") != "verifier" || r.FormValue("code") != "good" {
			answer(w, map[string]string{"error": "bad_verification_code"}) // GitHub says 200 here too
			return
		}
		answer(w, map[string]string{"access_token": "token"})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answer(w, map[string]any{"id": 42, "login": "asha", "name": nil, "avatar_url": "https://a/42"})
	})
	mux.HandleFunc("GET /user/emails", func(w http.ResponseWriter, _ *http.Request) {
		if !seeEmails {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		answer(w, []map[string]any{{"email": "old@x", "verified": true}, {"email": "asha@x", "primary": true, "verified": true}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	s := NewSignIn("client", "secret", "https://us/callback")
	s.WebURL, s.APIURL = srv.URL, srv.URL

	u, err := url.Parse(s.AuthorizeURL("state", "challenge"))
	if err != nil || u.Query().Get("state") != "state" || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("redirect_uri") != "https://us/callback" {
		t.Errorf("AuthorizeURL() = %s, %v", u, err)
	}
	want := account.Profile{GitHubID: 42, Login: "asha", Email: "asha@x", AvatarURL: "https://a/42"}
	if got, err := s.Identify(t.Context(), "good", "verifier"); err != nil || got != want {
		t.Errorf("Identify() = %+v, %v", got, err)
	}
	seeEmails, want.Email = false, ""
	if got, err := s.Identify(t.Context(), "good", "verifier"); err != nil || got != want {
		t.Errorf("without the emails, Identify() = %+v, %v", got, err)
	}
	if _, err := s.Identify(t.Context(), "bad", "verifier"); err == nil || !strings.Contains(err.Error(), "bad_verification_code") || strings.Contains(err.Error(), "secret") {
		t.Errorf("Identify(bad) = %v", err)
	}
}
