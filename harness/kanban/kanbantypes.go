package kanban

import (
	"context"
	"errors"
)

type KanbanTask struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Assignee    string `json:"assignee"`
	Priority    int    `json:"priority"`
	Status      string `json:"status"`
	SessionID   string `json:"session_id"`
	Source      string `json:"source"`
	CreatedAt   string `json:"created_at"`
	StartedAt   string `json:"started_at"`
	CompletedAt string `json:"completed_at"`
	Position    int64  `json:"-"`
	// Board is filled only by the all-boards read (GET /tasks?scope=all); every
	// other route addresses a card by (board, id).
	Board string `json:"board,omitempty"`

	// Workspace is the folder the card's work lives in: a worker's worktree is cut from
	// it. Empty means the dispatch resolves it by its own rule, and never a guess.
	Workspace string `json:"workspace,omitempty"`
	// Agent is the profile a dispatched worker runs as. Empty means the agent's own.
	Agent string `json:"agent,omitempty"`
	// Model is the model a dispatched worker runs on. Empty means the agent's own.
	Model string `json:"model,omitempty"`
}

type KanbanComment struct {
	ID        int64  `json:"id"`
	TaskID    string `json:"task_id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

type KanbanEvent struct {
	ID        int64  `json:"id"`
	TaskID    string `json:"task_id"`
	Kind      string `json:"kind"`
	Detail    string `json:"detail"`
	CreatedAt string `json:"created_at"`
}

// KanbanPatch is a partial task update from HTTP PATCH or task.update: pointer fields
// distinguish "set (possibly empty)" from "leave alone", and Status uses "" for no change.
type KanbanPatch struct {
	Title     *string
	Body      *string
	Assignee  *string
	Priority  *int
	Status    string // "" = no change
	SessionID *string
	Source    *string
	Workspace *string
	Agent     *string
	Model     *string
}

func ValidPriority(p int) bool { return p >= 0 }

// ErrTaskNotFound is the shared "no such task" sentinel on the kanban seam: the HTTP
// channel maps it to a 404, so modules need not import each other to compare errors.
var ErrTaskNotFound = errors.New("task not found")

type BoardInfo struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	// LaneLabels carries the board's status->label overrides, absent when none.
	// The status stays the identity; this is the board's display name for it.
	LaneLabels map[string]string `json:"lane_labels,omitempty"`
	// LaneAssignees carries the board's status->default-assignee seeds, absent when
	// none. A seed fills a new card's assignee; the card stays editable after it.
	LaneAssignees map[string]string `json:"lane_assignees,omitempty"`
	// LaneCreate carries the board's status->create capability: true when a card may
	// start in that lane. The board renders its add zone from this flag alone, so no
	// lane name is hardcoded in the view.
	LaneCreate map[string]bool `json:"lane_create"`
}

type BoardLister interface {
	Boards(ctx context.Context) ([]BoardInfo, error)
}

// LaneLabeler is the optional per-board lane label capability on the kanban seam.
// The nine statuses cannot be created, reordered or removed - a board may only
// relabel their headers. A store without it answers 400 on the rename route.
type LaneLabeler interface {
	LaneLabels(ctx context.Context, board string) (map[string]string, error)
	SetLaneLabel(ctx context.Context, board, status, label string) (map[string]string, error)
}

// LaneAssigner is the optional per-board lane default-assignee capability on the kanban
// seam. It seeds a new card's assignee from the lane it is created in; a store without
// it registers no default-assignee route, so that path answers 404.
type LaneAssigner interface {
	LaneAssignees(ctx context.Context, board string) (map[string]string, error)
	SetLaneAssignee(ctx context.Context, board, status, assignee string) (map[string]string, error)
}

// Reorderer is the optional drag-order capability on the kanban seam.
type Reorderer interface {
	ReorderTask(ctx context.Context, board, taskID, status, afterID string) (KanbanTask, error)
}

// TaskDeleter is the optional delete capability on the kanban seam. A provider that
// cannot delete stays legal without it - the DELETE route then answers 400, and the board
// UI's delete control refuses.
type TaskDeleter interface {
	DeleteTask(ctx context.Context, board, taskID string) error
}

// Batcher is the optional atomic-batch capability on the kanban seam: the tool surface's
// `operations` array runs entirely inside one transaction, so a failed operation rolls
// back everything the batch already applied - a failed batch cannot orphan its creates.
type Batcher interface {
	BeginBatch(ctx context.Context) (batch KanbanProvider, commit func() error, cancel func(), err error)
}

type KanbanProvider interface {
	CreateTask(ctx context.Context, board string, in KanbanTask) (KanbanTask, error)
	ListTasks(ctx context.Context, board, status string) ([]KanbanTask, error)
	// GetTask returns one task by id on the named board (store.ErrNotFound when missing).
	GetTask(ctx context.Context, board, id string) (KanbanTask, error)
	GetTaskComments(ctx context.Context, board, taskID string) ([]KanbanComment, error)
	GetTaskEvents(ctx context.Context, board, taskID string) ([]KanbanEvent, error)
	// UpdateTask applies the patch on the named board and writes the audit events. There is
	// deliberately no cross-board move: changing board is a pointer switch, never a patch.
	UpdateTask(ctx context.Context, board, taskID string, patch KanbanPatch) (KanbanTask, error)
	// AddComment appends to the task's thread and writes the comment event. Author must be
	// non-empty.
	AddComment(ctx context.Context, board, taskID, author, body string) (KanbanComment, error)
	Close() error
}
