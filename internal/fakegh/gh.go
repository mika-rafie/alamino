package fakegh

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// The variables that drive the fake gh. Install sets them.
const (
	// ForgeEnv names the file of the forge. Without it the fake answers
	// nothing but a refusal, so a stray call reaches no GitHub.
	ForgeEnv = "FAKEAGENT_GH_FORGE"
	// LogEnv names a file that gets one Call per line.
	LogEnv = "FAKEAGENT_GH_LOG"
	// HangEnv makes every call wait until it is stopped, for a test of a
	// caller that stops gh.
	HangEnv = "FAKEAGENT_GH_HANG"
)

// Call is what one run of the fake gh was given: its arguments, its
// standard input, the folder it ran in, and the variables of its
// environment that gh reads or that tell git where a repository is.
type Call struct {
	Args  []string          `json:"args"`
	Stdin string            `json:"stdin,omitempty"`
	Dir   string            `json:"dir"`
	Env   map[string]string `json:"env"`
}

func environment() map[string]string {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		key, value, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "GH_") || strings.HasPrefix(key, "GIT_") ||
			key == "DO_NOT_TRACK" || key == "NO_COLOR" || key == "CLICOLOR" {
			env[key] = value
		}
	}
	return env
}

// Run answers one gh command line the way gh would for the forge. It is the
// fake gh's main.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	path := os.Getenv(ForgeEnv)
	if path == "" {
		// Shadows any gh installed on the machine: GitHub looks
		// unauthenticated and nothing else is answered.
		fmt.Fprintf(stderr, "fake gh: no forge, so nothing is answered: %v\n", args)
		return 1
	}
	c, err := parse(args)
	if err != nil {
		fmt.Fprintf(stderr, "fake gh: %v\n", err)
		return 1
	}
	input := ""
	if c.values["body-file"] == "-" || c.values["input"] == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "fake gh: read standard input: %v\n", err)
			return 1
		}
		input = string(data)
	}
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "fake gh: %v\n", err)
		return 1
	}
	if err := record(Call{Args: args, Stdin: input, Dir: dir, Env: environment()}); err != nil {
		fmt.Fprintf(stderr, "fake gh: %v\n", err)
		return 1
	}
	if os.Getenv(HangEnv) != "" {
		time.Sleep(10 * time.Minute)
		return 1
	}
	forge, err := Load(path)
	if err != nil {
		fmt.Fprintf(stderr, "fake gh: %v\n", err)
		return 1
	}
	if len(c.words) >= 2 {
		if until, ok := forge.Waits[c.words[0]+" "+c.words[1]]; ok {
			if err := waitFor(until); err != nil {
				fmt.Fprintf(stderr, "fake gh: %v\n", err)
				return 1
			}
			// What the test changed while the call waited is what it reads.
			if forge, err = Load(path); err != nil {
				fmt.Fprintf(stderr, "fake gh: %v\n", err)
				return 1
			}
		}
	}
	s := &session{forge: forge, path: path, call: c, stdin: input, stdout: stdout, stderr: stderr}
	printed, reprinted := "", false
	if len(c.words) >= 2 {
		if printed, reprinted = forge.Prints[c.words[0]+" "+c.words[1]]; reprinted {
			s.stdout = io.Discard
		}
	}
	code := s.answer()
	if code == 0 && s.changed {
		if !s.save() {
			return 1
		}
	}
	if code == 0 && reprinted {
		fmt.Fprintln(stdout, printed)
	}
	return code
}

// waitFor returns once the file named exists, and fails after a minute.
func waitFor(name string) error {
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(name); err == nil {
			return nil
		}
	}
	return fmt.Errorf("%s did not appear within a minute", name)
}

