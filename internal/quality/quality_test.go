package quality

import (
	"reflect"
	"strings"
	"testing"
)

// What crapper, dryer and mutator write, as the tools at their pins write it.
const (
	crapEDN = `{:entries [
  {:name "Detect", :namespace "github.com/acme/shop/internal/title", :complexity 11, :coverage 40.5, :crap 31.6331},
  {:name "Default", :namespace "github.com/acme/shop/internal/title", :complexity 1, :coverage 100.0, :crap 1.0},
  {:name "parse", :namespace "app.main", :complexity 4, :coverage nil, :crap nil}
]}
`
	dryEDN = `{:candidates [
 {:score 0.912345678901
  :language "go"
  :left {:file "internal/a.go", :start-line 10, :end-line 30}
  :right {:file "internal/b.go", :start-line 5, :end-line 26}
  :left-nodes 120
  :right-nodes 118}
]}
`
	mutateEDN = `{:version 1, :tested-at "2026-05-06T07:08:09+00:00", :namespace "app.main", :source "api/app/main.py",
 :forms [{:id "defn/parse", :kind "defn", :file "api/app/main.py", :line 3, :end-line 9, :hash "ab12", :killed 4, :survived 1, :uncovered 2, :sites 7}
         {:id "defn-/_helper", :kind "defn-", :file "api/app/main.py", :line 11, :end-line 12, :hash "cd34", :killed 0, :survived 0, :uncovered 1, :sites 1}],
 :outcomes {"api/app/main.py:4:0:==->!=" :killed, "api/app/main.py:5:2:+->-" :survived}}
`
)

func TestTheReportsOfTheToolsAreRead(t *testing.T) {
	functions, err := ReadCRAP([]byte(crapEDN))
	if err != nil {
		t.Fatal(err)
	}
	crap, coverage := 31.6331, 40.5
	if len(functions) != 3 || !reflect.DeepEqual(functions[0], Function{
		Namespace: "github.com/acme/shop/internal/title", Name: "Detect", Complexity: 11, Coverage: &coverage, CRAP: &crap,
	}) || functions[2].CRAP != nil || functions[2].Coverage != nil {
		t.Errorf("crap.edn read as %+v", functions)
	}

	duplicates, err := ReadDuplicates([]byte(dryEDN))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Duplicate{{Score: 0.912345678901, Language: "go", Left: Span{"internal/a.go", 10, 30}, Right: Span{"internal/b.go", 5, 26}}}; !reflect.DeepEqual(duplicates, want) {
		t.Errorf("dry.edn read as %+v", duplicates)
	}

	forms, err := ReadMutations([]byte(mutateEDN))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Form{
		{Source: "api/app/main.py", Namespace: "app.main", ID: "defn/parse", Line: 3, Killed: 4, Survived: 1, Uncovered: 2},
		{Source: "api/app/main.py", Namespace: "app.main", ID: "defn-/_helper", Line: 11, Uncovered: 1},
	}; !reflect.DeepEqual(forms, want) {
		t.Errorf("a mutation record read as %+v", forms)
	}

	empty, err := ReadDuplicates([]byte("{:candidates []}\n"))
	if err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("an empty dry.edn read as %v (err %v)", empty, err)
	}
}

func TestWhatIsNotAReportOfATheToolIsRefused(t *testing.T) {
	for _, text := range []string{
		"", "{:entries [", `{:entries [{:name "a}]}`, "[1 2]", "{:entries 3}", "{:entries [1]}", "#{1 2}", "{:a 1} {:b 2}", `{:entries [{:name "\q"}]}`,
	} {
		if _, err := ReadCRAP([]byte(text)); err == nil {
			t.Errorf("ReadCRAP(%q) read it", text)
		}
	}
}

