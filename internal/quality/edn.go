package quality

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Keyword is an EDN keyword, such as :killed, without its colon.
type Keyword string

// readEDN reads the one EDN value of a text, as the quality tools write it:
// maps, vectors, lists, strings, keywords, numbers, nil and booleans. A map
// is a map[any]any whose keys are a Keyword, a string or a number, a vector
// or a list is a []any, a number is an int64 or a float64, and a symbol is
// a string.
//
// It is a reader of what three known programs write and not a full one:
// tags, sets, characters and ratios are refused.
func readEDN(text []byte) (any, error) {
	r := ednReader{text: string(text)}
	value, err := r.value()
	if err != nil {
		return nil, err
	}
	r.space()
	if r.at < len(r.text) {
		return nil, r.fail("more after the value")
	}
	return value, nil
}

type ednReader struct {
	text string
	at   int
}

func (r *ednReader) fail(what string) error {
	return fmt.Errorf("EDN at byte %d: %s", r.at, what)
}

// space passes over white space, commas and comments.
func (r *ednReader) space() {
	for r.at < len(r.text) {
		c := r.text[r.at]
		switch {
		case c == ',' || c == ' ' || c == '\t' || c == '\n' || c == '\r':
			r.at++
		case c == ';':
			for r.at < len(r.text) && r.text[r.at] != '\n' {
				r.at++
			}
		default:
			return
		}
	}
}

func (r *ednReader) value() (any, error) {
	r.space()
	if r.at >= len(r.text) {
		return nil, r.fail("the text ends before a value")
	}
	switch c := r.text[r.at]; {
	case c == '{':
		return r.mapping()
	case c == '[':
		return r.sequence(']')
	case c == '(':
		return r.sequence(')')
	case c == '"':
		return r.str()
	case c == ':':
		r.at++
		word := r.word()
		if word == "" {
			return nil, r.fail("a colon names no keyword")
		}
		return Keyword(word), nil
	case c == '-' || c == '+' || (c >= '0' && c <= '9'):
		if c != '-' && c != '+' || r.at+1 < len(r.text) && r.text[r.at+1] >= '0' && r.text[r.at+1] <= '9' {
			return r.number()
		}
	case c == '#' || c == '\\':
		return nil, r.fail("a tag, a set or a character, which these files do not hold")
	}
	word := r.word()
	switch word {
	case "":
		return nil, r.fail(fmt.Sprintf("%q starts no value", r.text[r.at]))
	case "nil":
		return nil, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return word, nil
}

func (r *ednReader) mapping() (any, error) {
	r.at++
	m := map[any]any{}
	for {
		r.space()
		if r.at >= len(r.text) {
			return nil, r.fail("a map is not closed")
		}
		if r.text[r.at] == '}' {
			r.at++
			return m, nil
		}
		key, err := r.value()
		if err != nil {
			return nil, err
		}
		switch key.(type) {
		case Keyword, string, int64, float64, bool:
		default:
			return nil, r.fail("a map key that is not a keyword, a string or a number")
		}
		value, err := r.value()
		if err != nil {
			return nil, err
		}
		m[key] = value
	}
}

func (r *ednReader) sequence(end byte) (any, error) {
	r.at++
	list := []any{}
	for {
		r.space()
		if r.at >= len(r.text) {
			return nil, r.fail("a vector or a list is not closed")
		}
		if r.text[r.at] == end {
			r.at++
			return list, nil
		}
		value, err := r.value()
		if err != nil {
			return nil, err
		}
		list = append(list, value)
	}
}

func (r *ednReader) str() (any, error) {
	r.at++
	var b strings.Builder
	for r.at < len(r.text) {
		c := r.text[r.at]
		switch c {
		case '"':
			r.at++
			return b.String(), nil
		case '\\':
			if r.at+1 >= len(r.text) {
				return nil, r.fail("a string ends in a backslash")
			}
			switch e := r.text[r.at+1]; e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '"', '\\':
				b.WriteByte(e)
			case 'u':
				if r.at+6 > len(r.text) {
					return nil, r.fail("a short \\u escape")
				}
				code, err := strconv.ParseUint(r.text[r.at+2:r.at+6], 16, 32)
				if err != nil {
					return nil, r.fail("a \\u escape that is not hexadecimal")
				}
				b.WriteRune(rune(code))
				r.at += 4
			default:
				return nil, r.fail(fmt.Sprintf("the escape \\%c", e))
			}
			r.at += 2
		default:
			b.WriteByte(c)
			r.at++
		}
	}
	return nil, r.fail("a string is not closed")
}

func (r *ednReader) number() (any, error) {
	word := r.word()
	if i, err := strconv.ParseInt(strings.TrimSuffix(word, "N"), 10, 64); err == nil {
		return i, nil
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(word, "M"), 64)
	if err != nil {
		return nil, r.fail(fmt.Sprintf("%q is not a number", word))
	}
	return f, nil
}

// word reads the characters of a symbol, a keyword or a number.
func (r *ednReader) word() string {
	start := r.at
	for r.at < len(r.text) {
		c, size := utf8.DecodeRuneInString(r.text[r.at:])
		if unicode.IsSpace(c) || strings.ContainsRune(",;()[]{}\"", c) {
			break
		}
		r.at += size
	}
	return r.text[start:r.at]
}

// errShape is what a file of a tool that is not of the shape it should be
// is refused with.
var errShape = errors.New("not of the shape the tool writes")
