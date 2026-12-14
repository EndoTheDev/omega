package kanban

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/harness/datadir"
)

// kanbanDoc is the command's whole description: the one line the global help shows, the
// usage, ONE example and the verb tree. Help renders from it and the registry carries the
// same record.
var kanbanDoc = agent.CommandDoc{
	Name:    "kanban",
	Summary: "the task board registry (see: omega kanban --help)",
	Usage: []string{
		"omega kanban board <verb>",
		"omega kanban list [--board <name>] [--status <status>]",
		"omega kanban create [--board <name>] [--status <status>] <title>",
		"omega kanban show [--board <name>] <id>",
		"omega kanban update [--board <name>] <id> <field> <value>",
		"omega kanban comment [--board <name>] <id> <text>",
		"omega kanban delete [--board <name>] <id>",
		"omega kanban done [--board <name>] <id>",
	},
	Example: "omega kanban show t_1a2b3c4d",
	Verbs: []agent.VerbDoc{
		{
			Name:    "board",
			Summary: "the board registry (list, create, rename, delete, use, current)",
			Usage:   "omega kanban board <verb>",
			Example: "omega kanban board list",
			Subs: []agent.VerbDoc{
				{Name: "list", Summary: "all boards, task counts, current marker", Usage: "omega kanban board list", Example: "omega kanban board list"},
				{Name: "create", Summary: "create an empty board", Usage: "omega kanban board create <name>", Example: "omega kanban board create triage"},
				{Name: "rename", Summary: "rename a board in place", Usage: "omega kanban board rename <old> <new>", Example: "omega kanban board rename triage inbox"},
				{Name: "delete", Summary: "delete a board (refuses while a live card is on it)", Usage: "omega kanban board delete <name>", Example: "omega kanban board delete inbox"},
				{Name: "use", Summary: "point the home at the board", Usage: "omega kanban board use <name>", Example: "omega kanban board use main"},
				{Name: "current", Summary: "print the current board", Usage: "omega kanban board current", Example: "omega kanban board current"},
			},
		},
		{Name: "list", Summary: "list cards (default: current board)", Usage: "omega kanban list [--board <name>] [--status <status>]", Example: "omega kanban list --status ready"},
		{Name: "create", Summary: "create one card", Usage: "omega kanban create [--board <name>] [--status <status>] <title>", Example: `omega kanban create "review the pricing page"`},
		{Name: "show", Summary: "print one card: title, status, assignee, body, comments", Usage: "omega kanban show [--board <name>] <id>", Example: "omega kanban show t_1a2b3c4d"},
		{Name: "update", Summary: "change one field of a card", Usage: "omega kanban update [--board <name>] <id> <field> <value>", Example: "omega kanban update t_1a2b3c4d assignee vera"},
		{Name: "comment", Summary: "write a comment on a card's thread", Usage: "omega kanban comment [--board <name>] <id> <text>", Example: `omega kanban comment t_1a2b3c4d "looks right"`},
		{Name: "delete", Summary: "remove one card from the board", Usage: "omega kanban delete [--board <name>] <id>", Example: "omega kanban delete t_1a2b3c4d"},
		{Name: "done", Summary: "complete one card", Usage: "omega kanban done [--board <name>] <id>", Example: "omega kanban done t_1a2b3c4d"},
	},
	Notes: []string{
		"Flags:",
		"  --board <name>   operate on a named board (omit: the current board;",
		"                   'main' is the default board)",
		"  --status <s>     card list filter (triage todo scheduled ready running",
		"                   blocked review done archived; default lists active",
		"                   cards only - archived with --status archived,",
		"                   everything with --status all)",
		"",
		"update fields: status, assignee, title, body, priority. They are the fields",
		"the kanban.update tool patches, and its refusals are the ones a command",
		"reports. A comment written from the shell is authored 'agent', the same",
		"default the kanban.comment tool uses.",
	},
}

