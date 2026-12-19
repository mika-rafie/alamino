package result

import (
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// rendered is what a Markdown renderer of GitHub's flavour makes of a body.
type rendered struct {
	// headings are the text of each heading, and levels its level.
	headings []string
	levels   []int
	// prose is the text outside code, code the text inside a code span or
	// a fenced block.
	prose string
	code  string
	// kinds counts the nodes of each kind.
	kinds map[ast.NodeKind]int
}

// render parses a body as GitHub Flavored Markdown, with tables, links of
// bare addresses, strikethrough and task lists.
func render(t *testing.T, body string) rendered {
	t.Helper()
	src := []byte(body)
	doc := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(src))
	r := rendered{kinds: map[ast.NodeKind]int{}}
	var prose, code strings.Builder
	inCode := 0
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if n.Kind() == ast.KindCodeSpan {
			if entering {
				inCode++
			} else {
				inCode--
			}
		}
		if !entering {
			return ast.WalkContinue, nil
		}
		r.kinds[n.Kind()]++
		switch n := n.(type) {
		case *ast.Heading:
			var b strings.Builder
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					b.Write(t.Segment.Value(src))
				}
			}
			r.headings = append(r.headings, b.String())
			r.levels = append(r.levels, n.Level)
		case *ast.FencedCodeBlock:
			for i := 0; i < n.Lines().Len(); i++ {
				line := n.Lines().At(i)
				code.Write(line.Value(src))
			}
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			if inCode > 0 {
				code.Write(n.Segment.Value(src))
			} else {
				prose.Write(n.Segment.Value(src))
				prose.WriteByte('\n')
			}
		case *ast.String:
			if inCode > 0 {
				code.Write(n.Value)
			} else {
				prose.Write(n.Value)
			}
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r.prose, r.code = prose.String(), code.String()
	return r
}

// sectionNames are the headings of every body, in their order.
var sectionNames = []string{"Intent", "What Changed", "Risk Assessment", "Testing", "Pipeline"}

// checkStructure fails unless the body has alamino's sections and nothing
// a renderer would turn into markup the body did not write itself.
func checkStructure(t *testing.T, body string) rendered {
	t.Helper()
	r := render(t, body)
	if strings.Join(r.headings, "|") != strings.Join(sectionNames, "|") {
		t.Errorf("the headings are %q, want %q", r.headings, sectionNames)
	}
	for _, level := range r.levels {
		if level != 2 {
			t.Errorf("a heading of level %d", level)
		}
	}
	for _, kind := range []ast.NodeKind{
		ast.KindRawHTML, ast.KindHTMLBlock, ast.KindLink, ast.KindAutoLink, ast.KindImage,
		ast.KindEmphasis, ast.KindBlockquote, ast.KindThematicBreak, ast.KindCodeBlock,
		east.KindStrikethrough, east.KindTaskCheckBox,
	} {
		if n := r.kinds[kind]; n > 0 {
			t.Errorf("the body renders %d %s", n, kind)
		}
	}
	if n := r.kinds[east.KindTable]; n > 1 {
		t.Errorf("the body renders %d tables, want at most the one of the scores", n)
	}
	return r
}

func TestCodeSpansHoldAnyLine(t *testing.T) {
	for _, value := range []string{"a`b", "`", "``a", "a``", " a ", "a ``` b", "|", "<b>", "\\", "a\nb", "\x00\x1b[1m", "\u202edir"} {
		r := render(t, "- "+code(value)+"\n")
		if r.kinds[ast.KindCodeSpan] != 1 {
			t.Errorf("%q is not one code span: %q", value, code(value))
		}
		if want := line(value); r.code != want {
			t.Errorf("the code span of %q shows %q, want %q", value, r.code, want)
		}
	}
	if got := code(""); got != "(empty)" {
		t.Errorf("an empty value is %q", got)
	}
}

func TestAFenceHoldsAnyText(t *testing.T) {
	for _, value := range []string{"```\nx\n```", "~~~\n~~~~", "````` and ~~", "  ```\n", "a\r\nb\rc", "<script>x</script>"} {
		p := fenced(value, "it", 0)
		r := render(t, p.show(p.size)+"after\n")
		if r.kinds[ast.KindFencedCodeBlock] != 1 || !strings.Contains(r.prose, "after") {
			t.Errorf("%q does not stay in one fence: %q", value, p.show(p.size))
		}
		if want := strings.Trim(clean(value), "\n") + "\n"; r.code != want {
			t.Errorf("the fence of %q shows %q, want %q", value, r.code, want)
		}
	}
}

func TestOutsideTextIsCleaned(t *testing.T) {
	got := clean("a\r\nb\rc\x00d\x1be\u009bf\u202eg\u2066h\tok\xff")
	want := "a\nb\nc\uFFFDd\uFFFDe\uFFFDf\uFFFDg\uFFFDh\tok\uFFFD"
	if got != want {
		t.Errorf("clean gave %q, want %q", got, want)
	}
	if got := line("  a \n\t b  "); got != "a b" {
		t.Errorf("line gave %q", got)
	}
	if got := line(strings.Repeat("x", 1000)); len([]rune(got)) != maxInline || !strings.HasSuffix(got, "…") {
		t.Errorf("a long line is %d runes", len([]rune(got)))
	}
}

func TestTextIsCutIntoPiecesThatMakeItAgain(t *testing.T) {
	text := "short\n" + strings.Repeat("é", 450) + "\nend"
	pieces := chunks(text)
	if strings.Join(pieces, "") != text {
		t.Fatal("the pieces do not make the text again")
	}
	for _, piece := range pieces {
		if n := len([]rune(piece)); n > chunk {
			t.Errorf("a piece of %d runes", n)
		}
	}
	if len(pieces) != 5 {
		t.Errorf("%d pieces, want 5", len(pieces))
	}
}
