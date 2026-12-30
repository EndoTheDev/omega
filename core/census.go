// The teardown census. stdlib-only by the
// core law: this is vocabulary, never behavior.
package core

import (
	"maps"
	"slices"
)

// CensusSnapshot is one census. Every field is derived from the
// Context alone - a fresh Context and a fully dismounted Context must
// produce equal snapshots (zero surface, zero run-group entries).
type CensusSnapshot struct {
	Slots map[string]bool

	Tools []string

	Commands []string

	Channels         int
	PromptSectioners int
	PanelProviders   int

	// Panels lists every declared panel id plus its action ids as
	// "panel" and "panel/action" entries, sorted - duplicates reveal
	// a double-registered additive surface.
	Panels []string

	// Routes are the registered module REST route patterns, in registration order.
	// Sort-stable like Panels.
	Routes []string

	Handles []string
}

// Census snapshots every registration surface of ctx.
func Census(ctx *Context) CensusSnapshot {
	s := CensusSnapshot{Slots: map[string]bool{}}
	for _, rt := range ctx.ModuleRoutes {
		s.Routes = append(s.Routes, rt.Pattern)
	}
	for _, slot := range []string{
		"provider",
		"store",
		"loop",
		"logger",
		"compactor",
		"prompt",
		"approvals",
		"skills",
		"memory",
		"trust",
		"cron",
		"notifications",
		"verdicts",
		"chat-runs",
		"delegate",
	} {
		if ctx.Services().Has(slot) {
			s.Slots[slot] = true
		}
	}
	if ctx.Captioner != nil {
		if sw, ok := ctx.Captioner.(interface{ CaptioningEnabled() bool }); !ok || sw.CaptioningEnabled() {
			s.Slots["captioner"] = true
		}
	}
	for _, tp := range ctx.ToolProviders {
		if tp == nil {
			continue
		}
		for name, t := range tp.Tools() {
			if t.AliasOf != "" {
				continue // alias shims are not inventory
			}
			s.Tools = append(s.Tools, name)
		}
	}
	slices.Sort(s.Tools)
	for _, c := range ctx.Commands {
		s.Commands = append(s.Commands, c.Name)
	}
	slices.Sort(s.Commands)
	s.Channels = len(ctx.Channels)
	s.PromptSectioners = len(ctx.PromptSectioners)
	s.PanelProviders = len(ctx.PanelProviders)
	for _, pp := range ctx.PanelProviders {
		if pp == nil {
			continue
		}
		for _, p := range pp.Panels() {
			s.Panels = append(s.Panels, p.ID)
			for _, a := range p.Actions {
				s.Panels = append(s.Panels, p.ID+"/"+a.ID)
			}
		}
	}
	slices.Sort(s.Panels)
	if ctx.Lifecycle != nil {
		for _, h := range ctx.Lifecycle.Snapshot() {
			marker := "off"
			if h.Started {
				marker = "on"
			}
			s.Handles = append(s.Handles, h.Owner+"/"+h.Name+":"+marker)
		}
	}
	return s
}

// Equal reports whether two censuses hold the same surface.
func (s CensusSnapshot) Equal(o CensusSnapshot) bool {
	return maps.Equal(s.Slots, o.Slots) &&
		slices.Equal(s.Tools, o.Tools) &&
		slices.Equal(s.Commands, o.Commands) &&
		slices.Equal(s.Routes, o.Routes) &&
		s.Channels == o.Channels &&
		s.PromptSectioners == o.PromptSectioners &&
		s.PanelProviders == o.PanelProviders &&
		slices.Equal(s.Panels, o.Panels) &&
		slices.Equal(s.Handles, o.Handles)
}

// Diff lists the surfaces that differ between two censuses, item by item, in
// either direction.
func (s CensusSnapshot) Diff(o CensusSnapshot) []string {
	out := s.Added(o)
	out = append(out, o.Added(s)...)
	slices.Sort(out)
	return out
}

// Added lists the surfaces s carries that o does not: one "slot <name>" or
// "<field>: <entry>" line per entry, plus the count fields s runs more of. A
// drift check calls it from the side that must not have moved - a teardown
// reads the post-dismount census against the pre-dismount one.
func (s CensusSnapshot) Added(o CensusSnapshot) []string {
	var out []string
	for k := range s.Slots {
		if !o.Slots[k] {
			out = append(out, "slot "+k)
		}
	}
	add := func(field string, older, newer []string) {
		had := make(map[string]bool, len(older))
		for _, e := range older {
			had[e] = true
		}
		for _, e := range newer {
			if !had[e] {
				out = append(out, field+": "+e)
			}
		}
	}
	add("tools", o.Tools, s.Tools)
	add("commands", o.Commands, s.Commands)
	add("panels", o.Panels, s.Panels)
	add("routes", o.Routes, s.Routes)
	add("handles", o.Handles, s.Handles)
	if s.Channels > o.Channels {
		out = append(out, "channels")
	}
	if s.PromptSectioners > o.PromptSectioners {
		out = append(out, "prompt_sectioners")
	}
	if s.PanelProviders > o.PanelProviders {
		out = append(out, "panel_providers")
	}
	slices.Sort(out)
	return out
}