// kanbanHelp is the command's own help: `omega kanban --help` prints it.
var kanbanHelp = kanbanDoc.HelpText()

// kanbanSubcommand is the registration: one record, one handler.
func kanbanSubcommand() agent.Subcommand {
	return agent.Subcommand{CommandDoc: kanbanDoc, Handler: cmdKanban}
}

func cliHome() (string, error) {
	home, err := datadir.AgentHome()
	if err != nil {
		return "", err
	}
	if home == "" {
		return "", fmt.Errorf("kanban: omega home not determinable - set OMEGA_HOME")
	}
	return home, nil
}

func cmdKanban(argv []string) error {
	args, jsonMode := agent.SplitJSONFlag(argv)
	if len(args) == 0 || agent.IsHelpToken(args[0]) {
		fmt.Print(kanbanHelp)
		return nil
	}
	sub, rest := args[0], args[1:]
	if v, ok := kanbanDoc.FindVerb(sub); ok && len(rest) > 0 && agent.IsHelpToken(rest[0]) {
		fmt.Print(kanbanDoc.VerbHelpText(v))
		return nil
	}
	switch sub {
	case "board":
		return cmdKanbanBoard(rest, jsonMode)
	case "list", "create", "show", "update", "comment", "delete", "done":
		return cmdKanbanCards(sub, rest, jsonMode)
	default:
		fmt.Fprintf(os.Stderr, "unknown kanban subcommand: %s\n", sub)
		fmt.Print(kanbanHelp)
		return fmt.Errorf("unknown kanban subcommand %q", sub)
	}
}

type kanbanCardOpts struct {
	board  string
	status string
	store  *Store
}

func (o *kanbanCardOpts) Close() { o.store.Close() }

func parseCardFlags(args []string) (opts *kanbanCardOpts, rest []string, err error) {
	home, err := cliHome()
	if err != nil {
		return nil, nil, err
	}
	opts = &kanbanCardOpts{}
	fs := flag.NewFlagSet("kanban", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&opts.status, "status", "", "status filter")
	fs.StringVar(&opts.board, "board", "", "board name")
	if err := fs.Parse(args); err != nil {
		return nil, nil, err
	}
	s, oerr := MountRegistry(home)
	if oerr != nil {
		return nil, nil, oerr
	}
	opts.store = s
	return opts, fs.Args(), nil
}

// kanbanCardRow is one card in a `--json` answer: the fields the plain listing prints.
type kanbanCardRow struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Title    string `json:"title"`
	Assignee string `json:"assignee,omitempty"`
}

// kanbanListResult is the `--json` answer of `omega kanban list`.
type kanbanListResult struct {
	Board  string          `json:"board"`
	Status string          `json:"status,omitempty"`
	Cards  []kanbanCardRow `json:"cards"`
}

func cardRow(t KanbanTask) kanbanCardRow {
	return kanbanCardRow{ID: t.ID, Status: t.Status, Title: t.Title, Assignee: t.Assignee}
}

// kanbanShowResult is the `--json` answer of `omega kanban show`: the card's own fields in
// one object, with its comment thread beside them.
type kanbanShowResult struct {
	KanbanTask
	Comments []KanbanComment `json:"comments"`
}

// kanbanCardRef is the `--json` answer of an update, comment or delete: the card the verb
// touched, beside the family's ok flag.
type kanbanCardRef struct {
	ID string `json:"id"`
}

// commentAuthor is the author a shell comment carries: the kanban.comment tool's own
// default, so the two surfaces leave the same thread.
const commentAuthor = "agent"

