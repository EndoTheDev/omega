// The worker contract: what one capsule hands another to start a worker run, and what
// it reads back. core names no module here. The capsule that starts workers implements
// WorkerStarter with this request, and a consumer resolves the service at call time and
// declares nothing about the starter's own types.
package core

import "context"

// WorkerStart is one worker run a consumer asks for: the child's first message, the
// profile and model it runs with, its working folder, the system lines that carry the
// rules of the run, and the environment stamped past the starter's own.
type WorkerStart struct {
	// Prompt is the child's first message, as written by the caller.
	Prompt string
	// Agent is the registered profile the child runs as; empty means the default.
	Agent string
	// Model is the child's model; empty means the agent's own.
	Model string
	// Dir is the child's working directory. Empty means this process's own.
	Dir string
	// SystemPrompt is appended to the child's system prompt, one line per entry. It
	// carries the rules of the run, never the task.
	SystemPrompt []string
	// Env is extra environment for the child, stamped after the starter's own.
	Env []string
	// Session is the label the child session carries.
	Session string
	// TaskID, when set, is the task's id; empty lets the starter mint one.
	TaskID string
	// Origin names the surface that started the run, from the closed list the gate
	// reads: "cron", "kanban", "subagent" or "agent". Empty means a subagent run.
	Origin string
	// Home is the home the child runs in. Empty means this process's own home, whose
	// store the child writes into.
	Home string
	// SessionID is a session the caller made or already owns. When set, the engine
	// makes no session of its own, and the child's run writes into this one.
	SessionID string
	// MaxTurns caps the turns of this one child when it is one or more. Zero means no
	// cap from the caller.
	MaxTurns int
	// LogFile, when set, is a file the child's output is appended to. Empty means the
	// engine keeps the output for the report it hands back.
	LogFile string
}

// WorkerRun is one started worker: wait for its end, read its report, and name its
// stored session. A consumer-owned face: the starter returns its own task through it.
type WorkerRun interface {
	// Wait blocks until the child exits, and returns the run's error, nil on a clean exit.
	Wait() error
	// Result returns the report-shaped text of the finished run.
	Result() string
	// Output returns the child's whole standard output, never clipped. A consumer that
	// keeps its own record of the answer reads this one, since a long answer loses its
	// middle in the report.
	Output() string
	// Session returns the child's session id, empty when the run was not persisted.
	Session() string
}

// WorkerStarter is the service face that starts one worker run.
type WorkerStarter interface {
	// Start runs one child and returns its run, or an error that names why nothing ran.
	Start(ctx context.Context, start WorkerStart) (WorkerRun, error)
}
