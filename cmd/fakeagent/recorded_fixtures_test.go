package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recordedFixtureRoot is the fixture root checked in next to this package.
// Tests run with the package directory as their working directory, so the
// relative path is the value FAKEAGENT_FIXTURE takes here.
const recordedFixtureRoot = "fixtures"

// The tests in this file replay the recordings that cmd/recordfixture
// captured from the real CLIs, through the same entry points a test binary
// linked as claude, codex, agy or opencode would use.

func TestRecordedFixturesArePresent(t *testing.T) {
	for _, rel := range []string{
		"antigravity/plain.jsonl",
		"antigravity/structured.jsonl",
		"claude/plain.jsonl",
		"claude/structured.jsonl",
		"codex/plain.jsonl",
		"codex/structured.jsonl",
		"opencode/plain/message.json",
		"opencode/plain/session.json",
		"opencode/plain/sse.txt",
		"opencode/structured/message.json",
		"opencode/structured/session.json",
		"opencode/structured/sse.txt",
	} {
		info, err := os.Stat(filepath.Join(recordedFixtureRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("recorded fixture %s: %v", rel, err)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("recorded fixture %s is empty", rel)
		}
	}
}

// captureStdout runs fn with os.Stdout redirected to a pipe and returns what
// it wrote. The pipe is drained while fn runs, so a large replay cannot block.
func captureStdout(t *testing.T, fn func()) []byte {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(r)
		done <- data
	}()
	defer func() { os.Stdout = old }()
	fn()
	_ = w.Close()
	os.Stdout = old
	out := <-done
	_ = r.Close()
	return out
}

func readRecordedFixture(t *testing.T, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(recordedFixtureRoot, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// jsonlEvents decodes each non-empty line and returns the decoded objects
// plus the value of key in each, which is the event sequence of the stream.
func jsonlEvents(t *testing.T, data []byte, key string) ([]map[string]any, []string) {
	t.Helper()
	var events []map[string]any
	var kinds []string
	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("line is not JSON: %v\n%s", err, line)
		}
		kind, _ := event[key].(string)
		events = append(events, event)
		kinds = append(kinds, kind)
	}
	return events, kinds
}

func assertSameEventSequence(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("event sequence = %v, want the recorded sequence %v", got, want)
	}
}

func lastEvent(t *testing.T, events []map[string]any, key, kind string) map[string]any {
	t.Helper()
	for i := len(events) - 1; i >= 0; i-- {
		if events[i][key] == kind {
			return events[i]
		}
	}
	t.Fatalf("no %q event in the stream", kind)
	return nil
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func structuredScenario() *Scenario {
	return &Scenario{Actions: []Action{{Text: "replayed text", Structured: map[string]any{"summary": "replayed"}}}}
}

func textScenario() *Scenario {
	return &Scenario{Actions: []Action{{Text: "replayed text"}}}
}

func TestRunClaudeReplaysRecordedFixtures(t *testing.T) {
	t.Setenv("FAKEAGENT_FIXTURE", recordedFixtureRoot)

	t.Run("structured", func(t *testing.T) {
		recorded := readRecordedFixture(t, "claude/structured.jsonl")
		var status int
		out := captureStdout(t, func() {
			status = runClaude([]string{"-p", "--output-format", "stream-json", "--json-schema", "{}"}, strings.NewReader("work"), structuredScenario())
		})
		if status != 0 {
			t.Fatalf("runClaude() status = %d", status)
		}
		_, wantKinds := jsonlEvents(t, recorded, "type")
		events, kinds := jsonlEvents(t, out, "type")
		assertSameEventSequence(t, kinds, wantKinds)
		result := lastEvent(t, events, "type", "result")
		if got := jsonOf(t, result["structured_output"]); got != `{"summary":"replayed"}` {
			t.Fatalf("structured_output = %s, want the scenario's", got)
		}
		if _, ok := result["modelUsage"]; !ok {
			t.Fatalf("result event lost the recorded modelUsage field: %v", result)
		}
		if !bytes.Contains(out, []byte("replayed text")) {
			t.Fatalf("assistant text was not replaced by the scenario's:\n%s", out)
		}
	})

	t.Run("plain", func(t *testing.T) {
		recorded := readRecordedFixture(t, "claude/plain.jsonl")
		var status int
		out := captureStdout(t, func() {
			status = runClaude([]string{"-p", "--output-format", "stream-json"}, strings.NewReader("work"), textScenario())
		})
		if status != 0 {
			t.Fatalf("runClaude() status = %d", status)
		}
		// A scenario with no structured output leaves the recording as it is.
		if !bytes.Equal(out, recorded) {
			t.Fatalf("plain replay differs from the recording:\n%s", out)
		}
		_, kinds := jsonlEvents(t, out, "type")
		if len(kinds) == 0 || kinds[len(kinds)-1] != "result" {
			t.Fatalf("event sequence = %v, want it to end with result", kinds)
		}
	})
}

func TestRunCodexReplaysRecordedFixtures(t *testing.T) {
	t.Setenv("FAKEAGENT_FIXTURE", recordedFixtureRoot)

	for _, tc := range []struct {
		name     string
		file     string
		scenario *Scenario
		wantText string
	}{
		{name: "structured", file: "codex/structured.jsonl", scenario: structuredScenario(), wantText: `{"summary":"replayed"}`},
		{name: "plain", file: "codex/plain.jsonl", scenario: textScenario(), wantText: "replayed text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorded := readRecordedFixture(t, tc.file)
			var status int
			out := captureStdout(t, func() {
				status = runCodex([]string{"exec", "--json", "-"}, strings.NewReader("work"), tc.scenario)
			})
			if status != 0 {
				t.Fatalf("runCodex() status = %d", status)
			}
			recordedEvents, wantKinds := jsonlEvents(t, recorded, "type")
			events, kinds := jsonlEvents(t, out, "type")
			assertSameEventSequence(t, kinds, wantKinds)
			item, _ := lastEvent(t, events, "type", "item.completed")["item"].(map[string]any)
			if item["type"] != "agent_message" || item["text"] != tc.wantText {
				t.Fatalf("agent_message = %v, want text %q", item, tc.wantText)
			}
			wantThread := lastEvent(t, recordedEvents, "type", "thread.started")["thread_id"]
			if got := lastEvent(t, events, "type", "thread.started")["thread_id"]; got != wantThread || wantThread == nil {
				t.Fatalf("thread_id = %v, want the recorded %v", got, wantThread)
			}
			wantUsage := jsonOf(t, lastEvent(t, recordedEvents, "type", "turn.completed")["usage"])
			if got := jsonOf(t, lastEvent(t, events, "type", "turn.completed")["usage"]); got != wantUsage {
				t.Fatalf("usage = %s, want the recorded %s", got, wantUsage)
			}
		})
	}
}