func record(c Call) error {
	path := os.Getenv(LogEnv)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(c); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// command is a gh command line taken apart the way gh's flag parser does.
type command struct {
	words  []string
	values map[string]string
	bools  map[string]bool
	// fields are the -f and -F fields of gh api.
	fields map[string]string
}

var valueFlags = map[string]bool{
	"repo": true, "head": true, "base": true, "title": true, "body-file": true,
	"state": true, "json": true, "limit": true, "commit": true, "hostname": true,
	"match-head-commit": true, "method": true, "input": true, "subject": true,
}

var boolFlags = map[string]bool{
	"squash": true, "merge": true, "rebase": true, "delete-branch": true,
	"paginate": true, "slurp": true, "auto": true, "admin": true,
}

func parse(args []string) (command, error) {
	c := command{values: map[string]string{}, bools: map[string]bool{}, fields: map[string]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-f" || arg == "-F":
			if i+1 == len(args) {
				return c, fmt.Errorf("flag needs an argument: %s", arg)
			}
			i++
			key, value, ok := strings.Cut(args[i], "=")
			if !ok {
				return c, fmt.Errorf("field %q is not key=value", args[i])
			}
			if arg == "-F" && strings.HasPrefix(value, "@") {
				return c, fmt.Errorf("the fake reads no file for the field %s", key)
			}
			c.fields[key] = value
		case strings.HasPrefix(arg, "--"):
			name, value, hasValue := strings.Cut(arg[2:], "=")
			switch {
			case valueFlags[name] && hasValue:
				c.values[name] = value
			case valueFlags[name]:
				if i+1 == len(args) {
					return c, fmt.Errorf("flag needs an argument: --%s", name)
				}
				i++
				c.values[name] = args[i]
			case boolFlags[name] && !hasValue:
				c.bools[name] = true
			default:
				return c, fmt.Errorf("unknown flag: %s", arg)
			}
		case strings.HasPrefix(arg, "-") && arg != "-":
			return c, fmt.Errorf("unknown shorthand flag: %s", arg)
		default:
			c.words = append(c.words, arg)
		}
	}
	return c, nil
}

type session struct {
	forge   *Forge
	path    string
	call    command
	stdin   string
	stdout  io.Writer
	stderr  io.Writer
	changed bool
}

// save writes the forge now, for a change that stands even when the command
// then fails.
func (s *session) save() bool {
	if err := s.forge.Save(s.path); err != nil {
		fmt.Fprintf(s.stderr, "fake gh: %v\n", err)
		return false
	}
	s.changed = false
	return true
}

func (s *session) fail(format string, args ...any) int {
	fmt.Fprintf(s.stderr, format+"\n", args...)
	return 1
}

func (s *session) answer() int {
	words := s.call.words
	if len(words) == 0 {
		return s.fail("fake gh: no command")
	}
	if words[0] == "auth" && len(words) == 2 && words[1] == "status" {
		if host := s.call.values["hostname"]; host != "" && host != s.forge.Host {
			return s.fail("You are not logged into any accounts on %s", host)
		}
		return 0
	}
	if len(words) >= 2 {
		if text, ok := s.forge.Fail[words[0]+" "+words[1]]; ok {
			return s.fail("%s", text)
		}
	}
	if words[0] == "api" {
		return s.api()
	}
	if len(words) < 2 {
		return s.fail("fake gh: command not answered: %v", words)
	}
	if code, ok := s.checkRepo(); !ok {
		return code
	}
	switch words[0] + " " + words[1] {
	case "pr create":
		return s.create()
	case "pr list":
		return s.list()
	case "pr edit":
		return s.edit()
	case "pr view":
		return s.view()
	case "pr comment":
		return s.comment()
	case "pr merge":
		return s.merge()
	case "run list":
		return s.runs()
	}
	return s.fail("fake gh: command not answered: %v", words)
}

// checkRepo answers for a --repo that is not the forge's as GitHub answers
// for a repository that does not exist. Every command but auth and api must
// name one, because the code under test never lets gh guess it.
func (s *session) checkRepo() (int, bool) {
	repo, ok := s.call.values["repo"]
	if !ok {
		return s.fail("fake gh: no --repo, so gh would guess the repository from its folder"), false
	}
	want := s.forge.Repo
	if s.forge.Host != "github.com" {
		want = s.forge.Host + "/" + s.forge.Repo
	}
	if repo != want {
		return s.fail("GraphQL: Could not resolve to a Repository with the name '%s'. (repository)", repo), false
	}
	return 0, true
}

