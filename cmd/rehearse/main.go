// Command rehearse is the command-line client.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

const usage = `Usage: rehearse <command>

Commands:
  run       Rehearse a migration under traffic, and say whether it is safe
  check     Rehearse migrations on the server, and fail if they are dangerous
  schema    Upload the schema of a project to the server
  sandbox   Start a throwaway PostgreSQL to explore, until you press Ctrl+C
  status    Show whether the service is working
  version   Print the version of this program

Set REHEARSAL_URL to choose the server (default http://localhost:8080). The commands
check and schema also need REHEARSAL_TOKEN, which you create in the console.`

func main() {
	lifecycle.Main(func(ctx context.Context) error { return run(ctx, os.Args[1:], os.Stdout) })
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(`no command given; run "rehearse help"`)
	}
	switch args[0] {
	case "version":
		_, err := fmt.Fprintln(out, buildinfo.Version)
		return err
	case "run":
		return rehearse(ctx, args[1:], out)
	case "check":
		return check(ctx, args[1:], out)
	case "schema":
		return uploadSchema(ctx, args[1:], out)
	case "sandbox":
		return sandbox(ctx, args[1:], out)
	case "status":
		return status(ctx, args[1:], out)
	case "help", "-h", "--help":
		_, err := fmt.Fprintln(out, usage)
		return err
	default:
		return fmt.Errorf(`unknown command %q; run "rehearse help"`, args[0])
	}
}

func serverURL() string {
	if server := os.Getenv("REHEARSAL_URL"); server != "" {
		return server
	}
	return "http://localhost:8080"
}

func status(ctx context.Context, args []string, out io.Writer) error {
	server := serverURL()
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.StringVar(&server, "url", server, "server address")
	if err := flags.Parse(args); err != nil {
		return err
	}

	client, err := apiclient.NewClientWithResponses(server, apiclient.WithHTTPClient(&http.Client{Timeout: 10 * time.Second}))
	if err != nil {
		return fmt.Errorf("prepare client: %w", err)
	}
	res, err := client.GetSystemStatusWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("reach the server: %w", err)
	}
	if res.JSON200 == nil {
		return fmt.Errorf("the server answered %s", res.Status())
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(w, "service\t%s\tversion %s\n", res.JSON200.State, res.JSON200.Version)
	for _, c := range res.JSON200.Components {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", c.Name, c.State, c.Detail)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if res.JSON200.State != "up" {
		return errors.New("the service is not fully working")
	}
	return nil
}
