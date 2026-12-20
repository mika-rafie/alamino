package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mika-rafie/alamino/internal/gittest"
)

// The window and the command show one line of steps for a card and one list
// of what waits, because both ask the same function: the board, and the
// task alone.
func TestTheWindowGetsTheCardsTheCommandPrints(t *testing.T) {
	useHome(t)
	repo := gittest.NewRepo(t)
	repo.Write("README.md", "# shop\n")
	repo.Commit("start the shop")
	checkout := gittest.NewGitHub(t).Checkout("acme/shop", repo)
	command(t, "project", "add", checkout.Dir)
	command(t, "task", "add", "--project", "shop", "Show the total in the cart")
	command(t, "task", "add", "--project", "shop", "Holy Hand Grenade")

	// A card can only be made through the handoff engine: the second task is
	// started with the two-pack, and its first role asks a question.
	ctx := context.Background()
	c := openCore(t)
	engine, err := c.Handoffs()
	if err != nil {
		t.Fatal(err)
	}
	card, err := engine.Start(ctx, 2, "two-pack")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	seat, err := engine.SeatAt(ctx, engine.CardDir(card.ID), "coder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Receive(ctx, seat); err != nil {
		t.Fatal(err)
	}
	asked := `<img src=x onerror="alert(1)"> $(rm -rf ~)`
	file := filepath.Join(engine.CardDir(card.ID), "tmp", "question.txt")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(asked+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Ask(ctx, seat, file); err != nil {
		t.Fatal(err)
	}

	service := New(Options{Core: c})
	board, err := service.Board(ctx)
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	fromWindow, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	fromCommand := command(t, "status", "--json")
	if got, want := asData(t, fromWindow), asData(t, []byte(fromCommand)); !reflect.DeepEqual(got, want) {
		t.Fatalf("the window gets\n%s\nwhere the command prints\n%s", fromWindow, fromCommand)
	}
	// The board above must hold what is worth comparing: the lanes of the
	// pack, the line of the card, and the question as the role wrote it.
	question, err := json.Marshal(asked)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"attention":[{"project":"shop","task":2,`, `"text":` + string(question), `"id":"two-pack/coder"`,
		`"cards":[{"id":2,`, `"state":"waiting"`, `"kind":"pull-request"`, `"kind":"approve"`,
	} {
		if !strings.Contains(string(fromWindow), want) {
			t.Errorf("the board compared holds no %s:\n%s", want, fromWindow)
		}
	}
	if len(board.Attention) != 1 || board.Attention[0].Wait.Text != asked {
		t.Errorf("the window gets the question as %+v, want %q", board.Attention, asked)
	}

	task, err := service.Task(ctx, 2)
	if err != nil {
		t.Fatalf("Task: %v", err)
	}
	alone, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	shown := command(t, "task", "show", "2", "--json")
	if got, want := asData(t, alone), asData(t, []byte(shown)); !reflect.DeepEqual(got, want) {
		t.Fatalf("the window gets the task\n%s\nwhere the command prints\n%s", alone, shown)
	}
	if !reflect.DeepEqual(task, board.Projects[0].Cards[0]) {
		t.Errorf("alone the task is\n%+v\nand on the board its card is\n%+v", task, board.Projects[0].Cards[0])
	}
}
