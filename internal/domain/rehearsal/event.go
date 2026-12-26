package rehearsal

import "time"

// Stage is a part of a rehearsal. They always come in this order.
type Stage string

// The stages of a rehearsal.
const (
	StageSandbox   Stage = "sandbox"   // start an empty PostgreSQL
	StageData      Stage = "data"      // load the schema and fill the tables
	StageBaseline  Stage = "baseline"  // measure the traffic when nothing else happens
	StageMigration Stage = "migration" // run the migration
	StageRecovery  Stage = "recovery"  // watch the traffic settle
)

// Event is something that happened during a rehearsal. We send it to browsers as
// this JSON, so a change here must also be made in api/openapi.yaml.
type Event struct {
	ID      int64     `json:"id"` // later events have a higher one
	At      time.Time `json:"at"`
	Stage   Stage     `json:"stage"`
	Text    string    `json:"text"`              // a line for the log; empty if this is only about traffic
	Traffic *Traffic  `json:"traffic,omitempty"` // once a second while there is traffic
}

// Traffic describes the requests of the last second.
type Traffic struct {
	Answered  int     `json:"answered"`
	Failed    int     `json:"failed"`
	SlowestMs float64 `json:"slowestMs"`
	Stuck     []Stuck `json:"stuck"`
}

// Stuck is a kind of request that has been waiting for more than 100 ms.
type Stuck struct {
	Kind      string  `json:"kind"` // read or write
	Table     string  `json:"table"`
	Requests  int     `json:"requests"`
	LongestMs float64 `json:"longestMs"`
}

// Over reports whether nothing more will happen.
func (s Status) Over() bool { return s != Queued && s != Running }