func (s *session) number() (*PR, int) {
	if len(s.call.words) != 3 {
		return nil, s.fail("fake gh: want one pull request number: %v", s.call.words)
	}
	n, err := strconv.Atoi(s.call.words[2])
	if err != nil {
		return nil, s.fail("fake gh: %q is not a pull request number", s.call.words[2])
	}
	pr := s.forge.PR(n)
	if pr == nil {
		return nil, s.fail("GraphQL: Could not resolve to a PullRequest with the number of %d. (repository.pullRequest)", n)
	}
	return pr, 0
}

func (s *session) create() int {
	v := s.call.values
	for _, flag := range []string{"base", "head", "title", "body-file"} {
		if _, ok := v[flag]; !ok {
			return s.fail("fake gh: pr create without --%s", flag)
		}
	}
	if v["body-file"] != "-" {
		return s.fail("fake gh: the body is read from standard input only")
	}
	base, head := v["base"], v["head"]
	if s.forge.Branches[base] == "" || s.forge.Branches[head] == "" {
		return s.fail("pull request create failed: GraphQL: Head sha can't be blank, Base sha can't be blank, Head ref must be a branch (createPullRequest)")
	}
	for _, pr := range s.forge.PRs {
		if pr.State == "OPEN" && pr.Head == head && pr.Base == base {
			return s.fail("a pull request for branch %q into branch %q already exists:\n%s", head, base, s.forge.URL(pr.Number))
		}
	}
	pr := &PR{
		Number:     len(s.forge.PRs) + 1,
		Title:      v["title"],
		Body:       s.stdin,
		Base:       base,
		Head:       head,
		HeadCommit: s.forge.Branches[head],
		State:      "OPEN",
	}
	s.forge.PRs = append(s.forge.PRs, pr)
	s.changed = true
	fmt.Fprintln(s.stdout, s.forge.URL(pr.Number))
	return 0
}

func (s *session) list() int {
	v := s.call.values
	if v["state"] != "open" {
		return s.fail("fake gh: pr list answers --state open only")
	}
	limit, err := strconv.Atoi(v["limit"])
	if err != nil || limit < 1 {
		return s.fail("fake gh: pr list needs a --limit")
	}
	var out []map[string]any
	for _, pr := range s.forge.PRs {
		if pr.State != "OPEN" || (v["head"] != "" && pr.Head != v["head"]) || len(out) == limit {
			continue
		}
		picked, code := s.pick(map[string]any{
			"number": pr.Number, "url": s.forge.URL(pr.Number), "headRefName": pr.Head,
			"baseRefName": pr.Base, "isCrossRepository": pr.CrossRepository, "state": pr.State,
		})
		if picked == nil {
			return code
		}
		out = append(out, picked)
	}
	return s.json(out)
}

// edit writes the title and the text of a pull request again, as gh pr
// edit does, and prints its address.
func (s *session) edit() int {
	pr, code := s.number()
	if pr == nil {
		return code
	}
	v := s.call.values
	if v["body-file"] != "-" {
		return s.fail("fake gh: the body is read from standard input only")
	}
	title, ok := v["title"]
	if !ok {
		return s.fail("fake gh: pr edit without --title")
	}
	pr.Title, pr.Body = title, s.stdin
	s.changed = true
	fmt.Fprintln(s.stdout, s.forge.URL(pr.Number))
	return 0
}

// view answers gh pr view --json=comments, the one field the code under
// test reads with it. Every comment of the forge is the signed-in person's.
func (s *session) view() int {
	pr, code := s.number()
	if pr == nil {
		return code
	}
	if s.call.values["json"] != "comments" {
		return s.fail("fake gh: pr view answers --json=comments only")
	}
	comments := []map[string]any{}
	for i, body := range pr.Comments {
		comments = append(comments, map[string]any{
			"body": body, "viewerDidAuthor": true, "url": fmt.Sprintf("%s#issuecomment-%d", s.forge.URL(pr.Number), i+1),
		})
	}
	return s.json(map[string]any{"comments": comments})
}

func (s *session) comment() int {
	pr, code := s.number()
	if pr == nil {
		return code
	}
	if s.call.values["body-file"] != "-" {
		return s.fail("fake gh: the comment is read from standard input only")
	}
	pr.Comments = append(pr.Comments, s.stdin)
	s.changed = true
	fmt.Fprintf(s.stdout, "%s#issuecomment-%d\n", s.forge.URL(pr.Number), len(pr.Comments))
	return 0
}

