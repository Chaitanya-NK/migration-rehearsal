package seed

import (
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
)

// plan decides how many rows each table gets and how each column finds its value.
type plan struct {
	tables []*table
	rows   map[*table]int64
	caps   map[*table][]func() int64 // limits that uniqueness puts on the rows
}

func makePlan(tables []*table, rowsFor func(*table) int64) (*plan, error) {
	p := &plan{tables: tables, rows: map[*table]int64{}, caps: map[*table][]func() int64{}}
	for _, t := range tables {
		p.rows[t] = rowsFor(t)
	}
	var errs []error
	for _, t := range tables {
		if err := p.planTable(t); err != nil {
			errs = append(errs, fmt.Errorf("table %s: %w", t.label(), err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	if err := p.checkForeignKeys(); err != nil {
		return nil, err
	}

	// A small parent can limit its child, so repeat until nothing changes.
	for changed := true; changed; {
		changed = false
		for _, t := range tables {
			for _, limit := range p.caps[t] {
				if n := limit(); n < p.rows[t] {
					p.rows[t], changed = n, true
				}
			}
		}
	}
	return p, nil
}

// source is something that a unique key can draw different values from: a plain
// column, or a whole foreign key.
type source struct {
	columns []*column
	foreign bool
	size    func() int64
	use     func(position func(row string) string)
}

func (p *plan) planTable(t *table) error {
	sources := map[*column]*source{}
	for _, key := range t.foreign {
		if err := p.addForeignKey(t, key, sources); err != nil {
			return err
		}
	}
	for _, c := range t.columns {
		if sources[c] != nil || c.generated {
			continue
		}
		if _, size, ok := c.value("0"); ok {
			sources[c] = &source{
				columns: []*column{c},
				size:    func() int64 { return size },
				use: func(position func(string) string) {
					c.pick = func(row string) string { sql, _, _ := c.value(position(row)); return sql }
				},
			}
			continue
		}
		// We cannot invent a value. That only matters if the column needs one.
		if c.notNull && !c.defaulted {
			return fmt.Errorf("column %s has type %s, which is not supported yet", c.name, c.typ)
		}
	}

	settled := map[*source]bool{}
	var done [][]*column // sets of columns that already never repeat
	for _, unique := range t.uniques {
		if !slices.ContainsFunc(done, func(set []*column) bool { return containsAll(unique, set) }) {
			done = append(done, p.keepUnique(t, unique, sources, settled))
		}
	}
	for _, c := range t.columns {
		s := sources[c]
		if s == nil || settled[s] {
			continue
		}
		settled[s] = true
		seed := seedFor(t, c)
		s.use(func(row string) string { return scatter(row, seed) })
	}
	return nil
}

// addForeignKey makes the columns of a foreign key copy one row of the parent.
func (p *plan) addForeignKey(t *table, key foreignKey, sources map[*column]*source) error {
	taken := 0
	for _, c := range key.columns {
		if sources[c] != nil {
			taken++
		}
	}
	if taken > 0 {
		// Longer keys come first. With orders(tenant, customer) in place, a second
		// key on tenant alone already holds, as long as customers has it as well.
		if taken == len(key.columns) && p.follows(t, key) {
			return nil
		}
		return fmt.Errorf("column %s is part of two foreign keys that may disagree, which is not supported yet", key.columns[0].name)
	}
	p.caps[t] = append(p.caps[t], func() int64 {
		if p.rows[key.parent] == 0 {
			return 0 // there is nothing to point at
		}
		return endless
	})
	s := &source{
		columns: key.columns,
		foreign: true,
		size:    func() int64 { return p.rows[key.parent] },
		use: func(position func(string) string) {
			for i, c := range key.columns {
				target := key.targets[i]
				c.pick = func(row string) string {
					return target.pick(fmt.Sprintf("(1 + %s %% %d)", position(row), p.rows[key.parent]))
				}
			}
		},
	}
	for _, c := range key.columns {
		sources[c] = s
	}
	return nil
}

// follows reports whether key is guaranteed by a longer foreign key of t.
func (p *plan) follows(t *table, key foreignKey) bool {
	for _, longer := range t.foreign {
		if len(longer.columns) <= len(key.columns) {
			continue
		}
		var through []*column // the same columns, seen in the longer key's parent
		for _, c := range key.columns {
			if i := slices.Index(longer.columns, c); i >= 0 {
				through = append(through, longer.targets[i])
			}
		}
		for _, up := range longer.parent.foreign {
			if up.parent == key.parent && slices.Equal(up.columns, through) && slices.Equal(up.targets, key.targets) {
				return true
			}
		}
	}
	return false
}

// checkForeignKeys makes sure that every foreign key ends at a value we create.
func (p *plan) checkForeignKeys() error {
	targets := map[*column][]*column{}
	for _, t := range p.tables {
		for _, key := range t.foreign {
			for i, c := range key.columns {
				if key.targets[i].pick == nil {
					return fmt.Errorf("table %s: column %s points at %s.%s, whose values PostgreSQL makes itself, which is not supported yet",
						t.label(), c.name, key.parent.label(), key.targets[i].name)
				}
				targets[c] = append(targets[c], key.targets[i])
			}
		}
	}
	for _, t := range p.tables {
		for _, c := range t.columns {
			if circular(c, targets, nil) {
				return fmt.Errorf("table %s: the foreign key on %s leads back to itself, which is not supported yet", t.label(), c.name)
			}
		}
	}
	return nil
}

func circular(c *column, targets map[*column][]*column, path []*column) bool {
	if slices.Contains(path, c) {
		return true
	}
	path = append(slices.Clone(path), c)
	return slices.ContainsFunc(targets[c], func(next *column) bool { return circular(next, targets, path) })
}

// keepUnique gives the columns of a unique key values that never repeat together.
// It returns the columns that achieve this, which can be fewer than the key has.
func (p *plan) keepUnique(t *table, unique []*column, sources map[*column]*source, settled map[*source]bool) []*column {
	var free []*source
	for _, c := range unique {
		if s := sources[c]; s != nil && !settled[s] && !slices.Contains(free, s) {
			free = append(free, s)
		}
	}
	if len(free) == 0 {
		return unique // an expression or a default; Postgres will tell if it fails
	}

	// Best case: one column that has enough values to number the rows by itself.
	for _, s := range free {
		if !s.foreign && s.size() >= p.rows[t] {
			settled[s] = true
			s.use(func(row string) string { return "(" + row + " - 1)" })
			return s.columns
		}
	}

	// Otherwise count like an odometer: each member is a wheel, and the next wheel
	// moves on when the ones before it have gone round. Each wheel starts at a
	// different place, so that the pairs look mixed.
	var columns []*column
	for i, s := range free {
		settled[s] = true
		columns = append(columns, s.columns...)
		before, seed := free[:i], seedFor(t, s.columns[0])
		s.use(func(row string) string {
			if len(before) == 0 {
				return "(" + row + " - 1)"
			}
			n := combinations(before)
			start := scatter(fmt.Sprintf("(%s - 1) %% %d", row, n), seed)
			return fmt.Sprintf("((%s - 1) / %d + %s %% 1000000007)", row, n, start)
		})
	}
	p.caps[t] = append(p.caps[t], func() int64 { return combinations(free) })
	return columns
}

func containsAll(set, subset []*column) bool {
	return !slices.ContainsFunc(subset, func(c *column) bool { return !slices.Contains(set, c) })
}

func combinations(sources []*source) int64 {
	total := int64(1)
	for _, s := range sources {
		n := max(s.size(), 1)
		if total > endless/n {
			return endless
		}
		total *= n
	}
	return total
}

// scatter turns a row number into a position that looks random, but is the same
// on every run. That lets two sandboxes hold exactly the same data.
func scatter(row string, seed int64) string {
	return fmt.Sprintf("(hashint8extended(%s, %d) & %d)", row, seed, int64(endless))
}

func seedFor(t *table, c *column) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(t.name[0] + "." + t.name[1] + "." + c.name))
	return int64(h.Sum64() >> 1) // the shift makes it fit
}

// insert returns the statement that adds rows $1 to $2 of a table.
func insert(t *table) string {
	var names, values []string
	for _, c := range t.columns {
		if c.pick != nil {
			names = append(names, quote(c.name))
			values = append(values, "("+c.pick("i")+")::"+c.typ)
		}
	}
	if len(names) == 0 {
		return fmt.Sprintf("INSERT INTO %s SELECT FROM generate_series($1::bigint, $2::bigint) i", t.name.Sanitize())
	}
	return fmt.Sprintf("INSERT INTO %s (%s) OVERRIDING SYSTEM VALUE SELECT %s FROM generate_series($1::bigint, $2::bigint) i",
		t.name.Sanitize(), strings.Join(names, ", "), strings.Join(values, ", "))
}
