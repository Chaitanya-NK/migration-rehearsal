package aws

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The machine tells who it is, and keys in the environment do not count.
func TestServerRole(t *testing.T) {
	_, settings := start(t)
	settings.Profile, settings.ConfigFile = ServerRole, ""
	t.Setenv("AWS_ACCESS_KEY_ID", "SOMEBODY-ELSE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "x")

	machine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/latest/api/token":
			w.Header().Set("X-Aws-Ec2-Metadata-Token-Ttl-Seconds", "300")
			_, _ = io.WriteString(w, "token")
		case r.Header.Get("X-Aws-Ec2-Metadata-Token") != "token":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/latest/meta-data/iam/security-credentials/":
			_, _ = io.WriteString(w, "rehearsal-prod")
		case r.URL.Path == "/latest/meta-data/iam/security-credentials/rehearsal-prod":
			_, _ = io.WriteString(w, `{"Code":"Success","AccessKeyId":"FROM-THE-ROLE","SecretAccessKey":"x","Token":"t","Expiration":"2099-01-01T00:00:00Z"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer machine.Close()
	t.Setenv("AWS_EC2_METADATA_SERVICE_ENDPOINT", machine.URL)

	cfg, err := connect(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := cfg.Credentials.Retrieve(t.Context())
	if err != nil || keys.AccessKeyID != "FROM-THE-ROLE" {
		t.Errorf("it uses the key %q, %v", keys.AccessKeyID, err)
	}

	machine.Close()
	if _, err := connect(t.Context(), settings); err == nil || strings.Contains(err.Error(), "aws-login") {
		t.Errorf("without a role: %v", err)
	}
}
