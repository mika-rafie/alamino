package agentsession

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// said stands for what was said in a session. Every fixture holds it, and no
// test may find it in what a reader returns.
const said = "TEXT-OF-A-TURN-NOBODY-MAY-KEEP"

var ctx = context.Background()

func at(clock string) time.Time {
	moment, err := time.Parse(time.RFC3339Nano, clock)
	if err != nil {
		panic(err)
	}
	return moment.UTC()
}

// writeFile writes a file under a folder, with the last change at a moment.
func writeFile(t *testing.T, changed time.Time, content string, path ...string) string {
	t.Helper()
	file := filepath.Join(path...)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, changed, changed); err != nil {
		t.Fatal(err)
	}
	return file
}

func silent(t *testing.T, sessions []Session) {
	t.Helper()
	if printed := fmt.Sprintf("%+v", sessions); strings.Contains(printed, said) {
		t.Errorf("what a reader returned holds what was said in a session:\n%s", printed)
	}
}

// A Session is where and when, and has nowhere to keep what was said. The
// test names every field, so that adding one is a decision somebody reads.
func TestASessionHasNoFieldForWhatWasSaid(t *testing.T) {
	fields := func(of reflect.Type) []string {
		var names []string
		for i := range of.NumField() {
			names = append(names, of.Field(i).Name+" "+of.Field(i).Type.String())
		}
		return names
	}
	if got, want := fields(reflect.TypeFor[Session]()), []string{
		"Agent string", "ID string", "Path string", "Places []agentsession.Place", "StartedAt time.Time", "LastActivity time.Time",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("a Session holds %q, want %q", got, want)
	}
	if got, want := fields(reflect.TypeFor[Place]()), []string{
		"Folder string", "Branch string", "From time.Time", "To time.Time",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("a Place holds %q, want %q", got, want)
	}
}

type fakeReader struct {
	name     string
	sessions []Session
	err      error
}

func (f fakeReader) Name() string { return f.name }

func (f fakeReader) Recent(context.Context, Options) ([]Session, error) { return f.sessions, f.err }

func TestTheSessionsOfEveryAgentComeTogetherTheLastActiveFirst(t *testing.T) {
	noon := at("2026-03-06T12:00:00Z")
	one := fakeReader{name: "one", sessions: []Session{
		{Agent: "one", ID: "b", LastActivity: noon},
		{Agent: "one", ID: "a", LastActivity: noon.Add(-time.Hour)},
	}}
	two := fakeReader{name: "two", sessions: []Session{
		{Agent: "two", ID: "c", LastActivity: noon.Add(time.Hour)},
		{Agent: "two", ID: "a", LastActivity: noon},
	}}
	got, problems, err := Recent(ctx, []Reader{one, two}, Options{})
	if err != nil || len(problems) != 0 {
		t.Fatalf("Recent: %v, with the problems %+v", err, problems)
	}
	var order []string
	for _, session := range got {
		order = append(order, session.Agent+"/"+session.ID)
	}
	if want := []string{"two/c", "one/b", "two/a", "one/a"}; !reflect.DeepEqual(order, want) {
		t.Errorf("the sessions come as %q, want %q", order, want)
	}
}

func TestAnAgentWhoseFilesCannotBeReadDoesNotHideTheOthers(t *testing.T) {
	broken := fakeReader{name: "broken", err: errors.New("its index is locked")}
	fine := fakeReader{name: "fine", sessions: []Session{{Agent: "fine", ID: "a"}}}
	got, problems, err := Recent(ctx, []Reader{broken, fine}, Options{})
	if err != nil || len(got) != 1 || got[0].Agent != "fine" {
		t.Errorf("the sessions are %+v, %v, want the one of the agent that could be read", got, err)
	}
	if len(problems) != 1 || problems[0].Agent != "broken" || problems[0].Err != broken.err {
		t.Errorf("the problems are %+v, want the one of the agent that could not be read", problems)
	}

	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if got, problems, err := Recent(stopped, []Reader{fine, broken}, Options{}); got != nil || problems != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("after the caller stopped: %+v, %+v, %v", got, problems, err)
	}
}

func TestEveryReaderHasANameOfItsOwn(t *testing.T) {
	seen := map[string]bool{}
	for _, reader := range Readers() {
		name := reader.Name()
		if name == "" || name != strings.ToLower(name) || seen[name] {
			t.Errorf("the reader name %q is empty, not lower case, or used twice", name)
		}
		seen[name] = true
	}
	if want := map[string]bool{ClaudeName: true, CodexName: true, CopilotName: true}; !reflect.DeepEqual(seen, want) {
		t.Errorf("the readers are %v, want %v", seen, want)
	}
}

func TestAnAgentThatIsNotInstalledHasNoSession(t *testing.T) {
	for _, reader := range Readers() {
		if got, err := reader.Recent(ctx, Options{HomeDir: t.TempDir()}); err != nil || len(got) != 0 {
			t.Errorf("%s in an empty home: %+v, %v", reader.Name(), got, err)
		}
	}
}

func TestALineLongerThanALineMayBeIsPassedOver(t *testing.T) {
	old := maxLine
	maxLine = 600 << 10
	t.Cleanup(func() { maxLine = old })

	// Longer than the buffer and still a line, then too long to be one, then
	// a short one, with and without a line break at the end of the file.
	long := strings.Repeat("a", 300<<10)
	tooLong := strings.Repeat("b", 700<<10)
	for name, ending := range map[string]string{"with a last line break": "\n", "without one": ""} {
		file := writeFile(t, time.Now(), "first\r\n"+long+"\n"+tooLong+"\n\nlast"+ending, t.TempDir(), "lines")
		var got []string
		err := eachLine(ctx, file, func(line []byte) bool {
			if len(line) > 10 {
				got = append(got, fmt.Sprintf("%d of %c", len(line), line[0]))
			} else {
				got = append(got, string(line))
			}
			return true
		})
		if want := []string{"first", "307200 of a", "last"}; err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the lines are %q, %v, want %q", name, got, err, want)
		}
	}
}

func TestReadingStopsWhenEnoughWasSeenOrTheCallerStops(t *testing.T) {
	file := writeFile(t, time.Now(), "one\ntwo\nthree\n", t.TempDir(), "lines")
	var got []string
	err := eachLine(ctx, file, func(line []byte) bool {
		got = append(got, string(line))
		return len(got) < 2
	})
	if err != nil || !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Errorf("the lines are %q, %v, want the first two", got, err)
	}

	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err := eachLine(stopped, file, func([]byte) bool { return true }); !errors.Is(err, context.Canceled) {
		t.Errorf("after the caller stopped: %v", err)
	}
	if err := eachLine(ctx, filepath.Join(t.TempDir(), "none"), func([]byte) bool { return true }); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file that is not there: %v", err)
	}
}

func TestABranchIsANameOrNothing(t *testing.T) {
	for recorded, want := range map[string]string{"main": "main", "feature/cart": "feature/cart", "": "", "HEAD": ""} {
		if got := branchName(recorded); got != want {
			t.Errorf("branchName(%q) = %q, want %q", recorded, got, want)
		}
	}
}
