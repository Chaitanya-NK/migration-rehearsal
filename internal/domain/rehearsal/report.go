package rehearsal

// Verdict is the short answer.
type Verdict string

// The possible verdicts.
const (
	VerdictSafe      Verdict = "safe"
	VerdictRisky     Verdict = "risky"
	VerdictDangerous Verdict = "dangerous"
)

// Report is what a rehearsal found. We store it as JSON, and the API returns the
// same JSON, so a change here must also be made in api/openapi.yaml.
type Report struct {
	Verdict    Verdict           `json:"verdict"`
	Findings   []Finding         `json:"findings"`
	Statements []StatementReport `json:"statements"`
	Requests   []RequestReport   `json:"requests"`
	Tables     []TableReport     `json:"tables"`
	// SlowQueryMs is how long somebody else's slow query ran, counted from the start of
	// the migration. It is missing if there was none.
	SlowQueryMs float64 `json:"slowQueryMs,omitempty"`
	// Safer is missing if the migration is safe or does not work.
	Safer *Safer `json:"safer,omitempty"`
	// Growth is missing if there was only one size.
	Growth *Growth `json:"growth,omitempty"`
}

// Growth says how the times grow with the table.
type Growth struct {
	Table                 string  `json:"table,omitempty"`    // whose rows these are; missing if all tables have the same number
	SmallerRows           int64   `json:"smallerRows"`        // the size of the other run
	Rows                  int64   `json:"rows"`               // the size that this report is about
	RealRows              int64   `json:"realRows,omitempty"` // in production
	BlockedMs             float64 `json:"blockedMs"`          // the longest time in which others could not write
	MigrationMs           float64 `json:"migrationMs"`
	BlockedMsPerMillion   float64 `json:"blockedMsPerMillion"` // for a million more rows; 0 if it stays the same
	MigrationMsPerMillion float64 `json:"migrationMsPerMillion"`
}

// Safer is what we suggest to do instead.
type Safer struct {
	SQL     string `json:"sql"`     // empty if we could not write a safer version
	Changes []Note `json:"changes"` // what is different
	Advice  []Note `json:"advice"`  // what only a person can solve
}

// Note is about one line of the original migration, or about all of it if Line is 0.
type Note struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

// LongestWaitMs is the slowest request during the migration.
func (r Report) LongestWaitMs() float64 {
	longest := 0.0
	for _, q := range r.Requests {
		longest = max(longest, q.SlowestMs)
	}
	return longest
}

// Finding is one reason for the verdict. Its level is a verdict or "note".
type Finding struct {
	Level     string `json:"level"`
	Statement int    `json:"statement"` // position in Statements, from 1; 0 if it is about all of them
	Text      string `json:"text"`
}

// StatementReport is what one statement did.
type StatementReport struct {
	SQL       string       `json:"sql"`
	Line      int          `json:"line"`      // in the migration file; 0 if we added it
	StartedMs float64      `json:"startedMs"` // since the start of the migration
	TookMs    float64      `json:"tookMs"`
	QueuedMs  float64      `json:"queuedMs"` // the part of TookMs that it waited for a lock itself
	Locks     []LockReport `json:"locks"`
	Waits     []WaitReport `json:"waits"`
}

// LockReport is the strongest lock that a statement took on a table.
type LockReport struct {
	Table        string  `json:"table"`
	Mode         string  `json:"mode"`
	BlocksReads  bool    `json:"blocksReads"`
	BlocksWrites bool    `json:"blocksWrites"`
	HeldMs       float64 `json:"heldMs"`
}

// WaitReport is a group of requests that waited for a statement.
type WaitReport struct {
	Table     string  `json:"table"`
	For       string  `json:"for"` // the lock that they wanted, or "a row"
	LongestMs float64 `json:"longestMs"`
}

// RequestReport compares one kind of request before and during the migration.
type RequestReport struct {
	Kind      string  `json:"kind"` // read or write
	Table     string  `json:"table"`
	UsualMs   float64 `json:"usualMs"`   // 99 of 100 were faster than this before the migration
	SlowestMs float64 `json:"slowestMs"` // during the migration; 0 if it was too quick to meet any
	Failed    int     `json:"failed"`
	// Troubles is empty in reports from before we measured it.
	Troubles []Trouble `json:"troubles"`
}

// Trouble is a time in which these requests waited or failed.
type Trouble struct {
	Kind      string  `json:"kind"`   // waited or failed
	FromMs    float64 `json:"fromMs"` // since the start of the migration; can be negative
	ToMs      float64 `json:"toMs"`
	Requests  int     `json:"requests"`
	LongestMs float64 `json:"longestMs"`
}

// TableReport is a table that we filled.
type TableReport struct {
	Name string `json:"name"`
	Rows int64  `json:"rows"`
	// RealRows is how many it has in production. It is missing if nobody told us.
	RealRows int64 `json:"realRows,omitempty"`
}

// UnusableError means that this schema or migration cannot be rehearsed. The
// text is for the user, and trying again will not help.
type UnusableError struct{ Text string }

func (e *UnusableError) Error() string { return e.Text }
