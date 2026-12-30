// Package verdict decides whether a migration is safe, and explains why.
package verdict

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
)

// Level says how bad something is.
type Level int

// The levels, from harmless to bad. A Note is advice, and leaves the verdict Safe.
const (
	Safe Level = iota
	Note
	Risky
	Dangerous
)

func (l Level) String() string { return [...]string{"SAFE", "NOTE", "RISKY", "DANGEROUS"}[l] }

// Finding is one reason for the verdict.
type Finding struct {
	Level Level
	Step  int // index in Result.Steps, or -1 if it is about the whole migration
	Text  string
}

// Impact is what the users of one operation noticed.
type Impact struct {
	traffic.Operation
	Before traffic.Stats
	During traffic.Stats // Requests is 0 if the migration was too quick to meet any
	Broken int           // requests that failed since the migration started
	// Troubles are the times in which these requests waited or failed.
	Troubles []Trouble
}

// Report is the answer to "can I run this in production?".
type Report struct {
	Level    Level
	Findings []Finding // the worst first
	Impact   []Impact
}

const many = 1000 // rows that make a step slow on a big table

// Limits say how long others may wait.
type Limits struct {
	Risky     time.Duration
	Dangerous time.Duration
}

// DefaultLimits are when people notice, and when they leave.
func DefaultLimits() Limits { return Limits{Risky: 200 * time.Millisecond, Dangerous: time.Second} }

// Judge looks at the migration, and at the traffic that ran at the same time.
func Judge(result runner.Result, trafficStarted time.Time, samples []traffic.Sample, limits Limits) Report {
	var report Report
	if result.Problem != "" && result.SlowQuery > 0 && result.GaveUp() {
		report.add(Risky, len(result.Steps)-1, "This gives up, because the slow query is still using the table. That protects the others, but the migration is not done: "+
			"the statements before this one stay, unless they are in the same transaction. Try again until it works.")
	} else if result.Problem != "" {
		// It stops at the first problem, so that is the last step.
		report.add(Dangerous, len(result.Steps)-1, "The migration fails: %s%s", result.Problem, wrongSchema(result.Problem))
	}
	report.judgeQueue(result, limits)
	report.judgeLocks(result, limits)
	report.judgeChanges(result.Steps, limits)
	report.judgeTraffic(samples, result.Start.Sub(trafficStarted), result)

	slices.SortStableFunc(report.Findings, func(a, b Finding) int { return int(b.Level - a.Level) })
	if len(report.Findings) > 0 && report.Findings[0].Level > Note {
		report.Level = report.Findings[0].Level
	}
	return report
}

// wrongSchema explains the usual reason for some errors. They end with the code of
// PostgreSQL in brackets.
func wrongSchema(problem string) string {
	for _, code := range []string{"42P07", "42701", "42710", "42P06", "42723"} {
		if strings.HasSuffix(problem, "("+code+")") {
			return ". The schema seems to contain this migration already. Use one from before it."
		}
	}
	for _, code := range []string{"42P01", "42703", "42704", "3F000"} {
		if strings.HasSuffix(problem, "("+code+")") {
			return ". If it should exist, the schema may be too old. Use a newer one."
		}
	}
	return ""
}

func (r *Report) add(level Level, step int, format string, args ...any) {
	r.Findings = append(r.Findings, Finding{level, step, fmt.Sprintf(format, args...)})
}

// judgeLocks looks for locks that stop others. A short one is fine, unless it
// lasts while the migration works through many rows. Then its length depends on
// the size of the table, and the rehearsal may be much kinder than production.
func (r *Report) judgeLocks(result runner.Result, limits Limits) {
	steps := result.Steps
	patient := -1 // a step that could wait for its lock forever
	for i, step := range steps {
		for _, lock := range step.Locks {
			if !lock.Mode.BlocksWrites() {
				continue
			}
			if !step.LockTimeout && patient < 0 && result.SlowQuery == 0 {
				patient = i
			}
			stops := "writes to " + lock.Table
			if lock.Mode.BlocksReads() {
				stops = "reads and writes on " + lock.Table
			}
			held := lock.For
			if result.SlowQuery > 0 && step.QueuedFor == lock.Table {
				held -= min(held, step.Queued) // judgeQueue has said this already
			}
			took := round(held)
			culprit, table := slowWork(steps, i, step.At+lock.For, lock.Table)
			switch {
			case culprit == i:
				r.add(Dangerous, i, "This stops %s while it goes through the rows of %s. It took %s here, and takes longer as the table grows.",
					stops, table, took)
			case culprit > i:
				r.add(Dangerous, i, "This stops %s until the transaction ends. Meanwhile, line %d goes through the rows of %s. It took %s here, and takes longer as the table grows.",
					stops, steps[culprit].Line, table, took)
			case held >= limits.Dangerous:
				r.add(Dangerous, i, "This stops %s for %s. The limit is %s.", stops, took, limits.Dangerous)
			case held >= limits.Risky:
				r.add(Risky, i, "This stops %s for %s. The limit is %s.", stops, took, limits.Risky)
			}
		}
	}
	if patient >= 0 {
		r.add(Note, patient, "No lock_timeout is set. If a slow query is using the table, this waits for it, and everyone else waits behind this. "+
			"With SET lock_timeout = '2s' at the top, the migration gives up instead, and you can try again.")
	}
}

