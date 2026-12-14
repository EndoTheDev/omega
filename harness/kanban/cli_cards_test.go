package kanban

// cli_cards_test.go: the four card verbs this family added - show, update, comment and
// delete. Each one runs against a temp home and is compared with the matching board tool
// on a second card: the tool is the reference, so the row the CLI leaves must be the row
// the tool leaves, refusals included.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// decodeCLIAnswer reads exactly one --json answer from a captured stdout.
func decodeCLIAnswer(t *testing.T, out string) (command string, ok bool, result json.RawMessage, errText string) {
	t.Helper()
	var ans struct {
		Command string          `json:"command"`
		OK      bool            `json:"ok"`
		Result  json.RawMessage `json:"result"`
		Error   string          `json:"error"`
	}
	dec := json.NewDecoder(strings.NewReader(out))
	if err := dec.Decode(&ans); err != nil {
		t.Fatalf("stdout is not one JSON value: %v\n%q", err, out)
	}
	if dec.More() {
		t.Fatalf("stdout carries more than one JSON value: %q", out)
	}
	return ans.Command, ans.OK, ans.Result, ans.Error
}

// cardByTitle finds the single card carrying title.
func cardByTitle(t *testing.T, home, title string) KanbanTask {
	t.Helper()
	var found []KanbanTask
	for _, task := range listBoardTasks(t, home, "main") {
		if task.Title == title {
			found = append(found, task)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d card(s) titled %q, want one", len(found), title)
	}
	return found[0]
}

// runTool drives one board tool by name, the same entry the model calls.
func runTool(t *testing.T, s *Store, name string, args map[string]any) (string, error) {
	t.Helper()
	p := &ToolProvider{board: s}
	tool, ok := p.Tools()[name]
	if !ok {
		t.Fatalf("no tool %q", name)
	}
	return tool.Run(context.Background(), args)
}

func TestKanbanCLICardVerbsMatchTheTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	for _, title := range []string{"cli card", "tool card"} {
		if err := cmdKanban([]string{"create", "--status", "todo", title}); err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
	}
	cliCard := cardByTitle(t, home, "cli card")
	toolCard := cardByTitle(t, home, "tool card")
	s := openRegistryStore(t, home)
	ctx := context.Background()

	// update: the CLI's field write and the tool's patch leave the same row.
	out, err := captureStdout(t, func() error {
		return cmdKanban([]string{"update", cliCard.ID, "assignee", "vera"})
	})
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if _, err := runTool(t, s, "kanban.update", map[string]any{"id": toolCard.ID, "assignee": "vera"}); err != nil {
		t.Fatalf("kanban.update: %v", err)
	}
	gotCLI, err := s.GetTask(ctx, "main", cliCard.ID)
	if err != nil {
		t.Fatalf("get cli card: %v", err)
	}
	gotTool, err := s.GetTask(ctx, "main", toolCard.ID)
	if err != nil {
		t.Fatalf("get tool card: %v", err)
	}
	if gotCLI.Status != gotTool.Status || gotCLI.Assignee != gotTool.Assignee ||
		gotCLI.Priority != gotTool.Priority || gotCLI.Body != gotTool.Body {
		t.Fatalf("update diverged from the tool:\ncli  = %+v\ntool = %+v", gotCLI, gotTool)
	}
	if gotCLI.Assignee != "vera" {
		t.Fatalf("update did not land the assignee: %+v", gotCLI)
	}
	if gotCLI.Title != "cli card" || gotTool.Title != "tool card" {
		t.Fatalf("update rewrote a title it was not asked to touch: cli %q, tool %q", gotCLI.Title, gotTool.Title)
	}

	// comment: the same thread row the tool writes, author included.
	out, err = captureStdout(t, func() error {
		return cmdKanban([]string{"comment", cliCard.ID, "verification", "probe"})
	})
	if err != nil {
		t.Fatalf("comment: %v\n%s", err, out)
	}
	if _, err := runTool(t, s, "kanban.comment", map[string]any{"id": toolCard.ID, "body": "verification probe"}); err != nil {
		t.Fatalf("kanban.comment: %v", err)
	}
	cliComments, err := s.GetTaskComments(ctx, "main", cliCard.ID)
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	toolComments, err := s.GetTaskComments(ctx, "main", toolCard.ID)
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	if len(cliComments) != 1 || len(toolComments) != 1 {
		t.Fatalf("comments: cli %d, tool %d, want one each", len(cliComments), len(toolComments))
	}
	if cliComments[0].Author != toolComments[0].Author || cliComments[0].Body != toolComments[0].Body {
		t.Fatalf("comment diverged from the tool: cli %+v, tool %+v", cliComments[0], toolComments[0])
	}
	if cliComments[0].Body != "verification probe" {
		t.Fatalf("the joined text did not land whole: %q", cliComments[0].Body)
	}

	// show: the card in full, its thread included.
	out, err = captureStdout(t, func() error { return cmdKanban([]string{"show", cliCard.ID}) })
	if err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	}
	for _, want := range []string{cliCard.ID, "[todo]", "cli card", "assignee: vera", "verification probe"} {
		if !strings.Contains(out, want) {
			t.Fatalf("show is missing %q:\n%s", want, out)
		}
	}

	// delete: both paths leave a card the store no longer finds.
	out, err = captureStdout(t, func() error { return cmdKanban([]string{"delete", cliCard.ID}) })
	if err != nil {
		t.Fatalf("delete: %v\n%s", err, out)
	}
	if _, err := runTool(t, s, "kanban.delete", map[string]any{"id": toolCard.ID}); err != nil {
		t.Fatalf("kanban.delete: %v", err)
	}
	if _, err := s.GetTask(ctx, "main", cliCard.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cli card after delete: %v, want ErrNotFound", err)
	}
	if _, err := s.GetTask(ctx, "main", toolCard.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tool card after delete: %v, want ErrNotFound", err)
	}
}

