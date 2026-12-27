// Package rehearsal holds the rules for what may be rehearsed.
package rehearsal

import (
	"errors"
	"fmt"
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
	Rows            int64 // in each table
	TrafficRate     int   // requests per second
	OneTransaction  bool
	Safer           bool // rehearse a safer version too, if this one is not safe
	TwoSizes        bool // run it with fewer rows too, to see how the times grow
}

// DefaultSettings are used for everything that the user leaves out.
func DefaultSettings() Settings {
	return Settings{PostgresVersion: 17, Rows: 100_000, TrafficRate: 200, Safer: true}
}

// Spec is what a user asks us to rehearse.
type Spec struct {
	Name         string
	SchemaSQL    string // the schema before the migration
	MigrationSQL string
	Settings     Settings
}

// Rehearsal is one request, and what became of it.
type Rehearsal struct {
	Spec
	ID        string
	OrgID     string // the organization that owns it
	CreatedBy string // the ID of a user; empty in old ones
	Status    Status
	Verdict   Verdict // empty until there is a report
	Problem   string  // why there is no report, if it failed
	// LongestWaitMs is from the report. It is 0 if the migration was too quick to
	// meet any request.
	LongestWaitMs float64
	SaferOf       string // the ID of the original, if we wrote this one ourselves
	SaferID       string // the ID of the latest safer version, if there is one
	CreatedAt     time.Time
	StartedAt     *time.Time
	FinishedAt    *time.Time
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
	return &Rehearsal{Spec: spec, ID: id, OrgID: r.OrgID, CreatedBy: r.CreatedBy, Status: Queued, SaferOf: r.ID, CreatedAt: now.UTC()}
}

// Hint is a remark about a migration that somebody is still writing.
type Hint struct {
	Note
	Mistake bool // PostgreSQL would refuse this
}

// Filter chooses rehearsals from a list. An empty field allows everything.
type Filter struct {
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
	maxTraffic   = 1000
)

// TooLong reports whether a migration is larger than we accept.
func TooLong(migration string) bool { return len(migration) > maxMigration }

// Validate reports every problem at once, in words that suit the user.
func (s Spec) Validate() error {
	var errs []error
	check := func(ok bool, format string, args ...any) {
		if !ok {
			errs = append(errs, fmt.Errorf(format, args...))
		}
	}
	check(strings.TrimSpace(s.Name) != "", "Give the rehearsal a name.")
	check(utf8.RuneCountInString(s.Name) <= maxName, "The name can have at most %d characters.", maxName)
	check(strings.TrimSpace(s.SchemaSQL) != "", "The schema is empty.")
	check(len(s.SchemaSQL) <= maxSchema, "The schema can have at most %d MB.", maxSchema>>20)
	check(strings.TrimSpace(s.MigrationSQL) != "", "The migration is empty.")
	check(!TooLong(s.MigrationSQL), "The migration can have at most %d MB.", maxMigration>>20)
	// PostgreSQL cannot store this character.
	check(!strings.Contains(s.Name+s.SchemaSQL+s.MigrationSQL, "\x00"), "The text contains a zero byte.")

	set := s.Settings
	check(set.PostgresVersion >= 14 && set.PostgresVersion <= 17, "Choose PostgreSQL 14, 15, 16 or 17.")
	check(set.Rows >= 1 && set.Rows <= maxRows, "Choose between 1 and %d rows.", maxRows)
	check(set.TrafficRate >= 1 && set.TrafficRate <= maxTraffic, "Choose between 1 and %d requests per second.", maxTraffic)
	return errors.Join(errs...)
}
