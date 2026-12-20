package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mika-rafie/alamino/internal/agentsession"
	"github.com/mika-rafie/alamino/internal/db"
	"github.com/mika-rafie/alamino/internal/gittest"
	"github.com/mika-rafie/alamino/internal/handoff"
	"github.com/mika-rafie/alamino/internal/pack"
	"github.com/mika-rafie/alamino/internal/pack/packtest"
	"github.com/mika-rafie/alamino/internal/paths"
	"github.com/mika-rafie/alamino/internal/status"
)

// pipeline is a core whose cards go down the fixture packs, with the shop
// registered, and what a test needs to stand in for the roles of a card.
type pipeline struct {
	t    *testing.T
	c    *Core
	home *paths.Paths
	e    *handoff.Engine
	// github stands in for GitHub: a repository hosted there is fetched
	// from a folder of the test.
	github *gittest.GitHub
}

// fixturePacks gives a core the fixture packs in the place of the carried
// ones, whose roles have other names.
func fixturePacks(t *testing.T, c *Core) {
	t.Helper()
	library := packtest.Library(t)
	c.packs = func() (*pack.Library, error) { return library, nil }
}

// closeStarted records a started task as closed. Closing a started task is
// refused until the change that cleans up its card, so the test records the
// closing as that change will.
func (p *pipeline) closeStarted(id int64, closing status.Closing) {
	p.t.Helper()
	if err := p.c.db.CloseTask(ctx, id, string(closing), p.c.now()); err != nil {
		p.t.Fatal(err)
	}
}

func newPipeline(t *testing.T) *pipeline {
	t.Helper()
	c, home := newCore(t)
	fixturePacks(t, c)
	github := gittest.NewGitHub(t)
	if _, err := c.AddProject(ctx, NewProject{Path: github.Checkout("acme/shop", shop(t)).Dir}); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	p := &pipeline{t: t, c: c, home: home, github: github}
	p.engine()
	return p
}

func (p *pipeline) engine() {
	p.t.Helper()
	e, err := p.c.Handoffs()
	if err != nil {
		p.t.Fatal(err)
	}
	p.e = e
}

// reopen closes the core and opens another on the same home, as a program
// that was quit and started again.
func (p *pipeline) reopen() {
	p.t.Helper()
	if err := p.c.Close(); err != nil {
		p.t.Fatal(err)
	}
	c, err := Open(p.home)
	if err != nil {
		p.t.Fatalf("Open again: %v", err)
	}
	p.t.Cleanup(func() { c.Close() })
	c.now = func() time.Time { return clock }
	c.sessions = agentsession.Options{HomeDir: p.t.TempDir()}
	fixturePacks(p.t, c)
	p.c = c
	p.engine()
}

// start adds a task to the shop and starts a card of it with a pack.
func (p *pipeline) start(title, packName string) (Task, db.Card) {
	p.t.Helper()
	task := add(p.t, p.c, "shop", title)
	card, err := p.e.Start(ctx, task.ID, packName)
	if err != nil {
		p.t.Fatalf("Start: %v", err)
	}
	return task, card
}

func (p *pipeline) seat(card db.Card, role string) handoff.Seat {
	p.t.Helper()
	seat, err := p.e.SeatAt(ctx, p.e.CardDir(card.ID), role)
	if err != nil {
		p.t.Fatalf("SeatAt(%s): %v", role, err)
	}
	return seat
}

// receive takes the next work of a role, as ready_for_next.sh does.
func (p *pipeline) receive(card db.Card, role string) {
	p.t.Helper()
	got, err := p.e.Receive(ctx, p.seat(card, role))
	if err != nil || len(got.Items) == 0 {
		p.t.Fatalf("Receive(%s) = %+v, %v, want work", role, got, err)
	}
}

