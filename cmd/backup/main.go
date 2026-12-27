// Command backup keeps copies of the database in S3.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/aws"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
)

const usage = `usage: backup <command>

Commands:
  create -- command ...         Save what a command writes, such as pg_dump --format=custom
  list                          Show all backups, the newest first
  restore NAME -- command ...   Give a backup to a command, such as pg_restore
                                NAME comes from the list, or is "latest"

BACKUP_BUCKET names the bucket in S3`

// name is the form of a time in the list, and also what restore accepts.
const name = "2006-01-02T15:04:05Z"

type store interface {
	Save(ctx context.Context, dump io.ReadSeeker) error
	List(ctx context.Context) ([]aws.Backup, error)
	Load(ctx context.Context, backup aws.Backup, w io.Writer) error
}

func main() {
	lifecycle.Main(func(ctx context.Context) error {
		if len(os.Args) < 2 {
			return errors.New(usage)
		}
		bucket := os.Getenv("BACKUP_BUCKET")
		if bucket == "" {
			return errors.New("set BACKUP_BUCKET. See docs/backups.md")
		}
		backups, err := aws.OpenBackups(ctx, aws.FromEnv(), bucket)
		if err != nil {
			return err
		}
		return run(ctx, backups, os.Args[1:], os.Stdout)
	})
}

func run(ctx context.Context, s store, args []string, out io.Writer) error {
	switch {
	case len(args) == 1 && args[0] == "list":
		return list(ctx, s, out)
	case len(args) > 2 && args[0] == "create" && args[1] == "--":
		return create(ctx, s, args[2:], out)
	case len(args) > 3 && args[0] == "restore" && args[2] == "--":
		return restore(ctx, s, args[1], args[3:], out)
	}
	return errors.New(usage)
}

func list(ctx context.Context, s store, out io.Writer) error {
	all, err := s.List(ctx)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		_, _ = fmt.Fprintln(out, "There are no backups yet.")
	}
	for _, b := range all {
		_, _ = fmt.Fprintf(out, "%s  %s\n", b.Made.Format(name), size(b.Size))
	}
	return nil
}

// create waits for the command to end before it uploads anything, so half a backup
// never looks like a whole one.
func create(ctx context.Context, s store, command []string, out io.Writer) error {
	file, remove, err := temporary()
	if err != nil {
		return err
	}
	defer remove()
	if err := execute(ctx, command, nil, file); err != nil {
		return err
	}
	bytes, err := check(file)
	if err != nil {
		return err
	}
	if err := s.Save(ctx, file); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Saved a backup of %s.\n", size(bytes))
	return nil
}

func restore(ctx context.Context, s store, wanted string, command []string, out io.Writer) error {
	all, err := s.List(ctx)
	if err != nil {
		return err
	}
	var found *aws.Backup
	for i, b := range all { // the newest first
		if wanted == "latest" || wanted == b.Made.Format(name) {
			found = &all[i]
			break
		}
	}
	if found == nil {
		return fmt.Errorf("there is no backup %q; look at the list", wanted)
	}
	file, remove, err := temporary()
	if err != nil {
		return err
	}
	defer remove()
	if err := s.Load(ctx, *found, file); err != nil {
		return err
	}
	if _, err := check(file); err != nil {
		return err
	}
	if err := execute(ctx, command, file, os.Stderr); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Restored the backup of %s.\n", found.Made.Format(name))
	return nil
}

// temporary makes a file that only we can read.
func temporary() (*os.File, func(), error) {
	file, err := os.CreateTemp("", "rehearsal-backup-")
	if err != nil {
		return nil, nil, err
	}
	return file, func() { _ = file.Close(); _ = os.Remove(file.Name()) }, nil
}

// check makes sure that a file is from pg_dump, and goes back to its start.
func check(file *os.File) (int64, error) {
	head := make([]byte, 5)
	if _, err := file.ReadAt(head, 0); err != nil || string(head) != "PGDMP" {
		return 0, errors.New("this is not a backup in the custom format of pg_dump")
	}
	bytes, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	_, err = file.Seek(0, io.SeekStart)
	return bytes, err
}

func execute(ctx context.Context, command []string, in io.Reader, out io.Writer) error {
	cmd := exec.CommandContext(ctx, command[0], command[1:]...) //nolint:gosec // the user chooses the command
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, os.Stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run %s: %w", command[0], err)
	}
	return nil
}

func size(bytes int64) string {
	if bytes < 1<<20 {
		return fmt.Sprintf("%d kB", (bytes+1023)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
}
