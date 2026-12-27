package aws

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/message"
)

// fakeAWS answers like STS and Secrets Manager, with one secret called rehearsal/dev.
type fakeAWS struct {
	account string
	value   string // empty before the first write
	keys    []string
	sent    []string // the requests to SES
	refuse  bool     // SES says no
}

func (f *fakeAWS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, after, _ := strings.Cut(r.Header.Get("Authorization"), "Credential=")
	key, _, _ := strings.Cut(after, "/")
	f.keys = append(f.keys, key)
	body, _ := io.ReadAll(r.Body)
	if strings.HasPrefix(r.URL.Path, "/v2/email/") {
		w.Header().Set("Content-Type", "application/json")
		if f.refuse {
			w.WriteHeader(http.StatusBadRequest)
		} else {
			f.sent = append(f.sent, string(body))
		}
		_, _ = io.WriteString(w, `{"MessageId":"1"}`)
		return
	}
	_, action, isJSON := strings.Cut(r.Header.Get("X-Amz-Target"), ".")
	if !isJSON {
		w.Header().Set("Content-Type", "text/xml")
		_, _ = io.WriteString(w, `<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult><Account>`+
			f.account+`</Account></GetCallerIdentityResult></GetCallerIdentityResponse>`)
		return
	}
	var in struct{ SecretId, SecretString string } //nolint:revive // the names of AWS
	_ = json.Unmarshal(body, &in)
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	if in.SecretId != "rehearsal/dev" || (action == "GetSecretValue" && f.value == "") {
		w.Header().Set("X-Amzn-Errortype", "ResourceNotFoundException")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"__type":"ResourceNotFoundException"}`)
		return
	}
	if action == "PutSecretValue" {
		f.value = in.SecretString
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"Name": in.SecretId, "SecretString": f.value})
}

func start(t *testing.T) (*fakeAWS, Settings) {
	t.Helper()
	fake := &fakeAWS{account: "111122223333"}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	config := filepath.Join(t.TempDir(), "config")
	text := "[profile rehearsal]\naws_access_key_id = PERSONAL\naws_secret_access_key = x\n"
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"AWS_ENDPOINT_URL": srv.URL, "AWS_MAX_ATTEMPTS": "1",
		// This terminal belongs to an employer.
		"AWS_ACCESS_KEY_ID": "EMPLOYER", "AWS_SECRET_ACCESS_KEY": "x", "AWS_SESSION_TOKEN": "", "AWS_PROFILE": "", "AWS_REGION": "us-east-1",
	} {
		t.Setenv(name, value)
	}
	return fake, Settings{Region: "ap-south-1", Profile: "rehearsal", ConfigFile: config, Account: "111122223333"}
}

func TestSecrets(t *testing.T) {
	fake, settings := start(t)
	ctx := t.Context()
	s, err := OpenSecrets(ctx, settings, "rehearsal/dev")
	if err != nil {
		t.Fatal(err)
	}
	if values, err := s.Read(ctx); err != nil || len(values) != 0 {
		t.Errorf("a new secret = %v, %v", values, err)
	}
	key := "-----BEGIN KEY-----\nabc=\n"
	if err := s.Write(ctx, map[string]string{"GITHUB_PRIVATE_KEY": key}); err != nil {
		t.Fatal(err)
	}
	if values, err := s.Read(ctx); err != nil || len(values) != 1 || values["GITHUB_PRIVATE_KEY"] != key {
		t.Errorf("Read() = %v, %v", values, err)
	}
	for _, key := range fake.keys {
		if key != "PERSONAL" {
			t.Fatalf("it used the key of %s", key)
		}
	}
	fake.value = `{"A": hunter2}`
	if _, err := s.Read(ctx); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("a broken secret: %v", err)
	}
	other, err := OpenSecrets(ctx, settings, "atrium/dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Read(ctx); err == nil {
		t.Error("it found a secret that does not exist")
	}
}

func TestOnlyOneAccount(t *testing.T) {
	fake, settings := start(t)
	fake.account = "999999999999"
	fake.value = "{}"
	if _, err := OpenSecrets(t.Context(), settings, "rehearsal/dev"); err == nil || !strings.Contains(err.Error(), "999999999999") {
		t.Errorf("another account: %v", err)
	}
	if len(fake.keys) != 1 {
		t.Errorf("%d requests, want only the question who we are", len(fake.keys))
	}
	settings.Account = ""
	if _, err := OpenSecrets(t.Context(), settings, "rehearsal/dev"); err == nil {
		t.Error("it works without knowing the account")
	}
	settings.Account, settings.Profile = "111122223333", "missing"
	if _, err := OpenSecrets(t.Context(), settings, "rehearsal/dev"); err == nil {
		t.Error("with an unknown profile, it used something else")
	}
}

func TestLoadEnv(t *testing.T) {
	fake, settings := start(t)
	fake.value = `{"GITHUB_CLIENT_SECRET": "from AWS", "SIGN_IN_ALLOWED": "from AWS"}`
	for name, value := range map[string]string{
		"REHEARSAL_AWS_REGION": settings.Region, "REHEARSAL_AWS_PROFILE": settings.Profile,
		"REHEARSAL_AWS_CONFIG_FILE": settings.ConfigFile, "REHEARSAL_AWS_ACCOUNT": settings.Account,
		SecretIDVariable: "", "GITHUB_CLIENT_SECRET": "", "SIGN_IN_ALLOWED": "mine",
	} {
		t.Setenv(name, value)
	}
	if err := LoadEnv(t.Context()); err != nil || len(fake.keys) != 0 {
		t.Errorf("without a secret: %v, %d requests", err, len(fake.keys))
	}
	t.Setenv(SecretIDVariable, "rehearsal/dev")
	if err := LoadEnv(t.Context()); err != nil || os.Getenv("GITHUB_CLIENT_SECRET") != "from AWS" || os.Getenv("SIGN_IN_ALLOWED") != "mine" {
		t.Errorf("LoadEnv() = %v, %q, %q", err, os.Getenv("GITHUB_CLIENT_SECRET"), os.Getenv("SIGN_IN_ALLOWED"))
	}
}

func TestMailer(t *testing.T) {
	fake, settings := start(t)
	m := NewMailer(settings, "rehearsal@r.example")
	email := message.Email{To: "asha@x", Subject: "Höher", Text: "text", HTML: "<p>html</p>"}
	if len(fake.keys) != 0 {
		t.Error("it signed in before the first email")
	}
	fake.refuse = true
	if err := m.Send(t.Context(), email); err == nil {
		t.Error("it did not notice the refusal")
	}
	fake.refuse = false
	for range 2 {
		if err := m.Send(t.Context(), email); err != nil {
			t.Fatal(err)
		}
	}
	// Who we are, the refusal, who we are again, and two emails.
	if len(fake.sent) != 2 || len(fake.keys) != 5 {
		t.Errorf("%d emails with %d requests", len(fake.sent), len(fake.keys))
	}
	for _, want := range []string{`rehearsal@r.example`, `Migration Rehearsal`, `"ToAddresses":["asha@x"]`, `Höher`} {
		if !strings.Contains(fake.sent[0], want) {
			t.Errorf("the request has no %s: %s", want, fake.sent[0])
		}
	}
}
