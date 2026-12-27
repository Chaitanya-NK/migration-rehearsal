package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/pullrequest"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

// check rehearses files on the server. Its exit code tells a CI job whether to go on.
func check(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	project := flags.String("project", "", "name of the project (required)")
	name := flags.String("name", "", "name of the rehearsal (default: from the file)")
	failOn := flags.String("fail-on", "dangerous", "the first verdict that is an error: risky or dangerous")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 0 || *project == "" || (*failOn != "risky" && *failOn != "dangerous") {
		return errors.New("usage: rehearse check --project name [--fail-on risky] first.sql [second.sql ...]")
	}
	var files []pullrequest.File
	for _, path := range flags.Args() {
		sql, err := os.ReadFile(path) //nolint:gosec // the user names the files
		if err != nil {
			return fmt.Errorf("read the migration: %w", err)
		}
		files = append(files, pullrequest.File{Path: path, SQL: string(sql)})
	}
	migration := pullrequest.Combine(files)
	if *name == "" {
		*name = migration.Name
	}
	client, id, err := connect(ctx, *project)
	if err != nil {
		return err
	}
	request := apiclient.NewRehearsal{Name: *name, ProjectId: &id, MigrationSql: migration.SQL}
	if migration.NoTransaction {
		off := false
		request.Settings = &apiclient.RehearsalSettings{OneTransaction: &off}
	}
	created, err := client.CreateRehearsalWithResponse(ctx, request)
	if err != nil {
		return fmt.Errorf("reach the server: %w", err)
	}
	if created.JSON201 == nil {
		return refusal(created.Status(), created.ApplicationproblemJSONDefault)
	}
	_, _ = fmt.Fprintf(out, "Rehearsing %s in %s.\n", *name, *project)
	done, err := wait(ctx, client, created.JSON201.Id)
	if err != nil {
		return err
	}
	if done.Verdict == nil {
		problem := "it was cancelled"
		if done.Problem != nil {
			problem = *done.Problem
		}
		return errors.New("there is no result: " + problem)
	}
	report, err := client.GetReportWithResponse(ctx, done.Id)
	if err != nil {
		return fmt.Errorf("reach the server: %w", err)
	}
	if report.JSON200 == nil {
		return refusal(report.Status(), report.ApplicationproblemJSONDefault)
	}
	printRemote(out, *report.JSON200, migration.Sections)
	if *done.Verdict == "dangerous" || (*done.Verdict == "risky" && *failOn == "risky") {
		return fmt.Errorf("this migration is %s", *done.Verdict)
	}
	return nil
}

const askEvery = 2 * time.Second

// wait returns the rehearsal when it is over. If somebody stops us, it cancels it.
func wait(ctx context.Context, client *apiclient.ClientWithResponses, id uuid.UUID) (*apiclient.Rehearsal, error) {
	for failures := 0; ; {
		res, err := client.GetRehearsalWithResponse(ctx, id)
		switch {
		case ctx.Err() != nil:
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, err := client.CancelRehearsalWithResponse(last, id)
			return nil, errors.Join(ctx.Err(), err)
		case err == nil && res.JSON200 != nil && res.JSON200.FinishedAt != nil:
			return res.JSON200, nil
		case err == nil && res.JSON200 != nil:
			failures = 0
		default: // the server may just be starting again
			if err == nil {
				err = refusal(res.Status(), res.ApplicationproblemJSONDefault)
			}
			if failures++; failures == 10 {
				return nil, err
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(askEvery):
		}
	}
}

func printRemote(out io.Writer, report apiclient.Report, sections []pullrequest.Section) {
	_, _ = fmt.Fprintf(out, "\nVERDICT: %s\n", strings.ToUpper(string(report.Verdict)))
	for _, f := range report.Findings {
		_, _ = fmt.Fprintf(out, "\n  %s", strings.ToUpper(string(f.Level)))
		if f.Statement > 0 && f.Statement <= len(report.Statements) {
			if file, line := pullrequest.Locate(sections, report.Statements[f.Statement-1].Line); line > 0 {
				_, _ = fmt.Fprintf(out, "  %s:%d", file, line)
			}
		}
		_, _ = fmt.Fprintf(out, "\n  %s\n", f.Text)
	}
	if report.Safer != nil && report.Safer.Sql != "" {
		_, _ = fmt.Fprintf(out, "\nSAFER VERSION\n\n%s\n", strings.TrimSpace(report.Safer.Sql))
	}
}

// uploadSchema gives a project a newer schema.
func uploadSchema(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("schema", flag.ContinueOnError)
	project := flags.String("project", "", "name of the project (required)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || *project == "" {
		return errors.New("usage: rehearse schema --project name schema.sql")
	}
	sql, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		return fmt.Errorf("read the schema: %w", err)
	}
	client, id, err := connect(ctx, *project)
	if err != nil {
		return err
	}
	res, err := client.UploadSchemaWithResponse(ctx, id, apiclient.SchemaUpload{Sql: string(sql)})
	if err != nil {
		return fmt.Errorf("reach the server: %w", err)
	}
	if res.JSON200 == nil {
		return refusal(res.Status(), res.ApplicationproblemJSONDefault)
	}
	s := res.JSON200.Schemas[0]
	_, _ = fmt.Fprintf(out, "%s uses schema version %d, with %d tables.\n", *project, s.Number, s.Tables)
	return nil
}

// connect prepares a client with the token, and finds the project.
func connect(ctx context.Context, project string) (*apiclient.ClientWithResponses, uuid.UUID, error) {
	token, server := os.Getenv("REHEARSAL_TOKEN"), serverURL()
	if token == "" {
		return nil, uuid.Nil, errors.New("set REHEARSAL_TOKEN to an API token from the console")
	}
	if !private(server) {
		return nil, uuid.Nil, fmt.Errorf("%s does not use HTTPS, so others could read the token", server)
	}
	client, err := apiclient.NewClientWithResponses(server,
		apiclient.WithHTTPClient(&http.Client{Timeout: time.Minute}),
		apiclient.WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+token)
			return nil
		}))
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("prepare client: %w", err)
	}
	res, err := client.ListProjectsWithResponse(ctx)
	if err != nil {
		return nil, uuid.Nil, fmt.Errorf("reach the server: %w", err)
	}
	if res.JSON200 == nil {
		return nil, uuid.Nil, refusal(res.Status(), res.ApplicationproblemJSONDefault)
	}
	for _, p := range res.JSON200.Items {
		if strings.EqualFold(p.Name, project) {
			return client, p.Id, nil
		}
	}
	return nil, uuid.Nil, fmt.Errorf("there is no project called %q", project)
}

// private reports whether nobody on the way can read what we send.
func private(server string) bool {
	u, err := url.Parse(server)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
}

func refusal(status string, problem *apiclient.Problem) error {
	if problem != nil && problem.Detail != nil {
		return errors.New(*problem.Detail)
	}
	return errors.New("the server answered " + status)
}
