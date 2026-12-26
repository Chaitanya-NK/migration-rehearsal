package seed

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const endless = math.MaxInt64

// Every type is a numbered list of values. value returns SQL for the value at
// position k, where k is itself SQL for a number from zero upwards. The list
// starts again after size values, so different positions below size always give
// different values. That is all we need to keep unique columns unique.
//
// ok is false for a type that we cannot invent values for.
func (c *column) value(k string) (sql string, size int64, ok bool) {
	at := func(n int64) string { return fmt.Sprintf("(%s %% %d)", k, n) }

	if c.choices != "" {
		return fmt.Sprintf("(%s)[1 + %s]", c.choices, at(c.choiceCount)), c.choiceCount, true
	}
	if c.element != "" {
		return c.array(k)
	}
	if c.enum > 0 {
		return fmt.Sprintf("(enum_range(NULL::%s))[1 + %s]", c.typ, at(c.enum)), c.enum, true
	}
	switch c.base {
	case "int2", "int4", "int8", "numeric", "float4", "float8", "money":
		low, high, step := c.limits()
		size := int64(math.Floor((high-low)/step+1e-9)) + 1
		if size < 1 {
			return "", 0, false
		}
		return fmt.Sprintf("%s + %s::numeric * %s", number(low), at(size), number(step)), size, true
	case "text", "varchar", "bpchar", "citext", "name":
		return c.text(k)
	case "uuid":
		return fmt.Sprintf("md5(%s::text)::uuid", k), endless, true
	case "bool":
		return at(2) + " = 0", 2, true
	case "timestamptz", "timestamp":
		const twoYears = 2 * 365 * 24 * 60 * 60
		return fmt.Sprintf("timestamp '2026-01-01' - %s * interval '1 second'", at(twoYears)), twoYears, true
	case "date":
		return fmt.Sprintf("date '2026-01-01' - %s::int", at(3650)), 3650, true
	case "time", "timetz":
		return fmt.Sprintf("time '00:00' + %s * interval '1 second'", at(86400)), 86400, true
	case "interval":
		return at(1_000_000) + " * interval '1 second'", 1_000_000, true
	case "json", "jsonb":
		return fmt.Sprintf("jsonb_build_object('sample', %s)", k), endless, true
	case "bytea":
		return fmt.Sprintf("decode(md5(%s::text), 'hex')", k), endless, true
	case "inet":
		return fmt.Sprintf("inet '10.0.0.0' + %s", at(1<<24)), 1 << 24, true
	default:
		return "", 0, false
	}
}

func (c *column) array(k string) (string, int64, bool) {
	item := column{name: c.name, base: c.element, typ: strings.TrimSuffix(c.typ, "[]"), enum: c.enum, modifier: c.modifier}
	sql, size, ok := item.value(k)
	return fmt.Sprintf("ARRAY[%s]::%s", sql, c.typ), size, ok
}

func (c *column) text(k string) (string, int64, bool) {
	length := int64(1 << 20)
	if c.modifier > 4 {
		length = int64(c.modifier - 4)
	}
	const digits = 19 // the longest that k can be
	prefix, suffix := c.name+"_", ""
	if strings.Contains(strings.ToLower(c.name), "email") {
		prefix, suffix = "user", "@example.com"
	}
	if int64(len(prefix)+len(suffix)+digits) <= length {
		return fmt.Sprintf("%s || %s || %s", literal(prefix), k, literal(suffix)), endless, true
	}
	width := min(length, 15) // 15 hex digits still fit in a bigint
	size := int64(1) << (4 * width)
	return fmt.Sprintf("lpad(to_hex(%s %% %d), %d, '0')", k, size, width), size, true
}

// step is the distance between two neighbouring numbers of this type.
func (c *column) step() float64 {
	switch c.base {
	case "int2", "int4", "int8":
		return 1
	case "numeric":
		if _, scale, ok := c.precision(); ok {
			return math.Pow10(-min(scale, 2))
		}
	}
	return 0.01
}

func (c *column) precision() (precision, scale int, ok bool) {
	if c.modifier < 4 {
		return 0, 0, false
	}
	m := int(c.modifier - 4)
	return m >> 16 & 0xffff, m & 0x7ff, true
}

func (c *column) limits() (low, high, step float64) {
	step = c.step()
	low = step
	switch c.base {
	case "int2":
		high = math.MaxInt16
	case "int4":
		high = math.MaxInt32
	case "int8":
		high = 1 << 53 // the largest whole number that stays exact here
	case "numeric":
		high = 1e9
		if p, s, ok := c.precision(); ok {
			high = min(high, math.Pow10(p-s)-step)
		}
	default:
		high = 1e6
	}
	if c.min != nil {
		low = *c.min
	}
	if c.max != nil {
		high = *c.max
	}
	return low, high, step
}

func number(f float64) string {
	return "(" + strconv.FormatFloat(f, 'f', -1, 64) + ")"
}

func literal(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
