package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

// exportMessages writes messages as JSONL.
func exportMessages(messages []core.Message, w io.Writer) error {
	enc := json.NewEncoder(w)
	for _, msg := range messages {
		entry := map[string]any{
			"role":    core.MessageRole(msg),
			"content": agent.MessageText(msg),
		}
		if err := enc.Encode(entry); err != nil {
			return err
		}
	}
	return nil
}

// resolveSessionCLI resolves a session argument to a session ID for the CLI export.
func resolveSessionCLI(storeDB agent.StoreProvider, arg string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Try exact ID match first.
	if _, err := storeDB.GetSession(ctx, arg); err == nil {
		return arg, nil
	}

	sessions, err := storeDB.ListSessions(ctx)
	if err != nil {
		return "", fmt.Errorf("list sessions: %w", err)
	}
	lower := strings.ToLower(arg)
	var matches []string
	for _, s := range sessions {
		if s.Label != "" && strings.HasPrefix(strings.ToLower(s.Label), lower) {
			matches = append(matches, s.ID)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("session not found: %s", arg)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("multiple sessions match %q: %s", arg, strings.Join(matches, ", "))
	}
}

// cmdExport loads config, opens the store, resolves the session, and writes.
func cmdExport(configPath string, rest []string) error {
	args := stripConfigFlag(rest)
	if len(args) == 0 {
		return fmt.Errorf("usage: omega export <session-id-or-label> [output-path]")
	}
	sessionArg := args[0]
	outputPath := sessionArg + ".jsonl"
	if len(args) > 1 {
		outputPath = args[1]
	}

	cfg, err := LoadConfig(resolveConfigPath(configPath))
	if err != nil {
		return err
	}
	if err := resolveHomePaths(&cfg); err != nil {
		return err
	}

	storeDB, err := store.Open(cfg.Store.DBPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer storeDB.Close()

	sessionID, err := resolveSessionCLI(storeDB, sessionArg)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	messages, err := storeDB.GetMessages(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("get messages: %w", err)
	}

	var w io.Writer
	if outputPath == "-" {
		if jsonAnswer {
			// The JSONL body and the one answer object would both own stdout.
			return fmt.Errorf("usage: omega export %s - --json: the answer object owns stdout, name an output path", sessionArg)
		}
		w = os.Stdout
	} else {
		f, err := os.Create(outputPath)
		if err != nil {
			return fmt.Errorf("create %s: %w", outputPath, err)
		}
		defer f.Close()
		w = f
	}

	// The --json answer is the export record, never the JSONL body: the body is the
	// command's written artifact, and mixing it into one answer object would break both.
	if jsonAnswer {
		if err := exportMessages(messages, w); err != nil {
			return fmt.Errorf("export: %w", err)
		}
		return emitJSON("export", exportResult{Session: sessionID, Path: outputPath, Messages: len(messages)}, nil)
	}

	if err := exportMessages(messages, w); err != nil {
		return fmt.Errorf("export: %w", err)
	}

	if outputPath != "-" {
		fmt.Printf("exported %d messages to %s\n", len(messages), outputPath)
	}
	return nil
}

// exportResult is the `--json` answer of `omega export`.
type exportResult struct {
	Session  string `json:"session"`
	Path     string `json:"path"`
	Messages int    `json:"messages"`
}
