package result

import (
	"fmt"
	"strconv"

	"github.com/mika-rafie/alamino/internal/quality"
)

// score is one score of a measurement, as the body shows it.
type score struct {
	name string
	// value is the score, and false when it was not taken.
	value  func(quality.Scores) (float64, bool)
	format func(float64) string
	// worse is 1 when a higher score is worse, -1 when a lower one is, and
	// 0 for a count that says nothing good or bad by itself.
	worse int
}

// scores are the scores the body shows, in the order of the tools.
var scores = []score{
	{name: "Functions scored", value: count0(func(s quality.Scores) *int { return s.Functions }), format: whole},
	{name: "Worst CRAP score", value: real(func(s quality.Scores) *float64 { return s.CRAPWorst }), format: tenth, worse: 1},
	{name: fmt.Sprintf("Functions above CRAP %g", quality.CRAPLimit), value: count0(func(s quality.Scores) *int { return s.CRAPAbove }), format: whole, worse: 1},
	{name: "Pairs of functions alike", value: count0(func(s quality.Scores) *int { return s.Duplicates }), format: whole, worse: 1},
	{name: "Mutants killed", value: mutants(func(m quality.Mutation) int { return m.Killed }), format: whole},
	{name: "Mutants that lived", value: mutants(func(m quality.Mutation) int { return m.Survived }), format: whole},
	{name: "Coverage", value: real(func(s quality.Scores) *float64 { return s.Coverage }), format: share, worse: -1},
}

func count0(of func(quality.Scores) *int) func(quality.Scores) (float64, bool) {
	return func(s quality.Scores) (float64, bool) {
		if v := of(s); v != nil {
			return float64(*v), true
		}
		return 0, false
	}
}

func real(of func(quality.Scores) *float64) func(quality.Scores) (float64, bool) {
	return func(s quality.Scores) (float64, bool) {
		if v := of(s); v != nil {
			return *v, true
		}
		return 0, false
	}
}

func mutants(of func(quality.Mutation) int) func(quality.Scores) (float64, bool) {
	return func(s quality.Scores) (float64, bool) {
		if s.Mutation == nil {
			return 0, false
		}
		return float64(of(*s.Mutation)), true
	}
}

func whole(v float64) string { return strconv.Itoa(int(v)) }

func tenth(v float64) string { return fmt.Sprintf("%.1f", v) }

func share(v float64) string { return fmt.Sprintf("%.1f%%", v*100) }
