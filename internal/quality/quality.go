// Package quality reads what the quality tools write and turns it into the
// scores of one measurement: the CRAP scores of crapper, the duplicates of
// dryer, the mutants of mutator and the coverage reports of the tests. It
// reads text and runs nothing; internal/core runs the tools and gives it
// what they wrote.
package quality

import (
	"cmp"
	"slices"
)

// CRAPLimit is the CRAP score above which a function is counted as one to
// fix, as crap4j counts it.
const CRAPLimit = 10.0

// Mutation is what came of the mutants of the functions a measurement
// changed.
type Mutation struct {
	Killed    int `json:"killed"`
	Survived  int `json:"survived"`
	Uncovered int `json:"uncovered"`
}

// Scores are the numbers of one measurement. A score a tool did not take,
// because it did not run or did not pass, is nil and never a zero, which
// would read as a clean project.
type Scores struct {
	// Functions counts the functions crapper scored, CRAPWorst is the worst
	// CRAP score among them, nil also when none had one, and CRAPAbove
	// counts those above CRAPLimit.
	Functions *int     `json:"functions"`
	CRAPWorst *float64 `json:"crapWorst"`
	CRAPAbove *int     `json:"crapAbove"`
	// Duplicates counts the pairs of functions dryer found alike.
	Duplicates *int `json:"duplicates"`
	// Mutation is nil when no mutation ran or passed.
	Mutation *Mutation `json:"mutation"`
	// Coverage is the share of the measured code the tests ran, from 0 to
	// 1: statements for Go, lines for the other languages. It is nil when
	// no report named a measured file.
	Coverage *float64 `json:"coverage"`
	Covered  Count    `json:"covered"`
}

// Score works out the scores. functions, duplicates and forms are each nil
// when the tool that finds them did not run or did not pass, and coverage
// holds the count of each measured file a report named.
func Score(functions []Function, duplicates []Duplicate, forms []Form, coverage map[string]Count) Scores {
	var s Scores
	if functions != nil {
		count, above := len(functions), 0
		for _, f := range functions {
			if f.CRAP == nil {
				continue
			}
			if s.CRAPWorst == nil || *f.CRAP > *s.CRAPWorst {
				worst := *f.CRAP
				s.CRAPWorst = &worst
			}
			if *f.CRAP > CRAPLimit {
				above++
			}
		}
		s.Functions, s.CRAPAbove = &count, &above
	}
	if duplicates != nil {
		count := len(duplicates)
		s.Duplicates = &count
	}
	if forms != nil {
		s.Mutation = &Mutation{}
		for _, f := range forms {
			s.Mutation.Killed += f.Killed
			s.Mutation.Survived += f.Survived
			s.Mutation.Uncovered += f.Uncovered
		}
	}
	for _, c := range coverage {
		s.Covered = s.Covered.Add(c)
	}
	if s.Covered.Total > 0 {
		share := float64(s.Covered.Covered) / float64(s.Covered.Total)
		s.Coverage = &share
	}
	return s
}

// Worst returns at most n functions, the worst CRAP score first, then the
// most complex, in an order that does not depend on the order given.
func Worst(functions []Function, n int) []Function {
	sorted := slices.Clone(functions)
	slices.SortFunc(sorted, func(a, b Function) int {
		return cmp.Or(
			-cmp.Compare(crapOf(a), crapOf(b)),
			-cmp.Compare(a.Complexity, b.Complexity),
			cmp.Compare(a.Namespace, b.Namespace),
			cmp.Compare(a.Name, b.Name),
		)
	})
	return sorted[:min(n, len(sorted))]
}

func crapOf(f Function) float64 {
	if f.CRAP == nil {
		return -1
	}
	return *f.CRAP
}

// Alike returns at most n duplicates, the most alike first, in an order that
// does not depend on the order given.
func Alike(duplicates []Duplicate, n int) []Duplicate {
	sorted := slices.Clone(duplicates)
	slices.SortFunc(sorted, func(a, b Duplicate) int {
		return cmp.Or(
			-cmp.Compare(a.Score, b.Score),
			cmp.Compare(a.Left.File, b.Left.File), cmp.Compare(a.Left.Start, b.Left.Start),
			cmp.Compare(a.Right.File, b.Right.File), cmp.Compare(a.Right.Start, b.Right.Start),
		)
	})
	return sorted[:min(n, len(sorted))]
}