// cardPatch maps one `update <field> <value>` pair onto the patch the kanban.update tool
// builds. The fields are the tool's own; the store's checks (a legal status, a valid
// priority, a non-empty title) are the ones a refused update reports.
func cardPatch(field, value string) (KanbanPatch, error) {
	switch field {
	case "status":
		if !IsStatus(value) {
			return KanbanPatch{}, fmt.Errorf("illegal status %q", value)
		}
		return KanbanPatch{Status: value}, nil
	case "assignee":
		v := value
		return KanbanPatch{Assignee: &v}, nil
	case "title":
		v := value
		return KanbanPatch{Title: &v}, nil
	case "body":
		v := value
		return KanbanPatch{Body: &v}, nil
	case "priority":
		n, err := strconv.Atoi(value)
		if err != nil {
			return KanbanPatch{}, fmt.Errorf("update priority %q: want a number", value)
		}
		return KanbanPatch{Priority: &n}, nil
	}
	return KanbanPatch{}, fmt.Errorf("update field %q: want status, assignee, title, body or priority (omega kanban update --help)", field)
}

func cmdKanbanCards(sub string, args []string, jsonMode bool) error {
	opts, rest, err := parseCardFlags(args)
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban "+sub, nil, err)
		}
		return err
	}
	defer opts.Close()
	ctx := context.Background()
	board := opts.board

	switch sub {
	case "list":
		if opts.status != "" && !IsListStatus(opts.status) {
			return fmt.Errorf("illegal status %q", opts.status)
		}
		tasks, err := opts.store.ListTasks(ctx, board, opts.status)
		if err != nil {
			if jsonMode {
				return agent.AnswerJSON(os.Stdout, "kanban list", nil, err)
			}
			return err
		}
		name := board
		if name == "" {
			name, err = opts.store.CurrentBoard()
			if err != nil {
				if jsonMode {
					return agent.AnswerJSON(os.Stdout, "kanban list", nil, err)
				}
				return err
			}
		}
		if jsonMode {
			rows := make([]kanbanCardRow, 0, len(tasks))
			for _, t := range tasks {
				rows = append(rows, cardRow(t))
			}
			return agent.AnswerJSON(os.Stdout, "kanban list", kanbanListResult{Board: name, Status: opts.status, Cards: rows}, nil)
		}
		if len(tasks) == 0 {
			fmt.Printf("no cards on %s%s\n", name, statusSuffix(opts.status))
			return nil
		}
		for _, t := range tasks {
			line := fmt.Sprintf("%s [%s] %s", t.ID, t.Status, t.Title)
			if t.Assignee != "" {
				line += " @" + t.Assignee
			}
			fmt.Println(line)
		}
		return nil
	case "create":
		title := strings.TrimSpace(strings.Join(rest, " "))
		if title == "" {
			return fmt.Errorf("create needs a title")
		}
		created, err := opts.store.CreateTask(ctx, board, KanbanTask{Title: title, Status: opts.status})
		if err != nil {
			if jsonMode {
				return agent.AnswerJSON(os.Stdout, "kanban create", nil, err)
			}
			return err
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban create", created, nil)
		}
		fmt.Printf("created %s [%s] %s\n", created.ID, created.Status, created.Title)
		return nil
	case "show":
		return kanbanShowCard(opts.store, ctx, board, rest, jsonMode)
	case "update":
		return kanbanUpdateCard(opts.store, ctx, board, rest, jsonMode)
	case "comment":
		return kanbanCommentCard(opts.store, ctx, board, rest, jsonMode)
	case "delete":
		return kanbanDeleteCard(opts.store, ctx, board, rest, jsonMode)
	case "done":
		if len(rest) != 1 {
			return fmt.Errorf("done needs exactly one task id")
		}
		done, err := opts.store.UpdateTask(ctx, board, rest[0], KanbanPatch{Status: StatusDone})
		if err != nil {
			if jsonMode {
				return agent.AnswerJSON(os.Stdout, "kanban done", nil, err)
			}
			return err
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban done", done, nil)
		}
		fmt.Printf("done %s: %s\n", done.ID, done.Title)
		return nil
	}
	return fmt.Errorf("unknown kanban card subcommand %q", sub)
}

func statusSuffix(status string) string {
	if status == "" {
		return ""
	}
	return " [" + status + "]"
}

