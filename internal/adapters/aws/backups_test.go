package aws

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBackups(t *testing.T) {
	fake, settings := start(t)
	broken := false
	var saved []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.Method == http.MethodPost { // STS
			fake.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("X-Amz-Expected-Bucket-Owner") != settings.Account {
			t.Errorf("%s %s does not say whose bucket it is", r.Method, r.URL)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/backups/rehearsal.dump":
			saved, _ = io.ReadAll(r.Body)
			w.Header().Set("X-Amz-Checksum-Sha256", r.Header.Get("X-Amz-Checksum-Sha256"))
			if r.Header.Get("X-Amz-Checksum-Sha256") == "" {
				t.Error("the upload has no checksum")
			}
		case r.URL.Query().Has("versions"):
			_, _ = io.WriteString(w, `<ListVersionsResult><IsTruncated>false</IsTruncated>
<Version><Key>rehearsal.dump</Key><VersionId>v1</VersionId><LastModified>2026-12-26T10:00:00.000Z</LastModified><Size>5</Size></Version>
<Version><Key>rehearsal.dump</Key><VersionId>v2</VersionId><LastModified>2026-12-27T10:00:00.000Z</LastModified><Size>6</Size></Version>
<Version><Key>rehearsal.dump.old</Key><VersionId>v3</VersionId><LastModified>2026-12-28T10:00:00.000Z</LastModified><Size>7</Size></Version></ListVersionsResult>`)
		case r.URL.Query().Get("versionId") == "v2":
			w.Header().Set("X-Amz-Checksum-Sha256", "LPJNul+wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ=") // of hello
			if broken {
				_, _ = io.WriteString(w, "hellO")
				return
			}
			_, _ = io.WriteString(w, "hello")
		default:
			t.Errorf("an unexpected request: %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	t.Setenv("AWS_ENDPOINT_URL", srv.URL)

	ctx := t.Context()
	b, err := OpenBackups(ctx, settings, "backups")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Save(ctx, strings.NewReader("PGDMP")); err != nil || !bytes.Contains(saved, []byte("PGDMP")) {
		t.Errorf("Save() = %v, and sent %q", err, saved)
	}
	all, err := b.List(ctx)
	if err != nil || len(all) != 2 || all[0].ID != "v2" || all[0].Size != 6 {
		t.Fatalf("List() = %v, %v", all, err)
	}
	var out bytes.Buffer
	if err := b.Load(ctx, all[0], &out); err != nil || out.String() != "hello" {
		t.Errorf("Load() = %q, %v", &out, err)
	}
	broken = true
	if err := b.Load(ctx, all[0], io.Discard); err == nil {
		t.Error("it accepts a damaged backup")
	}
}
