package docker

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// Database is the name of the database inside every sandbox.
	Database = "rehearsal"
	// Migrator is the role that runs migrations. It is not a superuser, so the
	// SQL cannot read server files or start programs.
	Migrator = "migrator"

	superuser   = "postgres"
	socketDir   = "/var/run/postgresql"
	label       = "migration-rehearsal.sandbox"
	ownerLabel  = "migration-rehearsal.owner"
	folderLabel = "migration-rehearsal.folder"
	folderName  = "rehearsal-"
	cleanupTime = 30 * time.Second
)

// Options describe the sandbox to start.
type Options struct {
	PostgresVersion int           // major version, 14 to 17
	MaxLifetime     time.Duration // Docker deletes the sandbox after this, whatever happens to us
	MemoryBytes     int64
	CPUs            float64
	Owner           string // optional; RemoveLeftovers finds the sandbox by it
}

// DefaultOptions suit a laptop and a small server.
func DefaultOptions() Options {
	cpus := min(2, float64(runtime.NumCPU())) // Docker refuses more than the machine has
	return Options{PostgresVersion: 17, MaxLifetime: 30 * time.Minute, MemoryBytes: 2 << 30, CPUs: cpus}
}

func (o Options) validate() error {
	var errs []error
	if o.PostgresVersion < 14 || o.PostgresVersion > 17 {
		errs = append(errs, fmt.Errorf("postgres version must be 14 to 17, not %d", o.PostgresVersion))
	}
	if o.MaxLifetime < time.Second {
		errs = append(errs, errors.New("the maximum lifetime must be at least one second"))
	}
	if o.MemoryBytes < 256<<20 {
		errs = append(errs, errors.New("a sandbox needs at least 256 MB of memory"))
	}
	if o.CPUs <= 0 {
		errs = append(errs, errors.New("a sandbox needs some CPU"))
	}
	// Postgres refuses to run as root, and the sandbox runs as the current user.
	if os.Getuid() == 0 {
		errs = append(errs, errors.New("start sandboxes as a normal user, not as root"))
	}
	return errors.Join(errs...)
}

// Sandbox is one running, isolated PostgreSQL server.
type Sandbox struct {
	ContainerID string
	AdminURL    string // superuser; for our own measurements only
	MigratorURL string // for the migration and the simulated traffic

	engine *Engine
	dir    string // private folder on this machine that holds the socket
}

// Start creates a sandbox and waits until it accepts queries. If anything goes
// wrong, or ctx ends, it removes whatever it had created.
//
// The container has no network at all. We reach it through a Unix socket in a
// folder that only the current user can open.
func Start(ctx context.Context, engine *Engine, opts Options) (_ *Sandbox, err error) {
	if err := opts.validate(); err != nil {
		return nil, fmt.Errorf("invalid sandbox options: %w", err)
	}
	tag := strconv.Itoa(opts.PostgresVersion)
	if err := engine.pull(ctx, "postgres", tag); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", folderName)
	if err != nil {
		return nil, fmt.Errorf("create a folder for the socket: %w", err)
	}
	s := &Sandbox{engine: engine, dir: dir}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.Close(ctx))
		}
	}()

	// Postgres opens up its socket folder, so it gets one inside our private one.
	sockets := filepath.Join(dir, "socket")
	if err := os.Mkdir(sockets, 0o700); err != nil {
		return nil, fmt.Errorf("create a folder for the socket: %w", err)
	}
	password := rand.Text()
	s.AdminURL = socketURL(sockets, superuser, password)

	var created struct{ ID string }
	spec := containerSpec("postgres:"+tag, dir, sockets, password, opts)
	// If this call were cancelled halfway, Docker could keep a container whose ID
	// we never learned. So it always finishes, and the next call notices ctx.
	createCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTime)
	defer cancel()
	if err := engine.call(createCtx, http.MethodPost, "/containers/create", nil, spec, &created); err != nil {
		return nil, fmt.Errorf("create the sandbox: %w", err)
	}
	s.ContainerID = created.ID
	if err := engine.call(ctx, http.MethodPost, "/containers/"+s.ContainerID+"/start", nil, nil, nil); err != nil {
		return nil, fmt.Errorf("start the sandbox: %w", err)
	}

	conn, err := s.waitUntilReady(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close(ctx) }()
	migratorPassword := rand.Text()
	if err := createMigrator(ctx, conn, migratorPassword); err != nil {
		return nil, err
	}
	s.MigratorURL = socketURL(sockets, Migrator, migratorPassword)
	return s, nil
}

// Close destroys the sandbox and its data. It is safe to call more than once,
// and it still works when ctx has already ended.
func (s *Sandbox) Close(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTime)
	defer cancel()
	var errs []error
	if s.ContainerID != "" {
		if err := s.engine.remove(ctx, s.ContainerID); err != nil {
			errs = append(errs, fmt.Errorf("remove the sandbox: %w", err))
		}
	}
	if s.dir != "" {
		if err := os.RemoveAll(s.dir); err != nil {
			errs = append(errs, fmt.Errorf("remove the socket folder: %w", err))
		}
	}
	return errors.Join(errs...)
}

