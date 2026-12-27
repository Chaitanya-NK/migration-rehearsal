package github

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/pullrequest"
)

// App reads repositories and writes checks, as our GitHub App. It implements
// app.CodeHost.
type App struct {
	ClientID string
	APIURL   string // https://api.github.com
	HTTP     *http.Client

	key    *rsa.PrivateKey
	mu     sync.Mutex
	tokens map[int64]installationToken
}

type installationToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

var _ app.CodeHost = (*App)(nil)

// NewApp returns an App for github.com. The key is the file that GitHub gave us.
func NewApp(clientID, privateKey string) (*App, error) {
	key, err := parseKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("read GITHUB_PRIVATE_KEY: %w", err)
	}
	return &App{
		ClientID: clientID, APIURL: "https://api.github.com", HTTP: &http.Client{Timeout: 20 * time.Second},
		key: key, tokens: map[int64]installationToken{},
	}, nil
}

// parseKey takes the content of the .pem file, or the same in base64, which fits on
// one line. It never puts the key itself into an error.
func parseKey(text string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		if plain, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text)); err == nil {
			block, _ = pem.Decode(plain)
		}
	}
	if block == nil {
		return nil, errors.New("it must be the content of the .pem file, not its name")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("the .pem file is damaged")
	}
	if key, ok := key.(*rsa.PrivateKey); ok {
		return key, nil
	}
	return nil, errors.New("the .pem file holds another kind of key")
}

// jwt proves for a few minutes that we are the app.
func (a *App) jwt(now time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{
		"iss": a.ClientID,
		"iat": now.Add(-time.Minute).Unix(), // our clock may be ahead
		"exp": now.Add(8 * time.Minute).Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("write the claims: %w", err)
	}
	part := base64.RawURLEncoding.EncodeToString
	text := part([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + part(claims)
	sum := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign the claims: %w", err)
	}
	return text + "." + part(signature), nil
}

// token returns a token for one installation. GitHub makes them for an hour.
func (a *App) token(ctx context.Context, installation int64) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.tokens[installation]; time.Until(t.ExpiresAt) > 5*time.Minute {
		return t.Token, nil
	}
	var t installationToken
	if err := a.asApp(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", installation), &t); err != nil {
		return "", fmt.Errorf("get a token: %w", err)
	}
	a.tokens[installation] = t
	return t.Token, nil
}

func (a *App) asApp(ctx context.Context, method, path string, out any) error {
	jwt, err := a.jwt(time.Now())
	if err != nil {
		return err
	}
	return a.call(ctx, method, path, jwt, nil, out)
}

func (a *App) as(ctx context.Context, installation int64, method, path string, in, out any) error {
	token, err := a.token(ctx, installation)
	if err != nil {
		return err
	}
	return a.call(ctx, method, path, token, in, out)
}

const maxAnswer = 32 << 20

// call sends one request. If out is a *string, it gets the answer as it is.
func (a *App) call(ctx context.Context, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		document, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("write the request to GitHub: %w", err)
		}
		body = bytes.NewReader(document)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.APIURL+path, body)
	if err != nil {
		return fmt.Errorf("prepare the request to GitHub: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if _, raw := out.(*string); raw {
		req.Header.Set("Accept", "application/vnd.github.raw+json")
	}
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := a.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("reach GitHub: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusBadRequest {
		return refused(res, method, path)
	}
	if text, raw := out.(*string); raw {
		content, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
		*text = string(content)
		if err != nil {
			return fmt.Errorf("read the answer of GitHub: %w", err)
		}
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(out); err != nil {
		return fmt.Errorf("understand GitHub: %w", err)
	}
	return nil
}

func refused(res *http.Response, method, path string) error {
	var problem struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&problem) // the status is enough
	err := fmt.Errorf("GitHub answered %s to %s %s: %s", res.Status, method, path, problem.Message)
	limited := res.Header.Get("X-RateLimit-Remaining") == "0" || res.Header.Get("Retry-After") != ""
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		if !limited {
			return errors.Join(app.ErrNoAccess, err)
		}
	}
	return err
}

// InstallURL is the page where people choose repositories.
func (a *App) InstallURL(ctx context.Context) (string, error) {
	var self struct {
		HTMLURL string `json:"html_url"`
	}
	if err := a.asApp(ctx, http.MethodGet, "/app", &self); err != nil {
		return "", err
	}
	return self.HTMLURL + "/installations/new", nil
}

const pageSize = 100

// Repositories lists what people have allowed the app to see.
func (a *App) Repositories(ctx context.Context) ([]project.Repository, error) {
	var installations []struct {
		ID          int64      `json:"id"`
		SuspendedAt *time.Time `json:"suspended_at"`
	}
	if err := a.asApp(ctx, http.MethodGet, "/app/installations?per_page=100", &installations); err != nil {
		return nil, err
	}
	var out []project.Repository
	for _, installation := range installations {
		if installation.SuspendedAt != nil {
			continue
		}
		for page := 1; ; page++ {
			var answer struct {
				Repositories []struct {
					ID       int64  `json:"id"`
					FullName string `json:"full_name"`
					Private  bool   `json:"private"`
					Archived bool   `json:"archived"`
				} `json:"repositories"`
			}
			if err := a.as(ctx, installation.ID, http.MethodGet, fmt.Sprintf("/installation/repositories?per_page=%d&page=%d", pageSize, page), nil, &answer); err != nil {
				return nil, err
			}
			for _, r := range answer.Repositories {
				if !r.Archived {
					out = append(out, project.Repository{ID: r.ID, InstallationID: installation.ID, Name: r.FullName, Private: r.Private})
				}
			}
			if len(answer.Repositories) < pageSize {
				break
			}
		}
	}
	return out, nil
}