// write writes a file a role gives a helper command, under tmp of the
// card's worktree, and returns its path.
func (p *pipeline) write(card db.Card, name, text string) string {
	p.t.Helper()
	path := filepath.Join(p.e.CardDir(card.ID), "tmp", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
	return path
}

// commit commits a change in the card's worktree, as a role does.
func (p *pipeline) commit(card db.Card, file, text string) {
	p.t.Helper()
	dir := p.e.CardDir(card.ID)
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
	gittest.Run(p.t, dir, "add", "--all")
	gittest.Run(p.t, dir, "-c", "user.name=Role", "-c", "user.email=role@example.invalid", "commit", "--quiet", "-m", "change "+file)
}

// challenged sends the handoff of a role's committed work once: the audit
// gate challenges it and queues nothing.
func (p *pipeline) challenged(card db.Card, from, to string) {
	p.t.Helper()
	sent, err := p.e.Send(ctx, p.seat(card, from), p.write(card, "handoff.txt", "type: git_handoff\nto: "+to+"\n"))
	if err != nil || sent.Challenge == nil {
		p.t.Fatalf("the first handoff of %s: %+v, %v, want a challenge", from, sent, err)
	}
}

// handOff commits a change and hands it on through the audit gate, as
// swarm_handoff.sh does when it is run twice.
func (p *pipeline) handOff(card db.Card, from, to string) {
	p.t.Helper()
	p.commit(card, from+".txt", from+" at "+to+"\n")
	p.challenged(card, from, to)
	sent, err := p.e.Send(ctx, p.seat(card, from), p.write(card, "handoff.txt", "type: git_handoff\nto: "+to+"\n"))
	if err != nil || sent.Handoff == 0 {
		p.t.Fatalf("the second handoff of %s: %+v, %v, want it queued", from, sent, err)
	}
}

// ask asks the person a question, as pack_dashboard_request.sh clarify does.
func (p *pipeline) ask(card db.Card, role, question string) int64 {
	p.t.Helper()
	id, err := p.e.Ask(ctx, p.seat(card, role), p.write(card, "question.txt", question))
	if err != nil {
		p.t.Fatalf("Ask: %v", err)
	}
	return id
}

// board reads the board and checks what must hold whatever is on it: each
// task is in the lane its status names and reads the same alone, each card
// is the task of its lane, and Attention is what the statuses say waits.
func (p *pipeline) board() Board {
	p.t.Helper()
	board, err := p.c.Board(ctx, "")
	if err != nil {
		p.t.Fatalf("Board: %v", err)
	}
	var waits []Attention
	for _, band := range board.Projects {
		inLane := map[int64]Task{}
		for _, lane := range band.Lanes {
			for _, task := range lane.Tasks {
				inLane[task.ID] = task
				if task.Status.Lane != lane.ID {
					p.t.Errorf("task %d is in the lane %q and its status names %q", task.ID, lane.ID, task.Status.Lane)
				}
				alone, err := p.c.Task(ctx, task.ID)
				if err != nil || !reflect.DeepEqual(alone, task) {
					p.t.Errorf("task %d on the board is\n%+v\nand alone it is\n%+v (err %v)", task.ID, task, alone, err)
				}
			}
		}
		for _, card := range band.Cards {
			if !reflect.DeepEqual(inLane[card.ID], card) {
				p.t.Errorf("the card of task %d is\n%+v\nand in its lane the task is\n%+v", card.ID, card, inLane[card.ID])
			}
			if len(card.Status.Steps) == 0 {
				p.t.Errorf("the card of task %d has no line of steps", card.ID)
			}
			for _, wait := range card.Status.Waits {
				waits = append(waits, Attention{Project: band.Name, Task: card.ID, Title: card.Title, Wait: wait})
			}
		}
	}
	if !reflect.DeepEqual(board.Attention, append([]Attention{}, waits...)) {
		p.t.Errorf("Attention is\n%+v\nand the statuses say\n%+v waits", board.Attention, waits)
	}
	return board
}

// stand is where a task stands on the board, on one line: its lane, its
// state, and the states of its steps.
func stand(t *testing.T, board Board, id int64) string {
	t.Helper()
	for _, band := range board.Projects {
		for _, lane := range band.Lanes {
			for _, task := range lane.Tasks {
				if task.ID != id {
					continue
				}
				steps := []string{}
				for _, step := range task.Status.Steps {
					steps = append(steps, string(step.State))
				}
				return string(lane.ID) + " | " + string(task.Status.State) + " | " + strings.Join(steps, " ")
			}
		}
	}
	return "not on the board"
}

// noteAt is the note of the step a task is at.
func noteAt(task Task) string {
	for _, step := range task.Status.Steps {
		if step.State != status.StepDone {
			return step.Note
		}
	}
	return ""
}

func laneIDs(band ProjectBoard) []string {
	ids := []string{}
	for _, lane := range band.Lanes {
		ids = append(ids, string(lane.ID))
	}
	return ids
}

// A card driven through the handoff engine, as the roles of a pack with
// names of its own would drive it, moves through the lanes and the steps of
// that pack, and a handback reopens no step.
func TestACardMovesThroughTheLanesAndTheStepsOfItsPack(t *testing.T) {
	p := newPipeline(t)
	task := add(t, p.c, "shop", "Holy Hand Grenade")
	expect := func(when, want string) Board {
		t.Helper()
		board := p.board()
		if got := stand(t, board, task.ID); got != want {
			t.Errorf("%s: the task stands at %q, want %q", when, got, want)
		}
		return board
	}

	board := expect("before it is started", "backlog | backlog | ")
	if got := laneIDs(board.Projects[0]); !reflect.DeepEqual(got, []string{"backlog", "done"}) || len(board.Projects[0].Cards) != 0 {
		t.Errorf("with no card the lanes are %q and the cards %+v", got, board.Projects[0].Cards)
	}

	card, err := p.e.Start(ctx, task.ID, "pair")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	board = expect("started", "pair/maker | queued | current not-reached not-reached not-reached")
	band := board.Projects[0]
	if got := laneIDs(band); !reflect.DeepEqual(got, []string{"backlog", "pair/maker", "pair/checker", "done"}) {
		t.Errorf("the lanes are %q", got)
	}
	if maker := band.Lanes[1]; maker.Label != "maker" || maker.Pack != "pair" {
		t.Errorf("the lane of the first role is %+v", maker)
	}
	if len(band.Cards) != 1 || band.Cards[0].ID != task.ID {
		t.Errorf("the cards are %+v, want the one of task %d", band.Cards, task.ID)
	}
	labels := []string{}
	for _, step := range band.Cards[0].Status.Steps {
		labels = append(labels, step.Label)
	}
	if want := []string{"maker", "checker", "Pull request", "Approve"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("the steps are %q, want %q", labels, want)
	}

	p.receive(card, "maker")
	expect("the first role took its work", "pair/maker | queued | current not-reached not-reached not-reached")

	question := `Is <b>three</b> the number, or $(rm -rf ~)?`
	asked := p.ask(card, "maker", question+"\n")
	board = expect("a question waits", "pair/maker | waiting | waiting not-reached not-reached not-reached")
	want := []Attention{{Project: "shop", Task: task.ID, Title: "Holy Hand Grenade", Wait: status.Wait{
		Kind: status.WaitQuestion, Label: "Question", What: "maker asks a question.", Text: question, Question: asked,
	}}}
	if !reflect.DeepEqual(board.Attention, want) {
		t.Errorf("Attention is %+v, want %+v", board.Attention, want)
	}
	if err := p.e.Answer(ctx, asked, "Three."); err != nil {
		t.Fatal(err)
	}
	board = expect("the question was answered", "pair/maker | queued | current not-reached not-reached not-reached")
	if len(board.Attention) != 0 {
		t.Errorf("after the answer Attention is %+v", board.Attention)
	}

	// The audit gate challenges the first handoff, which delivers nothing.
	p.commit(card, "grenade.txt", "count to three\n")
	p.challenged(card, "maker", "checker")
	expect("the handoff was challenged", "pair/maker | queued | current not-reached not-reached not-reached")
	p.handOff(card, "maker", "checker")
	expect("the handoff was delivered", "pair/checker | queued | done current not-reached not-reached")

	// The second role hands the card back with a note. The card is in the
	// lane of the first role again, whose step stays done.
	p.receive(card, "checker")
	if _, err := p.e.Send(ctx, p.seat(card, "checker"), p.write(card, "note.txt", "type: note\nto: maker\nmessage: Count again.\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.e.Done(ctx, p.seat(card, "checker")); err != nil {
		t.Fatal(err)
	}
	board = expect("handed back", "pair/maker | queued | done current not-reached not-reached")
	if got, want := noteAt(board.Projects[0].Cards[0]), "maker has the card again. No turn of maker is running."; got != want {
		t.Errorf("the step the card is at says %q, want %q", got, want)
	}
	p.receive(card, "maker")
	expect("the first role works again", "pair/maker | queued | done current not-reached not-reached")
	p.handOff(card, "maker", "checker")
	expect("handed on again", "pair/checker | queued | done current not-reached not-reached")

	// The last role's handoff is the terminal broadcast: the pack is run.
	p.receive(card, "checker")
	p.handOff(card, "checker", "maker")
	board = expect("fully run", "done | fully-run | done done current not-reached")
	before, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}

	// Nothing of a status is stored, so a program that starts again derives
	// the same board from the same records.
	p.reopen()
	after, err := json.Marshal(expect("after the program started again", "done | fully-run | done done current not-reached"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("after the program started again the board is\n%s\nand it was\n%s", after, before)
	}

	// A commit nobody handed off moves the branch: the pack is not run.
	p.commit(card, "late.txt", "late\n")
	board = expect("the branch moved", "pair/checker | failed | done done failed not-reached")
	if len(board.Attention) != 1 || board.Attention[0].Wait.Kind != status.WaitFailed {
		t.Errorf("Attention is %+v, want the card that stopped", board.Attention)
	}
}

// A line is the same after the program was quit in the middle of a card,
// with work in process and a question waiting.
func TestTheLineIsTheSameAfterTheProgramStartsAgain(t *testing.T) {
	p := newPipeline(t)
	task, card := p.start("Relay the grenade", "relay")
	p.receive(card, "scout")
	p.handOff(card, "scout", "maker")
	p.receive(card, "maker")
	p.ask(card, "maker", "Which hand?\n")

	read := func() string {
		t.Helper()
		board := p.board()
		if got, want := stand(t, board, task.ID), "relay/maker | waiting | done waiting not-reached not-reached not-reached not-reached not-reached"; got != want {
			t.Errorf("the task stands at %q, want %q", got, want)
		}
		text, err := json.Marshal(board)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	before := read()
	p.reopen()
	if after := read(); after != before {
		t.Errorf("after the program started again the board is\n%s\nand it was\n%s", after, before)
	}
}

// A role that ends its work without handing it on leaves a card no role
// has: it is told apart from a card that waits for its turn.
func TestACardNoRoleHasAndThatIsNotRunSaysSo(t *testing.T) {
	p := newPipeline(t)
	task, card := p.start("Holy Hand Grenade", "pair")
	p.receive(card, "maker")
	if _, err := p.e.Done(ctx, p.seat(card, "maker")); err != nil {
		t.Fatal(err)
	}
	board := p.board()
	if got, want := stand(t, board, task.ID), "pair/maker | failed | failed not-reached not-reached not-reached"; got != want {
		t.Errorf("the task stands at %q, want %q", got, want)
	}
	want := []Attention{{Project: "shop", Task: task.ID, Title: "Holy Hand Grenade", Wait: status.Wait{
		Kind: status.WaitFailed, Label: "Failed", What: "No role has work on this card, and maker has not handed it on.",
	}}}
	if !reflect.DeepEqual(board.Attention, want) {
		t.Errorf("Attention is %+v, want %+v", board.Attention, want)
	}
}

// A role is of its pack. A project whose cards go down two packs has the
// lanes of each, one pack after the other, and two roles of one name have a
// lane each.
func TestAProjectWhoseCardsGoDownTwoPacksHasTheLanesOfEach(t *testing.T) {
	p := newPipeline(t)
	project(t, p.c, "tools", "/work/tools")
	// The relay card is started first, and the packs come by their names.
	relayed, relay := p.start("Relay the grenade", "relay")
	paired, _ := p.start("Holy Hand Grenade", "pair")
	p.receive(relay, "scout")
	p.handOff(relay, "scout", "maker")

	board := p.board()
	shop, tools := board.Projects[0], board.Projects[1]
	if shop.Name != "shop" || tools.Name != "tools" {
		t.Fatalf("the bands are %s and %s", shop.Name, tools.Name)
	}
	wantLanes := []string{"backlog", "pair/maker", "pair/checker", "relay/scout", "relay/maker", "relay/Polisher", "relay/warden", "relay/closer", "done"}
	if got := laneIDs(shop); !reflect.DeepEqual(got, wantLanes) {
		t.Errorf("the lanes of the shop are %q, want %q", got, wantLanes)
	}
	if got := laneIDs(tools); !reflect.DeepEqual(got, []string{"backlog", "done"}) {
		t.Errorf("the lanes of a project with no card are %q", got)
	}
	for id, want := range map[int64]string{
		paired.ID:  "pair/maker | queued | current not-reached not-reached not-reached",
		relayed.ID: "relay/maker | queued | done current not-reached not-reached not-reached not-reached not-reached",
	} {
		if got := stand(t, board, id); got != want {
			t.Errorf("task %d stands at %q, want %q", id, got, want)
		}
	}
	// The cards come the oldest first.
	if len(shop.Cards) != 2 || shop.Cards[0].ID != relayed.ID || shop.Cards[1].ID != paired.ID {
		t.Errorf("the cards of the shop are %+v", shop.Cards)
	}

	// The lanes of a pack go when its last card is closed.
	p.closeStarted(relayed.ID, status.ClosedDropped)
	if got, want := laneIDs(p.board().Projects[0]), []string{"backlog", "pair/maker", "pair/checker", "done"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after the relay card was dropped the lanes are %q, want %q", got, want)
	}
}

// Attention is one list across the projects, in the order of the board, and
// a closed task waits on nobody.
func TestAttentionListsWhatWaitsAcrossTheProjects(t *testing.T) {
	p := newPipeline(t)
	tools := gittest.NewRepo(t)
	tools.Write("README.md", "# tools\n")
	tools.Commit("start the tools")
	if _, err := p.c.AddProject(ctx, NewProject{Path: p.github.Checkout("acme/tools", tools).Dir}); err != nil {
		t.Fatalf("AddProject: %v", err)
	}

	first, shopCard := p.start("Holy Hand Grenade", "pair")
	sharpen := add(t, p.c, "tools", "Sharpen the tools")
	toolsCard, err := p.e.Start(ctx, sharpen.ID, "relay")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	second, otherCard := p.start("Count to three", "pair")
	for _, card := range []db.Card{shopCard, otherCard} {
		p.receive(card, "maker")
	}
	p.receive(toolsCard, "scout")
	// Asked last, and listed first: the list follows the board.
	p.ask(otherCard, "maker", "Five?\n")
	p.ask(toolsCard, "scout", "Which tool?\n")
	p.ask(shopCard, "maker", "Three?\n")
	p.ask(shopCard, "maker", "Not four?\n")

	listed := func() []string {
		t.Helper()
		got := []string{}
		for _, entry := range p.board().Attention {
			got = append(got, entry.Project+" "+entry.Title+": "+entry.Wait.Text)
		}
		return got
	}
	want := []string{
		"shop Holy Hand Grenade: Three?", "shop Holy Hand Grenade: Not four?", "shop Count to three: Five?",
		"tools Sharpen the tools: Which tool?",
	}
	if got := listed(); !reflect.DeepEqual(got, want) {
		t.Errorf("Attention is %q, want %q", got, want)
	}
	// The board of one project still lists what waits in every project.
	for _, name := range []string{"tools", "shop"} {
		one, err := p.c.Board(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, entry := range one.Attention {
			got = append(got, entry.Project+" "+entry.Title+": "+entry.Wait.Text)
		}
		bands := []string{}
		for _, band := range one.Projects {
			bands = append(bands, band.Name)
		}
		if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(bands, []string{name}) {
			t.Errorf("the board of %s has the bands %q and lists %q, want only its band and %q", name, bands, got, want)
		}
	}

	// A closed task has ended its card: it has no line, and waits on nobody.
	p.closeStarted(first.ID, status.ClosedDropped)
	p.closeStarted(second.ID, status.ClosedDone)
	if got, want := listed(), []string{"tools Sharpen the tools: Which tool?"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after the tasks were closed Attention is %q, want %q", got, want)
	}
	for id, want := range map[int64]status.State{first.ID: status.Dropped, second.ID: status.Done} {
		task, err := p.c.Task(ctx, id)
		if err != nil || task.Status.State != want || len(task.Status.Steps) != 0 || len(task.Status.Waits) != 0 {
			t.Errorf("closed, task %d is %+v (err %v), want %s with no line", id, task.Status, err, want)
		}
	}
	tasks, err := p.c.Tasks(ctx, TaskQuery{Closed: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		alone, err := p.c.Task(ctx, task.ID)
		if err != nil || !reflect.DeepEqual(alone, task) {
			t.Errorf("task %d is listed as\n%+v\nand alone it is\n%+v (err %v)", task.ID, task, alone, err)
		}
	}
}

// The window loops over the cards, the steps and what waits, so none is
// ever null, and the question arrives exactly as the role wrote it.
func TestABoardWithACardIsWrittenAsJSONTheWindowCanLoopOver(t *testing.T) {
	p := newPipeline(t)
	_, card := p.start("Holy Hand Grenade", "pair")
	p.receive(card, "maker")
	question := `<img src=x onerror="alert(1)"> & $(touch owned)`
	p.ask(card, "maker", question)

	text, err := json.Marshal(p.board())
	if err != nil {
		t.Fatal(err)
	}
	var read struct {
		Attention []struct {
			Wait struct {
				Text string `json:"text"`
			} `json:"wait"`
		} `json:"attention"`
		Projects []struct {
			Cards []struct {
				ClosedAt any `json:"closedAt"`
				From     any `json:"from"`
				Status   struct {
					Steps []map[string]any `json:"steps"`
					Waits []map[string]any `json:"waits"`
				} `json:"status"`
			} `json:"cards"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(text, &read); err != nil {
		t.Fatal(err)
	}
	if len(read.Attention) != 1 || read.Attention[0].Wait.Text != question {
		t.Errorf("the question is written as %+v, want %q", read.Attention, question)
	}
	// An open task that was typed has no closing and no plan, and its card
	// was not prepared and has no turn: the only nulls.
	if got := strings.Count(string(text), "null"); got != 10 {
		t.Errorf("the board holds %d nulls, want the closing, the origin, the preparation, the turn and the next turn of the task, in its lane and among the cards:\n%s", got, text)
	}
	steps := read.Projects[0].Cards[0].Status.Steps
	if len(steps) != 4 || !reflect.DeepEqual(steps[0], map[string]any{
		"id": "role/maker", "kind": "role", "label": "maker", "state": "waiting", "stateLabel": "Waiting on you",
		"note": "1 question waits for your answer.", "controls": []any{
			map[string]any{"action": "start", "label": "Start", "enabled": false, "reason": "This task was started with the pair pack."},
			map[string]any{"action": "answer", "label": "Answer", "enabled": true, "reason": ""},
			map[string]any{"action": "retry", "label": "Retry", "enabled": false, "reason": "No step of this task failed."},
		},
	}) {
		t.Errorf("the steps are written as %+v", steps)
	}
}

// A handoff of a role that propagates back gives the earlier roles a
// merge-only copy, which is delivered and completed at once: no role runs
// for it, so it never moves the card back to an earlier lane.
func TestACopyBackLeavesTheCardWithTheRoleItWasHandedTo(t *testing.T) {
	p := newPipeline(t)
	task, card := p.start("Relay the grenade", "relay")
	steps := func(done int) string {
		states := []string{}
		for i := range 7 {
			switch {
			case i < done:
				states = append(states, "done")
			case i == done:
				states = append(states, "current")
			default:
				states = append(states, "not-reached")
			}
		}
		return strings.Join(states, " ")
	}
	// Polisher is back-one and warden back-all, so their handoffs copy back.
	for i, hand := range [][2]string{{"scout", "maker"}, {"maker", "Polisher"}, {"Polisher", "warden"}, {"warden", "closer"}} {
		p.receive(card, hand[0])
		p.handOff(card, hand[0], hand[1])
		board := p.board()
		if got, want := stand(t, board, task.ID), "relay/"+hand[1]+" | queued | "+steps(i+1); got != want {
			t.Errorf("after %s handed on to %s the task stands at %q, want %q", hand[0], hand[1], got, want)
		}
		if note := noteAt(board.Projects[0].Cards[0]); strings.Contains(note, "again") {
			t.Errorf("after %s handed on to %s the step says %q", hand[0], hand[1], note)
		}
		turn, ok, err := p.e.Next(ctx, card.ID)
		if err != nil || !ok || turn.Role != hand[1] || turn.Resume {
			t.Errorf("after %s handed on the engine runs %+v, %v, %v next, want %s", hand[0], turn, ok, err, hand[1])
		}
	}
	// The copies back are there, each delivered and completed at once.
	records, err := p.c.db.CardRecords(ctx, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	copies := map[string]int{}
	for _, item := range records.Items {
		h, _ := records.Handoff(item.HandoffID)
		if h.Sender == "Polisher" || h.Sender == "warden" {
			if !slices.Contains(h.Recipients, item.Role) {
				copies[item.Role]++
				if item.Waiting() || item.InProcess() {
					t.Errorf("the copy back to %s waits or is in process: %+v", item.Role, item)
				}
			}
		}
	}
	if want := map[string]int{"scout": 1, "maker": 2, "Polisher": 1}; !reflect.DeepEqual(copies, want) {
		t.Errorf("the copies back are %v, want %v", copies, want)
	}
}

// A card whose records cannot be read, such as one whose branch is not in
// the clone or whose pack this program does not carry, stands failed with
// the reason, and every other card and project still reads.
func TestACardThatCannotBeReadStandsFailedAndTheRestStillReads(t *testing.T) {
	p := newPipeline(t)
	tools := gittest.NewRepo(t)
	tools.Write("README.md", "# tools\n")
	tools.Commit("start the tools")
	if _, err := p.c.AddProject(ctx, NewProject{Path: p.github.Checkout("acme/tools", tools).Dir}); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	fine, fineCard := p.start("Holy Hand Grenade", "pair")
	sharpen := add(t, p.c, "tools", "Sharpen the tools")
	lost, err := p.e.Start(ctx, sharpen.ID, "relay")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	p.receive(fineCard, "maker")
	p.ask(fineCard, "maker", "Three?\n")
	// The branch of the tools card is gone from the clone, as when the
	// program was stopped between recording the card and making its branch.
	gittest.Run(t, p.home.CloneDir("2"), "update-ref", "-d", "refs/heads/"+lost.Branch)

	board := p.board()
	if got, want := stand(t, board, fine.ID), "pair/maker | waiting | waiting not-reached not-reached not-reached"; got != want {
		t.Errorf("the card that reads stands at %q, want %q", got, want)
	}
	if got, want := stand(t, board, sharpen.ID), "relay/scout | failed | failed not-reached not-reached not-reached not-reached not-reached not-reached"; got != want {
		t.Errorf("the card that cannot be read stands at %q, want %q", got, want)
	}
	if len(board.Attention) != 2 || board.Attention[1].Task != sharpen.ID || board.Attention[1].Wait.Kind != status.WaitFailed ||
		board.Attention[1].Wait.What != "The card could not be read." || !strings.Contains(board.Attention[1].Wait.Text, lost.Branch) {
		t.Errorf("Attention is %+v, want the question and the card that cannot be read, with why", board.Attention)
	}
	for _, q := range []TaskQuery{{}, {Project: "shop"}, {Project: "tools"}} {
		if _, err := p.c.Tasks(ctx, q); err != nil {
			t.Errorf("Tasks(%+v): %v", q, err)
		}
	}
	if _, err := p.c.Plans(ctx, "shop"); err != nil {
		t.Errorf("Plans: %v", err)
	}

	// A program that carries other packs reads a card of a pack it does not
	// know as failed too, outside every lane of a role.
	p.c.packs = pack.Builtin
	p.engine()
	board, err = p.c.Board(ctx, "")
	if err != nil {
		t.Fatalf("Board with packs this program does not carry: %v", err)
	}
	if got, want := stand(t, board, fine.ID), "backlog | failed | failed not-reached"; got != want {
		t.Errorf("a card of a pack this program does not carry stands at %q, want %q", got, want)
	}
	task, err := p.c.Task(ctx, fine.ID)
	if err != nil || !strings.Contains(task.Status.Steps[0].Note, `"pair"`) {
		t.Errorf("alone the task is %+v (err %v), want it failed because of its pack", task.Status, err)
	}
}

// gitRuns counts the git programs a function starts, from the trace git
// writes of each when GIT_TRACE names a file.
func gitRuns(t *testing.T, do func()) int {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	do()
	os.Unsetenv("GIT_TRACE")
	data, err := os.ReadFile(trace)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "trace: built-in: git ")
}

// Reading the board looks at the branches of the clone of each project with
// cards once, whatever the number of its cards, and at nothing for a project
// with none.
func TestTheBoardLooksAtTheBranchesOfEachProjectOnce(t *testing.T) {
	p := newPipeline(t)
	project(t, p.c, "tools", "/work/tools")
	add(t, p.c, "tools", "Sharpen the tools")
	for _, title := range []string{"Holy Hand Grenade", "Count to three", "Relay the grenade"} {
		p.start(title, "pair")
	}
	if runs := gitRuns(t, func() {
		if _, err := p.c.Board(ctx, ""); err != nil {
			t.Fatal(err)
		}
	}); runs != 1 {
		t.Errorf("reading the board of 3 cards in one project started %d git programs, want 1", runs)
	}
	if runs := gitRuns(t, func() {
		if _, err := p.c.Tasks(ctx, TaskQuery{Project: "tools"}); err != nil {
			t.Fatal(err)
		}
	}); runs != 0 {
		t.Errorf("listing the tasks of a project with no card started %d git programs, want none", runs)
	}
}
