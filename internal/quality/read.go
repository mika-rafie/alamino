package quality

import (
	"fmt"
)

// Function is one function crapper scored.
type Function struct {
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Complexity int    `json:"complexity"`
	// Coverage is the share of the function the tests ran, in percent, and
	// CRAP its score. Both are nil when crapper read no coverage.
	Coverage *float64 `json:"coverage"`
	CRAP     *float64 `json:"crap"`
}

// Duplicate is one pair of functions dryer found shaped alike.
type Duplicate struct {
	// Score is how alike they are, from 0 to 1.
	Score    float64 `json:"score"`
	Language string  `json:"language"`
	Left     Span    `json:"left"`
	Right    Span    `json:"right"`
}

// Span is a stretch of lines of a file.
type Span struct {
	File  string `json:"file"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// Form is one function mutator changed, and what came of its mutants.
type Form struct {
	// Source is the file, from the top of the repository.
	Source    string `json:"source"`
	Namespace string `json:"namespace"`
	ID        string `json:"id"`
	Line      int    `json:"line"`
	// Killed counts the mutants a test noticed, Survived those none did,
	// Uncovered the places no test runs, which mutator does not try.
	Killed    int `json:"killed"`
	Survived  int `json:"survived"`
	Uncovered int `json:"uncovered"`
}

// ReadCRAP reads .metrics/crap.edn.
func ReadCRAP(text []byte) ([]Function, error) {
	top, err := readMap(text)
	if err != nil {
		return nil, fmt.Errorf("crap.edn: %w", err)
	}
	entries, ok := top[Keyword("entries")].([]any)
	if !ok {
		return nil, fmt.Errorf("crap.edn: %w", errShape)
	}
	functions := []Function{}
	for _, item := range entries {
		entry, ok := item.(map[any]any)
		if !ok {
			return nil, fmt.Errorf("crap.edn: %w", errShape)
		}
		f := Function{
			Namespace: stringAt(entry, "namespace"), Name: stringAt(entry, "name"),
			Complexity: int(integer(entry, "complexity")),
			Coverage:   decimal(entry, "coverage"), CRAP: decimal(entry, "crap"),
		}
		functions = append(functions, f)
	}
	return functions, nil
}

// ReadDuplicates reads .metrics/dry.edn.
func ReadDuplicates(text []byte) ([]Duplicate, error) {
	top, err := readMap(text)
	if err != nil {
		return nil, fmt.Errorf("dry.edn: %w", err)
	}
	candidates, ok := top[Keyword("candidates")].([]any)
	if !ok {
		return nil, fmt.Errorf("dry.edn: %w", errShape)
	}
	found := []Duplicate{}
	for _, item := range candidates {
		candidate, ok := item.(map[any]any)
		if !ok {
			return nil, fmt.Errorf("dry.edn: %w", errShape)
		}
		d := Duplicate{Language: stringAt(candidate, "language"), Left: span(candidate, "left"), Right: span(candidate, "right")}
		if score := decimal(candidate, "score"); score != nil {
			d.Score = *score
		}
		found = append(found, d)
	}
	return found, nil
}

// ReadMutations reads one file of .metrics/mutate: the functions of one
// namespace mutator changed, as it left them after its last run.
func ReadMutations(text []byte) ([]Form, error) {
	top, err := readMap(text)
	if err != nil {
		return nil, fmt.Errorf("mutate: %w", err)
	}
	items, ok := top[Keyword("forms")].([]any)
	if !ok {
		return nil, fmt.Errorf("mutate: %w", errShape)
	}
	namespace, source := stringAt(top, "namespace"), stringAt(top, "source")
	forms := []Form{}
	for _, item := range items {
		form, ok := item.(map[any]any)
		if !ok {
			return nil, fmt.Errorf("mutate: %w", errShape)
		}
		f := Form{
			Source: stringAt(form, "file"), Namespace: namespace, ID: stringAt(form, "id"),
			Line:   int(integer(form, "line")),
			Killed: int(integer(form, "killed")), Survived: int(integer(form, "survived")),
			Uncovered: int(integer(form, "uncovered")),
		}
		if f.Source == "" {
			f.Source = source
		}
		forms = append(forms, f)
	}
	return forms, nil
}

func readMap(text []byte) (map[any]any, error) {
	value, err := readEDN(text)
	if err != nil {
		return nil, err
	}
	m, ok := value.(map[any]any)
	if !ok {
		return nil, errShape
	}
	return m, nil
}

// stringAt is the string under a key, or "".
func stringAt(m map[any]any, key string) string {
	s, _ := m[Keyword(key)].(string)
	return s
}

// integer is the whole number under a key, or 0.
func integer(m map[any]any, key string) int64 {
	switch v := m[Keyword(key)].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	}
	return 0
}

// decimal is the number under a key, or nil for nil or none.
func decimal(m map[any]any, key string) *float64 {
	switch v := m[Keyword(key)].(type) {
	case int64:
		f := float64(v)
		return &f
	case float64:
		return &v
	}
	return nil
}

func span(m map[any]any, key string) Span {
	inner, _ := m[Keyword(key)].(map[any]any)
	if inner == nil {
		return Span{}
	}
	return Span{File: stringAt(inner, "file"), Start: int(integer(inner, "start-line")), End: int(integer(inner, "end-line"))}
}