// RemoveLeftovers removes the sandboxes that this owner started and never closed,
// because it crashed. Those of other owners are left alone. It returns their number.
func RemoveLeftovers(ctx context.Context, engine *Engine, owner string) (int, error) {
	filters, err := json.Marshal(map[string][]string{"label": {ownerLabel + "=" + owner}})
	if err != nil {
		return 0, fmt.Errorf("prepare docker request: %w", err)
	}
	var found []struct {
		ID     string
		Labels map[string]string
	}
	query := url.Values{"all": {"1"}, "filters": {string(filters)}}
	if err := engine.call(ctx, http.MethodGet, "/containers/json", query, nil, &found); err != nil {
		return 0, fmt.Errorf("look for old sandboxes: %w", err)
	}
	var errs []error
	for _, c := range found {
		s := Sandbox{ContainerID: c.ID, engine: engine}
		// A label is only text, so make sure that it names a folder of ours.
		dir := filepath.Clean(c.Labels[folderLabel])
		if filepath.Dir(dir) == filepath.Clean(os.TempDir()) && strings.HasPrefix(filepath.Base(dir), folderName) {
			s.dir = dir
		}
		errs = append(errs, s.Close(ctx))
	}
	return len(found), errors.Join(errs...)
}

// containerSpec is the request body for Docker's "create container" call.
func containerSpec(image, dir, sockets, password string, opts Options) map[string]any {
	lifetime := strconv.Itoa(int(opts.MaxLifetime.Seconds()))
	return map[string]any{
		"Image": image,
		"User":  fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		// timeout is the safety net: it stops Postgres even if this program has
		// crashed, and AutoRemove then deletes the container and its data. INT asks
		// Postgres to drop its connections and stop at once.
		"Entrypoint": []string{"timeout", "--signal=INT", "--kill-after=10", lifetime, "docker-entrypoint.sh"},
		// Without fsync, a busy disk cannot make every write pause. That would look
		// like a lock, and nobody needs this data after a crash.
		"Cmd": []string{"postgres", "-c", "listen_addresses=127.0.0.1", "-c", "max_connections=300", "-c", "fsync=off"},
		"Env": []string{
			"POSTGRES_PASSWORD=" + password,
			"POSTGRES_DB=" + Database,
			"POSTGRES_INITDB_ARGS=--auth-local=scram-sha-256",
			"PGDATA=/var/lib/postgresql/data/pgdata",
		},
		"Labels": map[string]string{label: "true", ownerLabel: opts.Owner, folderLabel: dir},
		"HostConfig": map[string]any{
			"AutoRemove":     true,
			"NetworkMode":    "none",
			"Binds":          []string{sockets + ":" + socketDir},
			"ReadonlyRootfs": true,
			"Tmpfs":          map[string]string{"/tmp": "size=64m"},
			"CapDrop":        []string{"ALL"},
			"SecurityOpt":    []string{"no-new-privileges"},
			"Memory":         opts.MemoryBytes,
			"MemorySwap":     opts.MemoryBytes, // the same number means no swap
			"NanoCpus":       int64(opts.CPUs * 1e9),
			"PidsLimit":      512,
			"ShmSize":        256 << 20,
		},
	}
}

func socketURL(sockets, user, password string) string {
	u := url.URL{
		Scheme: "postgres", User: url.UserPassword(user, password), Path: "/" + Database,
		RawQuery: url.Values{"host": {sockets}}.Encode(),
	}
	return u.String()
}

// waitUntilReady connects as soon as the real server is up.
//
// The Postgres image first starts a temporary server to set itself up, and that
// one answers on the same socket. It has no listen_addresses, so we can tell.
func (s *Sandbox) waitUntilReady(ctx context.Context) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var last error
	for {
		conn, err := pgx.Connect(ctx, s.AdminURL)
		if err == nil {
			var addresses string
			err = conn.QueryRow(ctx, "SHOW listen_addresses").Scan(&addresses)
			if err == nil && addresses != "" {
				return conn, nil
			}
			_ = conn.Close(ctx)
		}
		if err != nil && ctx.Err() == nil {
			last = err
		}
		if err := s.engine.call(ctx, http.MethodGet, "/containers/"+s.ContainerID+"/json", nil, nil, nil); hasStatus(err, http.StatusNotFound) {
			return nil, fmt.Errorf("the sandbox stopped before it was ready: %w", last)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("the sandbox did not become ready: %w", errors.Join(ctx.Err(), last))
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func createMigrator(ctx context.Context, conn *pgx.Conn, password string) error {
	// CREATE ROLE takes no parameters, so Postgres itself quotes the password.
	var create string
	err := conn.QueryRow(ctx, "SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', $1::text, $2::text)", Migrator, password).Scan(&create)
	if err != nil {
		return fmt.Errorf("prepare the migrator role: %w", err)
	}
	for _, sql := range []string{create, "ALTER DATABASE " + Database + " OWNER TO " + Migrator} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			return fmt.Errorf("create the migrator role: %w", err)
		}
	}
	return nil
}
