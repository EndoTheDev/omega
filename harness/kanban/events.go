package kanban

import (
	"context"
	"database/sql"
)

// ExecContexter is the write half *sql.DB and *sql.Tx share.
type ExecContexter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func getTaskTx(ctx context.Context, tx *sql.Tx, boardID int64, taskID string) (KanbanTask, error) {
	row := tx.QueryRowContext(ctx, `SELECT id, title, body, assignee, status, session_id, source, created_at, started_at, completed_at, priority, position, workspace, agent, model FROM tasks WHERE id = ? AND board_id = ?`, taskID, boardID)
	t, err := scanTask(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return KanbanTask{}, ErrNotFound
		}
		return KanbanTask{}, err
	}
	return *t, nil
}

func recordEvent(ctx context.Context, db ExecContexter, boardID int64, taskID, kind, detail string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO task_events (task_id, kind, detail, created_at, board_id) VALUES (?, ?, ?, ?, ?)`,
		taskID, kind, detail, now(), boardID)
	return err
}