// kanbanShowCard prints one card in full: its row, its body and its thread.
func kanbanShowCard(s *Store, ctx context.Context, board string, rest []string, jsonMode bool) error {
	if len(rest) != 1 {
		return fmt.Errorf("show needs exactly one task id")
	}
	task, err := s.GetTask(ctx, board, rest[0])
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban show", nil, err)
		}
		return err
	}
	comments, err := s.GetTaskComments(ctx, board, rest[0])
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban show", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "kanban show", kanbanShowResult{KanbanTask: task, Comments: comments}, nil)
	}
	fmt.Printf("%s [%s] %s\n", task.ID, task.Status, task.Title)
	assignee := task.Assignee
	if assignee == "" {
		assignee = "-"
	}
	fmt.Printf("assignee: %s\n", assignee)
	if task.Body != "" {
		fmt.Println("body:")
		printIndented(task.Body, "  ")
	}
	if len(comments) == 0 {
		fmt.Println("comments: none")
		return nil
	}
	fmt.Printf("comments (%d):\n", len(comments))
	for _, c := range comments {
		fmt.Printf("  [%d] %s at %s\n", c.ID, c.Author, c.CreatedAt)
		printIndented(c.Body, "    ")
	}
	return nil
}

// printIndented writes one block of text line by line under a prefix.
func printIndented(text, prefix string) {
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		fmt.Println(prefix + line)
	}
}

// kanbanUpdateCard changes one field through the kanban.update tool's patch, so the store
// keeps its own checks on a status, a title and a priority.
func kanbanUpdateCard(s *Store, ctx context.Context, board string, rest []string, jsonMode bool) error {
	if len(rest) < 3 {
		return fmt.Errorf("update needs a task id, a field and a value (omega kanban update --help)")
	}
	patch, err := cardPatch(rest[1], strings.Join(rest[2:], " "))
	if err != nil {
		return err
	}
	updated, err := s.UpdateTask(ctx, board, rest[0], patch)
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban update", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "kanban update", kanbanCardRef{ID: updated.ID}, nil)
	}
	fmt.Printf("updated %s [%s] %s\n", updated.ID, updated.Status, updated.Title)
	return nil
}

// kanbanCommentCard writes one comment through the kanban.comment tool's store call.
func kanbanCommentCard(s *Store, ctx context.Context, board string, rest []string, jsonMode bool) error {
	if len(rest) < 2 {
		return fmt.Errorf("comment needs a task id and the text")
	}
	c, err := s.AddComment(ctx, board, rest[0], commentAuthor, strings.Join(rest[1:], " "))
	if err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban comment", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "kanban comment", kanbanCardRef{ID: c.TaskID}, nil)
	}
	fmt.Printf("commented on %s\n", c.TaskID)
	return nil
}

// kanbanDeleteCard removes one card through the kanban.delete tool's store call.
func kanbanDeleteCard(s *Store, ctx context.Context, board string, rest []string, jsonMode bool) error {
	if len(rest) != 1 {
		return fmt.Errorf("delete needs exactly one task id")
	}
	if err := s.DeleteTask(ctx, board, rest[0]); err != nil {
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban delete", nil, err)
		}
		return err
	}
	if jsonMode {
		return agent.AnswerJSON(os.Stdout, "kanban delete", kanbanCardRef{ID: rest[0]}, nil)
	}
	fmt.Printf("deleted %s\n", rest[0])
	return nil
}

// kanbanBoardRow is one board in a `--json` answer.
type kanbanBoardRow struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	Cards   int    `json:"cards"`
}

// kanbanBoardListResult is the `--json` answer of `omega kanban board list`.
type kanbanBoardListResult struct {
	Boards []kanbanBoardRow `json:"boards"`
}

