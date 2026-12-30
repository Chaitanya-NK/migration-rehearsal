// Package rehearsal holds the rules for what may be rehearsed.
package rehearsal

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

// Status says how far a rehearsal has come.
type Status string

// The life of a rehearsal. Finished means that there is a report, whatever the
// verdict is. Failed means that we could not make one.
const (
	Queued    Status = "queued"
	Running   Status = "running"
	Finished  Status = "finished"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
)

// Settings describe the sandbox and the traffic.
type Settings struct {
	PostgresVersion int
	Rows            int64 // in each table; with TableSizes, the most in any table
	TrafficRate     int   // requests per second
	OneTransaction  bool
	Safer           bool // rehearse a safer version too, if this one is not safe
	TwoSizes        bool // run it with fewer rows too, to see how the times grow
	// A migration that makes others wait for this long is risky or dangerous.
	RiskyMs     int
	DangerousMs int
	// SlowQuerySeconds is how long somebody else runs a slow query on every table when
	// the migration starts. 0 means that nobody does.
	SlowQuerySeconds int
	// TableSizes is empty if every table gets the same number of rows.
	TableSizes TableSizes
}

// TableSizes are the rows of each table in production, by name. A table outside the
// public schema is called schema.table.
type TableSizes map[string]int64

// OrEmpty never returns nil, which would be null in JSON.
func (s TableSizes) OrEmpty() TableSizes {
	if s == nil {
		return TableSizes{}
	}
	return s
}

func (s TableSizes) validate(errs *problems) {
	errs.check(len(s) <= maxTables, "Send the sizes of at most %d tables.", maxTables)
	for name, rows := range s {
		// Two names of at most 63 bytes, and a point.
		good := name != "" && len(name) <= 127 && !strings.Contains(name, "\x00")
		errs.check(good, "The table sizes contain a name that PostgreSQL does not allow: %.150q.", name)
		errs.check(rows >= 0, "The table %q cannot have fewer than 0 rows.", name)
		if !good || rows < 0 {
			return // one example is enough
		}
	}
}

// MaxSlowQuery is shorter than the time after which a waiting request fails.
const MaxSlowQuery = 25 * time.Second

// DefaultSettings are used for everything that the user leaves out.
func DefaultSettings() Settings {
	return Settings{PostgresVersion: 17, Rows: 100_000, TrafficRate: 200, Safer: true, RiskyMs: 200, DangerousMs: 1000}
}

// Spec is what a user asks us to rehearse.
type Spec struct {
	Name         string
	SchemaSQL    string // the schema before the migration
	MigrationSQL string
	Settings     Settings
}

// Same reports whether both ask for exactly the same thing.
func (s Spec) Same(other Spec) bool {
	s.Settings.TableSizes, other.Settings.TableSizes = s.Settings.TableSizes.OrEmpty(), other.Settings.TableSizes.OrEmpty()
	return reflect.DeepEqual(s, other)
}

// Rehearsal is one request, and what became of it.
type Rehearsal struct {
	Spec
	ID        string
	OrgID     string // the organization that owns it
	CreatedBy string // the ID of a user; empty in old ones
	ProjectID string // empty if it belongs to no project
	Project   string // the name of the project; only when reading
	// PullRequest is where the migration comes from; only when reading. It is nil if
	// somebody started the rehearsal by hand.
	PullRequest *PullRequest
	Status      Status
	Verdict     Verdict // empty until there is a report
	Problem     string  // why there is no report, if it failed
	// LongestWaitMs is from the report. It is 0 if the migration was too quick to
	// meet any request.
	LongestWaitMs float64
	SaferOf       string // the ID of the original, if we wrote this one ourselves
	SaferID       string // the ID of the latest safer version, if there is one
	CreatedAt     time.Time
	StartedAt     *time.Time
	FinishedAt    *time.Time
}

// PullRequest is one at GitHub.
type PullRequest struct {
	Repository string // such as asha/storefront
	Number     int
	Title      string
}