func TestRunAgyReplaysRecordedFixtures(t *testing.T) {
	t.Setenv("FAKEAGENT_FIXTURE", recordedFixtureRoot)

	t.Run("structured", func(t *testing.T) {
		recorded := readRecordedFixture(t, "antigravity/structured.jsonl")
		var status int
		out := captureStdout(t, func() {
			status = runAgy([]string{"--print", "work", "--json-schema", "{}", "--output-format", "stream-json"}, structuredScenario())
		})
		if status != 0 {
			t.Fatalf("runAgy() status = %d", status)
		}
		recordedEvents, wantKinds := jsonlEvents(t, recorded, "event")
		events, kinds := jsonlEvents(t, out, "event")
		assertSameEventSequence(t, kinds, wantKinds)
		if got, want := events[0]["conversation_id"], recordedEvents[0]["conversation_id"]; got != want || want == nil {
			t.Fatalf("conversation_id = %v, want the recorded %v", got, want)
		}
		result, _ := lastEvent(t, events, "event", "result")["result"].(map[string]any)
		if got := jsonOf(t, result["structured_output"]); got != `{"summary":"replayed"}` {
			t.Fatalf("structured_output = %s, want the scenario's", got)
		}
	})

	t.Run("plain", func(t *testing.T) {
		recorded := readRecordedFixture(t, "antigravity/plain.jsonl")
		var status int
		out := captureStdout(t, func() {
			status = runAgy([]string{"--print", "work", "--output-format", "stream-json"}, textScenario())
		})
		if status != 0 {
			t.Fatalf("runAgy() status = %d", status)
		}
		_, wantKinds := jsonlEvents(t, recorded, "event")
		events, kinds := jsonlEvents(t, out, "event")
		assertSameEventSequence(t, kinds, wantKinds)
		result, _ := lastEvent(t, events, "event", "result")["result"].(map[string]any)
		if result["response"] != "replayed text" {
			t.Fatalf("response = %v, want the scenario's text", result["response"])
		}
		if _, present := result["structured_output"]; present {
			t.Fatalf("plain replay carries structured_output: %v", result)
		}
	})
}

