package store

import (
	"database/sql/driver"
	"math"
	"math/big"

	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterFunction("viewer_duration_sum", &sqlite.FunctionImpl{
		NArgs:         1,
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
	if seconds, ok := args[0].(int64); ok {
		s.total.Add(&s.total, s.value.SetInt64(seconds))
	}
	return nil
}

func (s *durationSum) WindowInverse(_ *sqlite.FunctionContext, args []driver.Value) error {
	if seconds, ok := args[0].(int64); ok {
		s.total.Sub(&s.total, s.value.SetInt64(seconds))
	}
	return nil
}

func (s *durationSum) WindowValue(*sqlite.FunctionContext) (driver.Value, error) {
	if !s.total.IsInt64() {
		return int64(math.MaxInt64), nil
	}
	return s.total.Int64(), nil
}

func (s *durationSum) Final(*sqlite.FunctionContext) {}