func (s *session) merge() int {
	pr, code := s.number()
	if pr == nil {
		return code
	}
	b := s.call.bools
	if !b["squash"] && !b["merge"] && !b["rebase"] {
		return s.fail("--merge, --rebase, or --squash required when not running interactively")
	}
	if pr.PushBeforeMerge != "" && pr.State == "OPEN" {
		s.forge.Push(pr.Head, pr.PushBeforeMerge)
		pr.PushBeforeMerge = ""
		s.changed = true
	}
	switch pr.State {
	case "MERGED":
		return s.fail("X Pull request %s#%d was already merged", s.forge.Repo, pr.Number)
	case "CLOSED":
		return s.fail("X Pull request %s#%d is closed", s.forge.Repo, pr.Number)
	}
	if want, ok := s.call.values["match-head-commit"]; ok && want != pr.HeadCommit {
		// What GitHub refused is still the forge's: the push landed.
		s.save()
		return s.fail("GraphQL: Head branch was modified. Review and try the merge again. (mergePullRequest)")
	}
	if pr.Mergeable == "CONFLICTING" {
		return s.fail("X Pull request %s#%d is not mergeable: the merge commit cannot be cleanly created.", s.forge.Repo, pr.Number)
	}
	if pr.MergeQueue {
		fmt.Fprintf(s.stdout, "! Pull request %s#%d will be added to the merge queue for %s when ready\n", s.forge.Repo, pr.Number, pr.Base)
		return 0
	}
	// GitHub names a squash after the pull request unless it is told a
	// subject.
	subject, told := s.call.values["subject"]
	if !told {
		subject = fmt.Sprintf("%s (#%d)", pr.Title, pr.Number)
	}
	if s.forge.Git != "" {
		commit, err := s.forge.squash(pr, subject, b["delete-branch"])
		if err != nil {
			return s.fail("fake gh: %v", err)
		}
		pr.MergeCommit = commit
	} else {
		pr.MergeCommit = Commit("squash " + s.forge.Branches[pr.Base] + " " + pr.HeadCommit)
	}
	pr.State = "MERGED"
	pr.MergeSubject = subject
	s.forge.Branches[pr.Base] = pr.MergeCommit
	if b["delete-branch"] {
		delete(s.forge.Branches, pr.Head)
	}
	s.changed = true
	fmt.Fprintf(s.stdout, "Squashed and merged pull request %s#%d\n", s.forge.Repo, pr.Number)
	return 0
}

func (s *session) runs() int {
	v := s.call.values
	commit := v["commit"]
	if commit == "" {
		return s.fail("fake gh: run list answers --commit only")
	}
	limit, err := strconv.Atoi(v["limit"])
	if err != nil || limit < 1 {
		return s.fail("fake gh: run list needs a --limit")
	}
	out := []map[string]any{}
	for _, run := range s.forge.Runs[commit] {
		if len(out) == limit {
			break
		}
		all := map[string]any{
			"attempt": 1, "conclusion": run.Conclusion, "createdAt": run.StartedAt,
			"databaseId": run.ID, "displayTitle": run.Title, "event": run.Event, "headBranch": "",
			"headSha": commit, "name": run.Name, "number": run.ID, "startedAt": run.StartedAt,
			"status": run.Status, "updatedAt": run.StartedAt, "url": s.forge.RunURL(run.ID),
			"workflowDatabaseId": run.WorkflowID, "workflowName": run.Name,
		}
		picked, code := s.pick(all)
		if picked == nil {
			return code
		}
		out = append(out, picked)
	}
	return s.json(out)
}

// pick keeps of all the fields of an item those --json asks for, as gh does,
// and fails for one the item does not have.
func (s *session) pick(all map[string]any) (map[string]any, int) {
	picked := map[string]any{}
	for _, field := range strings.Split(s.call.values["json"], ",") {
		value, ok := all[field]
		if !ok {
			return nil, s.fail("Unknown JSON field: %q", field)
		}
		picked[field] = value
	}
	return picked, 0
}

func (s *session) json(v any) int {
	data, err := json.Marshal(v)
	if err != nil {
		return s.fail("fake gh: %v", err)
	}
	if string(data) == "null" {
		data = []byte("[]")
	}
	fmt.Fprintln(s.stdout, string(data))
	return 0
}