// SaferVersion returns the rehearsal of the safer version in a report, with the
// same data and traffic. It returns nil if the report has none.
func (r Rehearsal) SaferVersion(report Report, id string, now time.Time) *Rehearsal {
	if report.Safer == nil || report.Safer.SQL == "" || r.SaferOf != "" {
		return nil
	}
	spec := r.Spec
	spec.MigrationSQL = report.Safer.SQL
	spec.Settings.OneTransaction = false // it would bring the long locks back
	spec.Settings.Safer = false
	return &Rehearsal{
		Spec: spec, ID: id, OrgID: r.OrgID, CreatedBy: r.CreatedBy, ProjectID: r.ProjectID, Project: r.Project,
		Status: Queued, SaferOf: r.ID, CreatedAt: now.UTC(),
	}
}

// Hint is a remark about a migration that somebody is still writing.
type Hint struct {
	Note
	Mistake bool // PostgreSQL would refuse this
}

// Filter chooses rehearsals from a list. An empty field allows everything.
type Filter struct {
	Project string // the ID of a project
	Search  string // part of the name
	Verdict Verdict
	Before  string // the ID of a rehearsal; only older ones match
}

// Stats sum up the last days.
type Stats struct {
	Total           int
	Dangerous       int
	LongestWaitMs   float64
	LongestWaitName string        // the rehearsal with the longest wait
	MedianTime      time.Duration // from start to report
	PerDay          []int         // the last one is today
}

const (
	maxName      = 100
	maxSchema    = 20 << 20
	maxMigration = 1 << 20
	maxRows      = 5_000_000
	maxTables    = 5000
	maxTraffic   = 1000
	minLimitMs   = 10 // less is only noise
	maxLimitMs   = 600_000
)

// TooLong reports whether a migration is larger than we accept.
func TooLong(migration string) bool { return len(migration) > maxMigration }

// Validate reports every problem at once, in words that suit the user.
func (s Spec) Validate() error {
	var errs problems
	errs.check(strings.TrimSpace(s.Name) != "", "Give the rehearsal a name.")
	errs.check(utf8.RuneCountInString(s.Name) <= maxName, "The name can have at most %d characters.", maxName)
	errs.check(strings.TrimSpace(s.MigrationSQL) != "", "The migration is empty.")
	errs.check(!TooLong(s.MigrationSQL), "The migration can have at most %d MB.", maxMigration>>20)
	// PostgreSQL cannot store this character.
	errs.check(!strings.Contains(s.Name+s.MigrationSQL, "\x00"), "The text contains a zero byte.")
	return errors.Join(errors.Join(errs...), ValidateSchema(s.SchemaSQL), s.Settings.Validate())
}

// ValidateSchema checks the size of a schema, but not its SQL.
func ValidateSchema(sql string) error {
	var errs problems
	errs.check(strings.TrimSpace(sql) != "", "The schema is empty.")
	errs.check(len(sql) <= maxSchema, "The schema can have at most %d MB.", maxSchema>>20)
	errs.check(!strings.Contains(sql, "\x00"), "The schema contains a zero byte.")
	return errors.Join(errs...)
}

// Validate reports every problem at once.
func (s Settings) Validate() error {
	var errs problems
	errs.check(s.PostgresVersion >= 14 && s.PostgresVersion <= 17, "Choose PostgreSQL 14, 15, 16 or 17.")
	errs.check(s.Rows >= 1 && s.Rows <= maxRows, "Choose between 1 and %d rows.", maxRows)
	errs.check(s.TrafficRate >= 1 && s.TrafficRate <= maxTraffic, "Choose between 1 and %d requests per second.", maxTraffic)
	errs.check(s.RiskyMs >= minLimitMs && s.DangerousMs <= maxLimitMs, "Choose limits between %d and %d milliseconds.", minLimitMs, maxLimitMs)
	errs.check(s.SlowQuerySeconds >= 0 && s.SlowQuerySeconds <= int(MaxSlowQuery.Seconds()), "The slow query can take at most %.0f seconds.", MaxSlowQuery.Seconds())
	s.TableSizes.validate(&errs)
	errs.check(s.RiskyMs <= s.DangerousMs, "The limit for Dangerous cannot be below the one for Risky.")
	return errors.Join(errs...)
}

type problems []error

func (p *problems) check(ok bool, format string, args ...any) {
	if !ok {
		*p = append(*p, fmt.Errorf(format, args...))
	}
}