func TestEDNIsReadAsTheToolsWriteIt(t *testing.T) {
	value, err := readEDN([]byte(`; a comment
{:a [1 -2 3.5 -0.25 1e3 nil true false], "b" (sym :k/w), :c "\"q\" \\ \né"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[any]any{
		Keyword("a"): []any{int64(1), int64(-2), 3.5, -0.25, 1000.0, nil, true, false},
		"b":          []any{"sym", Keyword("k/w")},
		Keyword("c"): "\"q\" \\ \né",
	}
	if !reflect.DeepEqual(value, want) {
		t.Errorf("read %#v, want %#v", value, want)
	}
}

func TestCoverageIsCountedOncePerStatementAndLine(t *testing.T) {
	profile := `mode: set
github.com/acme/shop/internal/title/title.go:10.2,12.3 2 1
github.com/acme/shop/internal/title/title.go:13.2,15.3 3 0
github.com/acme/shop/internal/title/title.go:13.2,15.3 3 1
github.com/acme/shop/internal/title/title.go:16.2,17.3 1 0
github.com/other/x/y.go:1.1,2.2 5 1
not a line
`
	if got, want := GoProfile([]byte(profile), "github.com/acme/shop", "."), map[string]Count{"internal/title/title.go": {Covered: 5, Total: 6}}; !reflect.DeepEqual(got, want) {
		t.Errorf("GoProfile = %v, want %v", got, want)
	}
	if got := GoProfile([]byte(profile), "github.com/acme/shop", "api"); got["api/internal/title/title.go"].Total != 6 {
		t.Errorf("a module in a folder: %v", got)
	}

	lcov := `TN:
SF:/tree/web/src/App.jsx
DA:1,1
DA:2,0
DA:2,4
DA:3,0
end_of_record
SF:src/Cart.jsx
DA:1,0
end_of_record
SF:/elsewhere/lib.js
DA:1,1
end_of_record
`
	find := func(name string) (string, bool) {
		switch name {
		case "/tree/web/src/App.jsx":
			return "web/src/App.jsx", true
		case "src/Cart.jsx":
			return "web/src/Cart.jsx", true
		}
		return "", false
	}
	want := map[string]Count{"web/src/App.jsx": {Covered: 2, Total: 3}, "web/src/Cart.jsx": {Covered: 0, Total: 1}}
	if got := LCOV([]byte(lcov), find); !reflect.DeepEqual(got, want) {
		t.Errorf("LCOV = %v, want %v", got, want)
	}
}

func TestTheScoresAreWorkedOutFromWhatTheToolsFound(t *testing.T) {
	functions, _ := ReadCRAP([]byte(crapEDN))
	duplicates, _ := ReadDuplicates([]byte(dryEDN))
	forms, _ := ReadMutations([]byte(mutateEDN))
	s := Score(functions, duplicates, forms, map[string]Count{"a": {3, 4}, "b": {1, 4}})
	if *s.Functions != 3 || s.CRAPWorst == nil || *s.CRAPWorst != 31.6331 || *s.CRAPAbove != 1 || *s.Duplicates != 1 ||
		!reflect.DeepEqual(s.Mutation, &Mutation{Killed: 4, Survived: 1, Uncovered: 3}) ||
		s.Coverage == nil || *s.Coverage != 0.5 || s.Covered != (Count{4, 8}) {
		t.Errorf("the scores are %+v", s)
	}

	// A tool that did not pass took no score, and its scores are not
	// zeros.
	none := Score(nil, nil, nil, nil)
	if none.Functions != nil || none.CRAPWorst != nil || none.CRAPAbove != nil || none.Duplicates != nil ||
		none.Mutation != nil || none.Coverage != nil {
		t.Errorf("with no tool that passed, the scores are %+v", none)
	}
	// A tool that passed and found nothing took a score of zero.
	empty := Score([]Function{}, []Duplicate{}, []Form{}, nil)
	if *empty.Functions != 0 || empty.CRAPWorst != nil || *empty.CRAPAbove != 0 || *empty.Duplicates != 0 ||
		*empty.Mutation != (Mutation{}) {
		t.Errorf("with tools that passed and found nothing, the scores are %+v", empty)
	}
	// A function exactly at the limit is not above it.
	at := CRAPLimit
	if s := Score([]Function{{CRAP: &at}}, nil, nil, nil); *s.CRAPAbove != 0 {
		t.Errorf("a function at the limit is counted above it")
	}
}

func TestTheWorstAndTheMostAlikeComeInOneOrder(t *testing.T) {
	functions, _ := ReadCRAP([]byte(crapEDN))
	reversed := []Function{functions[2], functions[1], functions[0]}
	if a, b := Worst(functions, 2), Worst(reversed, 2); !reflect.DeepEqual(a, b) || len(a) != 2 || a[0].Name != "Detect" {
		t.Errorf("Worst gives %+v and %+v", a, b)
	}
	if got := Worst(functions, 10); len(got) != 3 || got[2].Name != "parse" {
		t.Errorf("a function with no score comes last: %+v", got)
	}
	d := []Duplicate{{Score: 0.85, Left: Span{File: "b"}}, {Score: 0.95, Left: Span{File: "a"}}, {Score: 0.85, Left: Span{File: "a"}}}
	got := Alike(d, 3)
	if names := got[0].Left.File + got[1].Left.File + got[2].Left.File; got[0].Score != 0.95 || !strings.HasSuffix(names, "ab") {
		t.Errorf("Alike gives %+v", got)
	}
}