// CanWrite asks GitHub, because our own roles say nothing about its repositories.
func (a *App) CanWrite(ctx context.Context, repo project.Repository, who account.Profile) (bool, error) {
	var answer struct {
		Permission string `json:"permission"`
		User       struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	err := a.as(ctx, repo.InstallationID, http.MethodGet, in(repo, "/collaborators/"+url.PathEscape(who.Login)+"/permission"), nil, &answer)
	if errors.Is(err, app.ErrNoAccess) { // also the answer for somebody whom GitHub does not know
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Somebody may have taken over the login of an account that has a new one.
	return (answer.Permission == "admin" || answer.Permission == "write") && answer.User.ID == who.GitHubID, nil
}

func in(repo project.Repository, path string) string { return "/repos/" + repo.Name + path }

// OpenPullRequests returns the hundred that changed last.
func (a *App) OpenPullRequests(ctx context.Context, repo project.Repository) ([]pullrequest.PullRequest, error) {
	var answer []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Head   struct {
			SHA  string `json:"sha"`
			Repo *struct {
				ID int64 `json:"id"`
			} `json:"repo"` // null if somebody has deleted the fork
		} `json:"head"`
	}
	if err := a.as(ctx, repo.InstallationID, http.MethodGet, in(repo, "/pulls?state=open&sort=updated&direction=desc&per_page=100"), nil, &answer); err != nil {
		return nil, err
	}
	out := make([]pullrequest.PullRequest, 0, len(answer))
	for _, pr := range answer {
		out = append(out, pullrequest.PullRequest{
			Number: pr.Number, Title: pr.Title, HeadSHA: pr.Head.SHA, Fork: pr.Head.Repo == nil || pr.Head.Repo.ID != repo.ID,
		})
	}
	return out, nil
}

// NewFiles returns what a pull request adds. GitHub lists at most 3000 files.
func (a *App) NewFiles(ctx context.Context, repo project.Repository, number int) ([]string, error) {
	var out []string
	for page := 1; ; page++ {
		var files []struct {
			Filename string `json:"filename"`
			Status   string `json:"status"`
		}
		if err := a.as(ctx, repo.InstallationID, http.MethodGet, in(repo, fmt.Sprintf("/pulls/%d/files?per_page=%d&page=%d", number, pageSize, page)), nil, &files); err != nil {
			return nil, err
		}
		for _, f := range files {
			if f.Status == "added" || f.Status == "copied" {
				out = append(out, f.Filename)
			}
		}
		if len(files) < pageSize {
			return out, nil
		}
	}
}

// ReadFile returns a file as it is in one commit.
func (a *App) ReadFile(ctx context.Context, repo project.Repository, path, commit string, limit int64) (string, error) {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	var content string
	err := a.as(ctx, repo.InstallationID, http.MethodGet, in(repo, "/contents/"+strings.Join(parts, "/")+"?ref="+url.QueryEscape(commit)), nil, &content)
	return content[:min(int64(len(content)), limit)], err
}

type checkRun struct {
	Name       string      `json:"name"`
	HeadSHA    string      `json:"head_sha,omitempty"` // only for a new one
	ExternalID string      `json:"external_id"`
	DetailsURL string      `json:"details_url,omitempty"`
	Status     string      `json:"status"`
	Conclusion string      `json:"conclusion,omitempty"`
	Output     checkOutput `json:"output"`
}

type checkOutput struct {
	Title       string       `json:"title"`
	Summary     string       `json:"summary"`
	Text        string       `json:"text,omitempty"`
	Annotations []annotation `json:"annotations,omitempty"`
}

type annotation struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Level     string `json:"annotation_level"`
	Title     string `json:"title"`
	Message   string `json:"message"`
}

// Report creates the check, or changes it if GitHub knows it already.
func (a *App) Report(ctx context.Context, check pullrequest.Check, result pullrequest.Result) (int64, error) {
	run := checkRun{
		Name: check.Name, ExternalID: check.ID, DetailsURL: result.URL,
		Output: checkOutput{Title: result.Title, Summary: result.Summary, Text: result.Text},
	}
	switch result.Conclusion {
	case pullrequest.Waiting:
		run.Status = "queued"
	case pullrequest.InProgress:
		run.Status = "in_progress"
	default:
		run.Status, run.Conclusion = "completed", string(result.Conclusion)
	}
	for _, r := range result.Remarks {
		level := "warning"
		if r.Dangerous {
			level = "failure"
		}
		run.Output.Annotations = append(run.Output.Annotations, annotation{
			Path: r.Path, StartLine: r.Line, EndLine: r.Line, Level: level, Title: r.Title, Message: r.Text,
		})
	}
	method, path := http.MethodPatch, "/check-runs/"+strconv.FormatInt(check.GitHubID, 10)
	if check.GitHubID == 0 {
		method, path, run.HeadSHA = http.MethodPost, "/check-runs", check.HeadSHA
	}
	var answer struct {
		ID int64 `json:"id"`
	}
	err := a.as(ctx, check.Connection.InstallationID, method, in(check.Connection.Repository, path), run, &answer)
	return answer.ID, err
}
