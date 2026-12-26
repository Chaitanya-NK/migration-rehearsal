// Package docker runs throwaway PostgreSQL servers on the local Docker engine.
package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultHost = "unix:///var/run/docker.sock"
	apiVersion  = "/v1.44" // understood by Docker 25 and newer
)

// Engine is a small client for the few Docker calls that a sandbox needs.
type Engine struct{ http *http.Client }

// NewEngine prepares a client for the engine at DOCKER_HOST, or at the default
// socket. It does not connect yet.
func NewEngine() (*Engine, error) {
	host := os.Getenv("DOCKER_HOST")
	if host == "" {
		host = defaultHost
	}
	socket, ok := strings.CutPrefix(host, "unix://")
	if !ok {
		return nil, fmt.Errorf("DOCKER_HOST must start with unix://, not %q", host)
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}
	return &Engine{http: &http.Client{Transport: &http.Transport{DialContext: dial}}}, nil
}

// Ping checks that the engine answers and is new enough.
func (e *Engine) Ping(ctx context.Context) error {
	return e.call(ctx, http.MethodGet, "/version", nil, nil, nil)
}

// apiError is an answer from the engine that reports a failure.
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return fmt.Sprintf("docker: %s (%d)", e.Message, e.Status) }

func hasStatus(err error, status int) bool {
	var e *apiError
	return errors.As(err, &e) && e.Status == status
}

// call sends in as JSON and decodes the answer into out. Both may be nil.
func (e *Engine) call(ctx context.Context, method, path string, query url.Values, in, out any) error {
	body, err := e.open(ctx, method, path, query, in)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(body).Decode(out); err != nil {
		return fmt.Errorf("read docker's answer: %w", err)
	}
	return nil
}

// open is like call, but leaves the answer open for the caller to read.
func (e *Engine) open(ctx context.Context, method, path string, query url.Values, in any) (io.ReadCloser, error) {
	var payload bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&payload).Encode(in); err != nil {
			return nil, fmt.Errorf("encode docker request: %w", err)
		}
	}
	// The host name is ignored, because every call goes through the socket.
	target := "http://docker" + apiVersion + path + "?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, target, &payload)
	if err != nil {
		return nil, fmt.Errorf("prepare docker request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := e.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach docker: %w", err)
	}
	if res.StatusCode < http.StatusBadRequest {
		return res.Body, nil
	}
	defer func() { _ = res.Body.Close() }()
	problem := apiError{Status: res.StatusCode, Message: res.Status}
	var answer struct{ Message string }
	if json.NewDecoder(res.Body).Decode(&answer) == nil && answer.Message != "" {
		problem.Message = answer.Message
	}
	return nil, &problem
}

// pull downloads an image, unless it is already there.
func (e *Engine) pull(ctx context.Context, name, tag string) error {
	err := e.call(ctx, http.MethodGet, "/images/"+name+":"+tag+"/json", nil, nil, nil)
	if !hasStatus(err, http.StatusNotFound) {
		return err
	}
	progress, err := e.open(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {name}, "tag": {tag}}, nil)
	if err != nil {
		return fmt.Errorf("download %s:%s: %w", name, tag, err)
	}
	defer func() { _ = progress.Close() }()

	// Docker answers 200 at once, and reports a failure inside the stream.
	for lines := json.NewDecoder(progress); ; {
		var line struct{ Error string }
		switch err := lines.Decode(&line); {
		case errors.Is(err, io.EOF):
			return nil
		case err != nil:
			return fmt.Errorf("download %s:%s: %w", name, tag, err)
		case line.Error != "":
			return fmt.Errorf("download %s:%s: %s", name, tag, line.Error)
		}
	}
}

// remove deletes a container and its data. One that is already gone is fine.
func (e *Engine) remove(ctx context.Context, id string) error {
	query := url.Values{"force": {"1"}, "v": {"1"}}
	for {
		err := e.call(ctx, http.MethodDelete, "/containers/"+id, query, nil, nil)
		if err == nil || hasStatus(err, http.StatusNotFound) {
			return nil
		}
		// Docker may be deleting it already. Wait until it says "not found".
		if !hasStatus(err, http.StatusConflict) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for docker to remove %s: %w", id, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}
