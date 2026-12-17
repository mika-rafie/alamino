// Package title is the convention a project's pull request titles follow.
//
// The title of a pull request becomes the subject of its squash commit, and
// some projects decide what to deploy from that subject, by a prefix such as
// "backend:". A conventional-commit title would deploy nothing there, so the
// convention is stored with each project and read from its own history.
package title

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// Kind is the shape of a title.
type Kind string

const (
	// Conventional is a conventional commit: "type(scope): summary".
	Conventional Kind = "conventional"
	// Prefix is "area: summary", where the area is one of the project's own.
	Prefix Kind = "prefix"
)

// Convention is the title convention of one project.
type Convention struct {
	Kind Kind `json:"kind"`
	// Prefixes are the areas a Prefix title starts with, the most used first.
	// It is empty for a conventional project.
	Prefixes []string `json:"prefixes"`
}

// Default is the convention of a project whose history says nothing else.
func Default() Convention {
	return Convention{Kind: Conventional, Prefixes: []string{}}
}

// conventionalTypes are the types of a conventional commit.
var conventionalTypes = []string{"feat", "fix", "docs", "style", "refactor", "perf", "test", "build", "ci", "chore", "revert"}

// lead is how a subject of either convention starts: a word, an optional
// scope, an optional "!", a colon and a space.
var lead = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_./-]*)(\([^)]*\))?!?: \S`)

// prefixForm is what a prefix must look like to be stored.
var prefixForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./-]*$`)

const (
	// minSubjects is the least history a convention is read from.
	minSubjects = 5
	// minUses is how often a word must lead a subject to be one of the
	// project's prefixes, so that a single odd commit adds none.
	minUses = 2
	// maxPrefixes and maxPrefixLength bound what a person can store.
	maxPrefixes     = 50
	maxPrefixLength = 40
)

// Detect reads the convention from the subjects of a project's recent
// commits.
//
// A project follows the prefix convention when at least half of the subjects
// start with a word and a colon, and more of those words are the project's
// own than are conventional-commit types. Its prefixes are then every leading
// word used at least twice, including a word such as "docs" that is also a
// conventional type, because the project uses it as an area. Anything else,
// and a history too short to tell, is conventional.
func Detect(subjects []string) Convention {
	if len(subjects) < minSubjects {
		return Default()
	}
	uses := map[string]int{}
	var led, conventional int
	for _, subject := range subjects {
		found := lead.FindStringSubmatch(subject)
		if found == nil {
			continue
		}
		led++
		uses[found[1]]++
		if slices.Contains(conventionalTypes, found[1]) {
			conventional++
		}
	}
	own := led - conventional
	if led*2 < len(subjects) || own <= conventional {
		return Default()
	}

	var prefixes []string
	for word, n := range uses {
		if n >= minUses {
			prefixes = append(prefixes, word)
		}
	}
	if len(prefixes) == 0 {
		return Default()
	}
	slices.SortFunc(prefixes, func(a, b string) int {
		return cmp.Or(cmp.Compare(uses[b], uses[a]), cmp.Compare(a, b))
	})
	if len(prefixes) > maxPrefixes {
		prefixes = prefixes[:maxPrefixes]
	}
	return Convention{Kind: Prefix, Prefixes: prefixes}
}

// Checked returns the convention in the form it is stored in, or says what is
// wrong with it. A conventional project keeps no prefix, and a prefix project
// needs at least one.
func (c Convention) Checked() (Convention, error) {
	switch c.Kind {
	case Conventional:
		if len(c.Prefixes) > 0 {
			return Convention{}, errors.New("a conventional title takes no prefix")
		}
		return Default(), nil
	case Prefix:
		if len(c.Prefixes) == 0 {
			return Convention{}, errors.New("a prefix title needs at least one prefix")
		}
		if len(c.Prefixes) > maxPrefixes {
			return Convention{}, fmt.Errorf("a project keeps at most %d prefixes", maxPrefixes)
		}
		var prefixes []string
		for _, prefix := range c.Prefixes {
			if len(prefix) > maxPrefixLength || !prefixForm.MatchString(prefix) {
				return Convention{}, fmt.Errorf("%q is not a prefix: use letters, digits and . _ / -, at most %d of them", prefix, maxPrefixLength)
			}
			if !slices.Contains(prefixes, prefix) {
				prefixes = append(prefixes, prefix)
			}
		}
		return Convention{Kind: Prefix, Prefixes: prefixes}, nil
	default:
		return Convention{}, fmt.Errorf("%q is not a title convention: use %s or %s", c.Kind, Conventional, Prefix)
	}
}