func cmdKanbanBoard(args []string, jsonMode bool) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, "usage: omega kanban board {list|create <name>|delete <name>|use <name>|current}\n")
		return fmt.Errorf("missing board subcommand")
	}
	sub, rest := args[0], args[1:]
	boardVerb, _ := kanbanDoc.FindVerb("board")
	if agent.IsHelpToken(sub) {
		fmt.Print(kanbanDoc.VerbHelpText(boardVerb))
		return nil
	}
	if len(rest) > 0 && agent.IsHelpToken(rest[0]) {
		if leaf, found := boardVerb.FindSubVerb(sub); found {
			fmt.Print(kanbanDoc.VerbPathHelpText([]string{"board"}, leaf))
			return nil
		}
	}
	home, err := cliHome()
	if err != nil {
		return err
	}
	ctx := context.Background()
	s, err := MountRegistry(home)
	if err != nil {
		return err
	}
	defer s.Close()

	switch sub {
	case "list":
		boards, err := s.Boards(ctx)
		if err != nil {
			if jsonMode {
				return agent.AnswerJSON(os.Stdout, "kanban board list", nil, err)
			}
			return err
		}
		rows := make([]kanbanBoardRow, 0, len(boards))
		for _, b := range boards {
			count := 0
			if tasks, terr := s.ListTasks(ctx, b.Name, ""); terr == nil {
				count = len(tasks)
			}
			rows = append(rows, kanbanBoardRow{Name: b.Name, Current: b.Current, Cards: count})
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban board list", kanbanBoardListResult{Boards: rows}, nil)
		}
		for _, b := range rows {
			marker := " "
			if b.Current {
				marker = "*"
			}
			fmt.Printf("%s %-20s %d card(s)\n", marker, b.Name, b.Cards)
		}
		fmt.Println("\n* current board")
		return nil
	case "current":
		pointer, err := s.CurrentBoard()
		if err != nil {
			if jsonMode {
				return agent.AnswerJSON(os.Stdout, "kanban board current", nil, err)
			}
			return err
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban board current", struct {
				Board string `json:"board"`
			}{Board: pointer}, nil)
		}
		fmt.Println(pointer)
		return nil
	case "use":
		if len(rest) != 1 {
			return fmt.Errorf("usage: omega kanban board use <name>")
		}
		if !s.BoardExists(rest[0]) {
			return fmt.Errorf("no such board %q - create it first", rest[0])
		}
		if err := s.SetCurrentBoard(rest[0]); err != nil {
			return err
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban board use", struct {
				Board string `json:"board"`
			}{Board: rest[0]}, nil)
		}
		fmt.Printf("board: %s\n", rest[0])
		return nil
	case "create":
		if len(rest) != 1 {
			return fmt.Errorf("usage: omega kanban board create <name>")
		}
		if err := s.CreateBoardRow(rest[0]); err != nil {
			return err
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban board create", struct {
				Created string `json:"created"`
			}{Created: rest[0]}, nil)
		}
		fmt.Printf("created board %s\n", rest[0])
		return nil
	case "rename":
		if len(rest) != 2 {
			return fmt.Errorf("usage: omega kanban board rename <old> <new>")
		}
		if err := s.RenameBoardRow(rest[0], rest[1]); err != nil {
			return err
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban board rename", struct {
				From string `json:"from"`
				To   string `json:"to"`
			}{From: rest[0], To: rest[1]}, nil)
		}
		fmt.Printf("renamed board %s -> %s\n", rest[0], rest[1])
		return nil
	case "delete":
		if len(rest) != 1 {
			return fmt.Errorf("usage: omega kanban board delete <name>")
		}
		if err := s.DeleteBoardRow(rest[0]); err != nil {
			return err
		}
		if jsonMode {
			return agent.AnswerJSON(os.Stdout, "kanban board delete", struct {
				Deleted string `json:"deleted"`
			}{Deleted: rest[0]}, nil)
		}
		fmt.Printf("deleted board %s\n", rest[0])
		return nil
	default:
		fmt.Fprintf(os.Stderr, "unknown board subcommand: %s\n", sub)
		return fmt.Errorf("unknown board subcommand %q", sub)
	}
}