// TestKanbanCLICardVerbRefusals holds the verbs to the store's own refusals: a missing
// card, an illegal status, an unknown field and a missing argument are errors, not silent
// successes.
func TestKanbanCLICardVerbRefusals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := cmdKanban([]string{"create", "--status", "todo", "refusal card"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	card := cardByTitle(t, home, "refusal card")

	cases := []struct {
		name string
		argv []string
		want string
	}{
		{"show missing card", []string{"show", "t_ffffffff"}, "not found"},
		{"show needs an id", []string{"show"}, "exactly one task id"},
		{"update missing card", []string{"update", "t_ffffffff", "status", "done"}, "not found"},
		{"update unknown field", []string{"update", card.ID, "colour", "red"}, "want status, assignee, title, body or priority"},
		{"update illegal status", []string{"update", card.ID, "status", "bogus"}, "illegal status"},
		{"update missing value", []string{"update", card.ID, "status"}, "needs a task id, a field and a value"},
		{"update bad priority", []string{"update", card.ID, "priority", "high"}, "want a number"},
		{"comment missing card", []string{"comment", "t_ffffffff", "hi"}, "not found"},
		{"comment missing text", []string{"comment", card.ID}, "needs a task id and the text"},
		{"delete missing card", []string{"delete", "t_ffffffff"}, "not found"},
		{"delete needs one id", []string{"delete"}, "exactly one task id"},
	}
	for _, c := range cases {
		if _, err := captureStdout(t, func() error { return cmdKanban(c.argv) }); err == nil ||
			!strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: got %v, want an error containing %q", c.name, err, c.want)
		}
	}
}

// TestKanbanCLICardVerbsJSON pins the family shape of the four new verbs: one answer
// object, the command name, ok against the error, and the card id in the result.
func TestKanbanCLICardVerbsJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMEGA_HOME", home)
	if err := cmdKanban([]string{"create", "--status", "todo", "json card"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	card := cardByTitle(t, home, "json card")

	out, err := captureStdout(t, func() error { return cmdKanban([]string{"show", card.ID, "--json"}) })
	if err != nil {
		t.Fatalf("show --json: %v\n%s", err, out)
	}
	command, ok, result, errText := decodeCLIAnswer(t, out)
	if command != "kanban show" || !ok || errText != "" {
		t.Fatalf("show --json answer = %q ok=%v err=%q", command, ok, errText)
	}
	var shown struct {
		ID       string          `json:"id"`
		Title    string          `json:"title"`
		Status   string          `json:"status"`
		Body     string          `json:"body"`
		Comments []KanbanComment `json:"comments"`
	}
	if err := json.Unmarshal(result, &shown); err != nil {
		t.Fatalf("show result: %v", err)
	}
	if shown.ID != card.ID || shown.Title != "json card" || shown.Status != StatusTodo {
		t.Fatalf("show result = %+v, want the card's own fields", shown)
	}
	if shown.Comments == nil {
		t.Fatal("show result carries no comments key")
	}

	for _, c := range []struct {
		argv    []string
		command string
	}{
		{[]string{"update", card.ID, "priority", "5", "--json"}, "kanban update"},
		{[]string{"comment", card.ID, "a probe", "--json"}, "kanban comment"},
	} {
		out, err := captureStdout(t, func() error { return cmdKanban(c.argv) })
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.argv, err, out)
		}
		command, ok, result, errText := decodeCLIAnswer(t, out)
		if command != c.command || !ok || errText != "" {
			t.Fatalf("%v answer = %q ok=%v err=%q", c.argv, command, ok, errText)
		}
		var ref kanbanCardRef
		if err := json.Unmarshal(result, &ref); err != nil {
			t.Fatalf("%v result: %v", c.argv, err)
		}
		if ref.ID != card.ID {
			t.Fatalf("%v result carries id %q, want %q", c.argv, ref.ID, card.ID)
		}
	}

	out, err = captureStdout(t, func() error { return cmdKanban([]string{"delete", card.ID, "--json"}) })
	if err != nil {
		t.Fatalf("delete --json: %v\n%s", err, out)
	}
	command, ok, result, errText = decodeCLIAnswer(t, out)
	if command != "kanban delete" || !ok || errText != "" {
		t.Fatalf("delete --json answer = %q ok=%v err=%q", command, ok, errText)
	}
	var ref kanbanCardRef
	if err := json.Unmarshal(result, &ref); err != nil {
		t.Fatalf("delete result: %v", err)
	}
	if ref.ID != card.ID {
		t.Fatalf("delete result carries id %q, want %q", ref.ID, card.ID)
	}

	// A refusal answers the same shape with ok false and the store's own text.
	out, err = captureStdout(t, func() error { return cmdKanban([]string{"show", "t_ffffffff", "--json"}) })
	if err == nil {
		t.Fatalf("show of a missing card --json answered no error:\n%s", out)
	}
	command, ok, _, errText = decodeCLIAnswer(t, out)
	if command != "kanban show" || ok || errText == "" {
		t.Fatalf("failed show answer = %q ok=%v err=%q", command, ok, errText)
	}
}
