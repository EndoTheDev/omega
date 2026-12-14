package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/store"
)

// cmdInsights handles the `omega insights` subcommand.
func cmdInsights(configPath string, args []string) error {
	fs := flag.NewFlagSet("insights", flag.ContinueOnError)
	days := fs.Int("days", 30, "number of days to analyze")
	if err := fs.Parse(stripConfigFlag(stripTrustArgs(args))); err != nil {
		return err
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

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stats, err := storeDB.ComputeInsights(ctx, *days)
	if err != nil {
		return fmt.Errorf("compute insights: %w", err)
	}

	if stats.Sessions == 0 {
		if jsonAnswer {
			return emitJSON("insights", insightsRecordFrom(stats), nil)
		}
		fmt.Printf("No sessions in the last %d days.\n", *days)
		return nil
	}

	if jsonAnswer {
		return emitJSON("insights", insightsRecordFrom(stats), nil)
	}
	fmt.Print(agent.FormatInsights(stats))
	return nil
}

// insightsRecord is the `--json` answer of `omega insights`: the plain report's numbers
// under lower-case keys, the way every command family's result reads. core.Insights keeps
// its own shape for the /insights route.
type insightsRecord struct {
	Period         string           `json:"period"`
	PeriodStart    string           `json:"period_start,omitempty"`
	PeriodEnd      string           `json:"period_end"`
	Days           int              `json:"days"`
	Sessions       int              `json:"sessions"`
	Messages       int              `json:"messages"`
	UserMessages   int              `json:"user_messages"`
	ToolCalls      int              `json:"tool_calls"`
	TotalTokens    int              `json:"total_tokens"`
	AvgSessionMsgs float64          `json:"avg_session_msgs"`
	Tools          []insightTool    `json:"tools,omitempty"`
	Daily          []insightDay     `json:"daily,omitempty"`
	Notable        []insightNotable `json:"notable,omitempty"`
	DBSizeBytes    int64            `json:"db_size_bytes,omitempty"`
	WALSizeBytes   int64            `json:"wal_size_bytes,omitempty"`
}

// insightTool is one row of the tool breakdown.
type insightTool struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// insightDay is one row of the daily activity breakdown.
type insightDay struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

// insightNotable is one "most X" row: the metric, its value and the session holding it.
type insightNotable struct {
	Metric string `json:"metric"`
	Value  int    `json:"value"`
	Detail string `json:"detail,omitempty"`
}

// insightsRecordFrom copies the store's answer into the command's answer. A row the plain
// report leaves out (a zero-value notable session) stays out here too.
func insightsRecordFrom(in *core.Insights) insightsRecord {
	rec := insightsRecord{
		Period:         in.Period,
		PeriodStart:    in.PeriodStart,
		PeriodEnd:      in.PeriodEnd,
		Days:           in.Days,
		Sessions:       in.Sessions,
		Messages:       in.Messages,
		UserMessages:   in.UserMessages,
		ToolCalls:      in.ToolCalls,
		TotalTokens:    in.TotalTokens,
		AvgSessionMsgs: in.AvgSessionMsgs,
		DBSizeBytes:    in.DBSizeBytes,
		WALSizeBytes:   in.WALSizeBytes,
	}
	for _, t := range in.Tools {
		rec.Tools = append(rec.Tools, insightTool{Name: t.Name, Count: t.Count})
	}
	for _, d := range in.Daily {
		rec.Daily = append(rec.Daily, insightDay{Day: d.Day, Count: d.Count})
	}
	for _, n := range []struct {
		metric string
		stat   core.NotableStat
	}{
		{"messages", in.NotableMsgs},
		{"tokens", in.NotableTokens},
		{"tool_calls", in.NotableTools},
	} {
		if n.stat.Value > 0 {
			rec.Notable = append(rec.Notable, insightNotable{Metric: n.metric, Value: n.stat.Value, Detail: n.stat.Detail})
		}
	}
	return rec
}
