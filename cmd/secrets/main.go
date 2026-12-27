// Command secrets keeps the secrets for development in AWS, and not in a file.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/aws"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
)

const usage = `usage: secrets <command>

Commands:
  run -- command ...   Run a command with the secrets as environment variables
  push NAME ...        Copy environment variables from this terminal to AWS
  remove NAME ...      Delete some from AWS
  list                 Show the names, but not the values

REHEARSAL_SECRET_ID names the secret, such as rehearsal/dev. Without it, "run" only
runs the command`

func main() {
	lifecycle.Main(func(ctx context.Context) error { return run(ctx, os.Args[1:], os.Stdout) })
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	id := os.Getenv(aws.SecretIDVariable)
	if args[0] == "run" {
		return runCommand(ctx, id, args[1:])
	}
	if id == "" {
		return errors.New("set " + aws.SecretIDVariable + ", for example to rehearsal/dev")
	}
	secrets, values, err := read(ctx, id)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		for _, name := range slices.Sorted(maps.Keys(values)) {
			_, _ = fmt.Fprintln(out, name)
		}
		return nil
	case "push":
		if err := push(values, args[1:]); err != nil {
			return err
		}
	case "remove":
		for _, name := range args[1:] {
			delete(values, name)
		}
	default:
		return errors.New(usage)
	}
	if err := secrets.Write(ctx, values); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%s now has: %s\n", id, strings.Join(slices.Sorted(maps.Keys(values)), ", "))
	return nil
}

func read(ctx context.Context, id string) (aws.Secrets, map[string]string, error) {
	settings := aws.FromEnv()
	if settings.Profile == "" { // the usual one could be the account of an employer
		return aws.Secrets{}, nil, errors.New("set REHEARSAL_AWS_PROFILE")
	}
	secrets, err := aws.OpenSecrets(ctx, settings, id)
	if err != nil {
		return aws.Secrets{}, nil, err
	}
	values, err := secrets.Read(ctx)
	return secrets, values, err
}

var variable = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// push checks everything first, so that it saves all of them or none.
func push(values map[string]string, names []string) error {
	if len(names) == 0 {
		return errors.New("no names given; run secrets push NAME")
	}
	for _, name := range names {
		if !variable.MatchString(name) { // it could be a value, so do not repeat it
			return errors.New("give the names of environment variables, and not their values")
		}
		value := os.Getenv(name)
		if value == "" {
			return fmt.Errorf("%s is empty in this terminal", name)
		}
		values[name] = value
	}
	return nil
}

func runCommand(ctx context.Context, id string, args []string) error {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return errors.New("no command given; run secrets run -- command")
	}
	if id != "" {
		_, values, err := read(ctx, id)
		if err != nil {
			return err
		}
		kept, err := aws.Fill(values)
		if err != nil {
			return err
		}
		if len(kept) > 0 {
			slices.Sort(kept)
			_, _ = fmt.Fprintf(os.Stderr, "Using your own values, and not those from %s: %s\n", id, strings.Join(kept, ", "))
		}
		if err := os.Unsetenv(aws.SecretIDVariable); err != nil { // the command need not ask again
			return fmt.Errorf("clean up: %w", err)
		}
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		return fmt.Errorf("find the command: %w", err)
	}
	// The command takes our place, so Ctrl+C and its exit code work as usual.
	return syscall.Exec(path, args, os.Environ()) //nolint:gosec // the user chooses the command
}