// judgeQueue looks for statements that waited for the slow query. Everyone who comes
// later waits behind them, however quick they are.
func (r *Report) judgeQueue(result runner.Result, limits Limits) {
	if result.SlowQuery == 0 {
		return
	}
	for i, step := range result.Steps {
		at := slices.IndexFunc(step.Locks, func(l runner.Lock) bool { return l.Table == step.QueuedFor && l.Mode.BlocksWrites() })
		if at < 0 || step.Queued < limits.Risky {
			continue
		}
		level := Risky
		if step.Queued >= limits.Dangerous {
			level = Dangerous
		}
		who := "everyone who wants to change " + step.QueuedFor
		if step.Locks[at].Mode.BlocksReads() {
			who = "everyone who needs " + step.QueuedFor
		}
		text := fmt.Sprintf("This waited %s for a slow query on %s, and %s waited behind it.", round(step.Queued), step.QueuedFor, who)
		if !step.LockTimeout && !result.GaveUp() {
			text += fmt.Sprintf(" Its own work took only %s. In production, the wait lasts as long as the slowest query on the table.", round(max(step.Took-step.Queued, time.Millisecond)))
		}
		r.add(level, i, "%s", text)
	}
}

// Blocked returns the longest time for which others could not write to a table.
func Blocked(steps []runner.Step) time.Duration {
	var longest time.Duration
	for _, step := range steps {
		for _, lock := range step.Locks {
			if lock.Mode.BlocksWrites() {
				longest = max(longest, lock.For)
			}
		}
	}
	return longest
}

// BlocksForLong reports whether the migration goes through many rows while others
// cannot write. Then they wait longer if the table is larger.
func BlocksForLong(steps []runner.Step) bool {
	for i, step := range steps {
		for _, lock := range step.Locks {
			if culprit, _ := slowWork(steps, i, step.At+lock.For, lock.Table); lock.Mode.BlocksWrites() && culprit >= 0 {
				return true
			}
		}
	}
	return false
}

// slowWork finds the first step from i on that goes through many rows before end.
// If it does so in several tables, it names the preferred one.
func slowWork(steps []runner.Step, i int, end time.Duration, preferred string) (step int, table string) {
	for j := i; j < len(steps) && (j == i || steps[j].At < end); j++ {
		for _, work := range steps[j].Work {
			if work.Read >= many && (table == "" || work.Table == preferred) {
				table = work.Table
			}
		}
		if table != "" {
			return j, table
		}
	}
	return -1, ""
}

// judgeChanges looks for rows that stay locked until the end of a transaction.
func (r *Report) judgeChanges(steps []runner.Step, limits Limits) {
	for i, step := range steps {
		var waited time.Duration
		for _, wait := range step.Waits {
			if wait.Mode == 0 {
				waited = max(waited, wait.Longest)
			}
		}
		level := Risky
		if waited >= limits.Dangerous {
			level = Dangerous
		}
		found := false
		for _, work := range step.Work {
			if work.Changed < many {
				continue
			}
			found = true
			text := fmt.Sprintf("This changes %d rows of %s at once. Anyone who wants to change one of them waits until the transaction ends.", work.Changed, work.Table)
			if waited > 0 {
				text += fmt.Sprintf(" The longest wait was %s.", round(waited))
			}
			r.add(level, i, "%s", text)
		}
		if !found && waited >= limits.Risky {
			r.add(level, i, "Requests waited up to %s for rows that the migration had changed.", round(waited))
		}
	}
}

// judgeTraffic compares the requests before the migration with those after its
// start, which counts from the start of the traffic.
func (r *Report) judgeTraffic(samples []traffic.Sample, start time.Duration, result runner.Result) {
	var before, during []traffic.Sample
	var problems []string // the texts of the errors, in order
	broken := map[string][]string{}
	culprits := map[string]int{} // for each text, the step that caused it
	failures := map[traffic.Operation]int{}
	brokenBefore := map[traffic.Operation]bool{}
	for _, s := range samples {
		early := s.At+s.Took < start
		if s.Err != "" && early {
			brokenBefore[s.Operation] = true
		}
		if s.Err != "" && !early && !brokenBefore[s.Operation] {
			failures[s.Operation]++
			name := string(s.Kind) + " " + s.Table
			if broken[s.Err] == nil {
				problems = append(problems, s.Err)
				culprits[s.Err] = whoBroke(result.Steps, s.Table, s.At+s.Took-start)
			}
			if !slices.Contains(broken[s.Err], name) {
				broken[s.Err] = append(broken[s.Err], name)
			}
		}
		switch {
		case early:
			before = append(before, s)
		case s.At < start+result.Took:
			during = append(during, s)
		}
	}
	for _, problem := range problems {
		slices.Sort(broken[problem])
		r.add(Dangerous, culprits[problem], "Requests that worked before now fail (%s): %s", strings.Join(broken[problem], ", "), problem)
	}

	byOperation := map[traffic.Operation][]traffic.Sample{}
	for _, s := range samples {
		byOperation[s.Operation] = append(byOperation[s.Operation], s)
	}
	affected := map[traffic.Operation]traffic.Stats{}
	for _, s := range traffic.Summarize(during) {
		affected[s.Operation] = s
	}
	for _, s := range traffic.Summarize(before) {
		r.Impact = append(r.Impact, Impact{
			Operation: s.Operation, Before: s, During: affected[s.Operation], Broken: failures[s.Operation],
			Troubles: findTroubles(byOperation[s.Operation], start),
		})
	}
}

// whoBroke finds the step after which the requests to a table fail. A step that
// changes a table must lock it completely first. It returns -1 if there is none.
func whoBroke(steps []runner.Step, table string, when time.Duration) int {
	culprit := -1
	for i, step := range steps {
		changes := slices.ContainsFunc(step.Locks, func(l runner.Lock) bool { return l.Table == table && l.Mode.BlocksReads() })
		if changes && step.At <= when {
			culprit = i
		}
	}
	return culprit
}

func round(d time.Duration) time.Duration {
	if d > time.Second {
		return d.Round(10 * time.Millisecond)
	}
	return d.Round(time.Millisecond)
}
