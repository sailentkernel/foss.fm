package store

import (
	"database/sql/driver"
	"math"
	"math/big"

	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterFunction("viewer_duration_sum", &sqlite.FunctionImpl{
		NArgs:         2,
		Deterministic: true,
		MakeAggregate: func(sqlite.FunctionContext) (sqlite.AggregateFunction, error) {
			return &durationSum{}, nil
		},
	})
}

// Sum exactly and clamp at the API's int64 limit when returning the result.
type durationSum struct {
	total big.Int
	value big.Int
}

func (s *durationSum) Step(_ *sqlite.FunctionContext, args []driver.Value) error {
	s.total.Add(&s.total, s.milliseconds(args))
	return nil
}

func (s *durationSum) WindowInverse(_ *sqlite.FunctionContext, args []driver.Value) error {
	s.total.Sub(&s.total, s.milliseconds(args))
	return nil
}

func (s *durationSum) WindowValue(*sqlite.FunctionContext) (driver.Value, error) {
	s.value.Add(&s.total, big.NewInt(500))
	s.value.Quo(&s.value, big.NewInt(1000))
	if !s.value.IsInt64() {
		return int64(math.MaxInt64), nil
	}
	return s.value.Int64(), nil
}

func (s *durationSum) milliseconds(args []driver.Value) *big.Int {
	if ms, ok := args[1].(int64); ok {
		return s.value.SetInt64(ms)
	}
	seconds, _ := args[0].(int64)
	return s.value.Mul(s.value.SetInt64(seconds), big.NewInt(1000))
}

func (s *durationSum) Final(*sqlite.FunctionContext) {}

// Sum nonnegative seconds without overflowing an SQLite integer accumulator.
// Each half fits in 32 bits per row, so both sums fit in any supported history.
// The final cast saturates at int64 after adding the rounded millisecond remainder.
func sumWholeSecondsSQL(column string) string {
	return "cast(" + splitSecondsSumSQL(column) + " AS INTEGER)"
}

func summedDurationSQL(seconds, milliseconds string) string {
	return "cast(" + splitSecondsSumSQL(seconds) +
		" + (coalesce(sum(" + milliseconds + "), 0) + 500) / 1000 AS INTEGER)"
}

func splitSecondsSumSQL(column string) string {
	return "coalesce(sum(" + column + " >> 32), 0) * 4294967296 + coalesce(sum(" + column + " & 4294967295), 0)"
}