func TestFakeOpencodeServerReplaysRecordedStructuredFixture(t *testing.T) {
	t.Setenv("FAKEAGENT_FIXTURE", recordedFixtureRoot)

	var recordedSession struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(readRecordedFixture(t, "opencode/structured/session.json"), &recordedSession); err != nil || recordedSession.ID == "" {
		t.Fatalf("recorded session.json has no id (err=%v)", err)
	}
	var recordedMessage struct {
		Info struct {
			ModelID    string `json:"modelID"`
			ProviderID string `json:"providerID"`
		} `json:"info"`
	}
	if err := json.Unmarshal(readRecordedFixture(t, "opencode/structured/message.json"), &recordedMessage); err != nil || recordedMessage.Info.ModelID == "" {
		t.Fatalf("recorded message.json has no info.modelID (err=%v)", err)
	}

	srv := newFakeOpencodeServer(structuredScenario())
	if srv.fixtureErr != nil || srv.fixture == nil {
		t.Fatalf("recorded fixture did not load: fixture=%v err=%v", srv.fixture, srv.fixtureErr)
	}

	createReq := httptest.NewRequest(http.MethodPost, "/session", strings.NewReader(fmt.Sprintf(`{"directory":%q}`, t.TempDir())))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create session status = %d, want %d: %s", createRec.Code, http.StatusOK, createRec.Body.Bytes())
	}
	var session struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &session); err != nil || session.ID == "" {
		t.Fatalf("session response has no id (err=%v): %s", err, createRec.Body.Bytes())
	}
	if session.ID == recordedSession.ID {
		t.Fatalf("session id = %q, want a fresh id and not the recorded one", session.ID)
	}

	ch := make(chan []byte, 1)
	srv.subscribe(ch)
	defer srv.unsubscribe(ch)

	msgReq := httptest.NewRequest(http.MethodPost, "/session/"+session.ID+"/message", strings.NewReader(`{"parts":[{"type":"text","text":"work"}]}`))
	msgReq.Header.Set("Content-Type", "application/json")
	msgRec := httptest.NewRecorder()
	srv.routes().ServeHTTP(msgRec, msgReq)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("message status = %d, want %d: %s", msgRec.Code, http.StatusOK, msgRec.Body.Bytes())
	}

	stream := <-ch
	if !bytes.Contains(stream, []byte("session.idle")) {
		t.Fatalf("replayed stream has no session.idle event:\n%s", stream)
	}
	if !bytes.Contains(stream, []byte(session.ID)) || bytes.Contains(stream, []byte(recordedSession.ID)) {
		t.Fatalf("replayed stream must name session %q and never the recorded %q", session.ID, recordedSession.ID)
	}

	var message struct {
		Info struct {
			ModelID    string          `json:"modelID"`
			ProviderID string          `json:"providerID"`
			Structured json.RawMessage `json:"structured"`
		} `json:"info"`
	}
	if err := json.Unmarshal(msgRec.Body.Bytes(), &message); err != nil {
		t.Fatalf("message response is not JSON: %v\n%s", err, msgRec.Body.Bytes())
	}
	if string(message.Info.Structured) != `{"summary":"replayed"}` {
		t.Fatalf("info.structured = %s, want the scenario's", message.Info.Structured)
	}
	if message.Info.ModelID != recordedMessage.Info.ModelID || message.Info.ProviderID != recordedMessage.Info.ProviderID {
		t.Fatalf("info model = %s/%s, want the recorded %s/%s", message.Info.ProviderID, message.Info.ModelID, recordedMessage.Info.ProviderID, recordedMessage.Info.ModelID)
	}
	if bytes.Contains(msgRec.Body.Bytes(), []byte(recordedSession.ID)) {
		t.Fatalf("message response still names the recorded session %q", recordedSession.ID)
	}
}

// The server only loads the structured recording. The plain one is replayed
// here through the same rewrite functions, so it stays a usable recording.
func TestOpencodeRecordedPlainFixtureReplaysThroughTheRewriters(t *testing.T) {
	fixture, err := loadOpencodeFixture(filepath.Join(recordedFixtureRoot, "opencode"), "plain")
	if err != nil {
		t.Fatalf("loadOpencodeFixture(plain): %v", err)
	}
	const sessionID = "ses_replayed"
	action := Action{Text: "replayed text"}

	session, err := rewriteOpencodeFixtureSession(fixture, sessionID)
	if err != nil {
		t.Fatalf("rewrite session: %v", err)
	}
	var sessionDoc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(session, &sessionDoc); err != nil || sessionDoc.ID != sessionID {
		t.Fatalf("session id = %q (err=%v), want %q", sessionDoc.ID, err, sessionID)
	}

	sse, err := rewriteOpencodeFixtureSSE(fixture, action, sessionID)
	if err != nil {
		t.Fatalf("rewrite sse: %v", err)
	}
	if !bytes.Contains(sse, []byte("session.idle")) || !bytes.Contains(sse, []byte("replayed text")) {
		t.Fatalf("replayed stream must end the turn and carry the scenario's text:\n%s", sse)
	}
	if bytes.Contains(sse, []byte(fixture.sessionID)) {
		t.Fatalf("replayed stream still names the recorded session %q", fixture.sessionID)
	}

	message, err := rewriteOpencodeFixtureMessage(fixture, action, sessionID)
	if err != nil {
		t.Fatalf("rewrite message: %v", err)
	}
	var messageDoc struct {
		Info  map[string]any `json:"info"`
		Parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"parts"`
	}
	if err := json.Unmarshal(message, &messageDoc); err != nil {
		t.Fatalf("message is not JSON: %v\n%s", err, message)
	}
	if messageDoc.Info["modelID"] == nil {
		t.Fatalf("message lost the recorded info.modelID: %v", messageDoc.Info)
	}
	found := false
	for _, part := range messageDoc.Parts {
		if part.Type == "text" && part.Text == "replayed text" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no text part carries the scenario's text:\n%s", message)
	}
	if bytes.Contains(message, []byte(fixture.sessionID)) {
		t.Fatalf("message still names the recorded session %q", fixture.sessionID)
	}
}
