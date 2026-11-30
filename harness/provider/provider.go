// Package provider implements the provider seam for omega.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/EndoTheDev/omega/agent"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/llm"
)

// Provider implements agent.Provider for Ollama, OpenAI, and Anthropic.
type Provider struct {
	// mu guards the mutable state below. Readers snapshot the state (snapshot) and never
	// touch the lock again, so one write never blocks a run.
	mu            sync.RWMutex
	typ           string // "ollama", "openai", "anthropic", "mock"
	modelName     string
	baseURL       string
	apiKey        string
	thinkingLevel string
	// servingName is the config row the base fields came from. The run surface asks
	// Serving() before every run: "" is a stack with no pick, and the shell fails the
	// run loudly - never a fallback to another row.
	servingName string
	// unserved marks THIS provider as the mounted base of a stack with no pick. Named
	// instances are built by NewProvider and never carry it. Stream answers the loud
	// "no provider configured" error instead of calling a fabricated endpoint.
	unserved  bool
	instances map[string]*Provider
}

// Serving returns the base provider when the config names a serving row, and (nil,
// false) when it does not. Implements agent.ProviderServing.
func (p *Provider) Serving() (agent.Provider, bool) {
	cp := p.snapshot()
	if cp.servingName == "" {
		return nil, false
	}
	return cp, true
}

// Instance returns the named provider instance and whether it exists. The serving row
// resolves to the receiver; every other row (a row literally named "default" included)
// resolves through the named set, and an unknown name answers (nil, false) so the shell
// fails a run pinned to a removed row loudly, never silently rerouting it.
func (p *Provider) Instance(name string) (agent.Provider, bool) {
	if name != "" && name == p.servingName {
		return p, true
	}
	inst, ok := p.snapshot().instances[name]
	if !ok {
		return nil, false
	}
	return inst, true
}

// InstanceNames lists the configured instance ids: the serving row first (it is the
// base), then every named row sorted. A stack with no serving row lists its named rows
// only, so the pickers still offer the stack.
func (p *Provider) InstanceNames() []string {
	cp := p.snapshot()
	names := make([]string, 0, len(cp.instances)+1)
	start := 0
	if cp.servingName != "" {
		names = append(names, cp.servingName)
		start = 1
	}
	for n := range cp.instances {
		if n == cp.servingName {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names[start:])
	return names
}

// snapshot copies the mutable state into a lock-free Provider value: the one way a
// caller reads fields while a live config swap is possible. The copy carries the
// instances map but never a mutex use - a fresh zero mutex is created with the copy.
func (p *Provider) snapshot() *Provider {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return &Provider{
		typ:           p.typ,
		modelName:     p.modelName,
		baseURL:       p.baseURL,
		apiKey:        p.apiKey,
		thinkingLevel: p.thinkingLevel,
		servingName:   p.servingName,
		unserved:      p.unserved,
		instances:     p.instances,
	}
}

// SetConfig swaps the provider's configuration live. The MODEL the base serves is
// deliberately NOT taken from cfg: /model mutates it in place, runs pin their own
// copies, and a settings save must not silently undo a picker choice (the model_name
// knob keeps its restart semantics).
func (p *Provider) SetConfig(cfg Config) {
	next := NewProvider(cfg.Type, "", cfg.Host, cfg.APIKey)
	snapshot := p.snapshot()
	instances := make(map[string]*Provider, len(cfg.Instances))
	for name, inst := range cfg.Instances {
		if name == cfg.Serving {
			continue // the serving row IS the base provider
		}
		instances[name] = NewProvider(inst.Type, "", inst.Host, inst.APIKey)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.typ = next.typ
	p.baseURL = next.baseURL
	p.apiKey = next.apiKey
	p.servingName = cfg.Serving
	p.unserved = cfg.Serving == ""
	p.instances = instances
	p.modelName = snapshot.modelName
	p.thinkingLevel = snapshot.thinkingLevel
}

func NewProvider(typ, modelName, baseURL, apiKey string) *Provider {
	p := &Provider{
		typ:       typ,
		modelName: modelName,
		baseURL:   baseURL,
		apiKey:    apiKey,
	}
	if p.typ == "" {
		p.typ = "ollama"
	}
	p.initDefaults()
	return p
}

// initDefaults resolves the API key from env vars and fills in the default base URL.
func (p *Provider) initDefaults() {
	switch p.typ {
	case "ollama":
		if p.apiKey == "" {
			p.apiKey = os.Getenv("OLLAMA_API_KEY")
		}
		if p.baseURL == "" {
			p.baseURL = os.Getenv("OLLAMA_HOST")
		}
		if p.baseURL == "" {
			p.baseURL = "http://localhost:11434"
		}
	case "openai":
		if p.apiKey == "" {
			p.apiKey = os.Getenv("OPENAI_API_KEY")
		}
		if p.baseURL == "" {
			p.baseURL = "https://api.openai.com/v1"
		}
	case "anthropic":
		if p.apiKey == "" {
			p.apiKey = os.Getenv("ANTHROPIC_API_KEY")
		}
		if p.baseURL == "" {
			p.baseURL = "https://api.anthropic.com/v1"
		}
	}
	p.baseURL = strings.TrimRight(p.baseURL, "/")
}

func (p *Provider) Stream(ctx context.Context, messages []core.Message, tools []llm.ToolSchema) <-chan core.ProviderStreamEvent {
	s := p.snapshot()
	events := make(chan core.ProviderStreamEvent, 64)
	go func() {
		defer close(events)
		if s.unserved {
			events <- core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "no provider configured"}
			return
		}
		msgJSON := messagesToJSON(messages, s.typ == "openai")
		if s.typ == "ollama" {
			imagesToOllamaWire(msgJSON)
		}
		if s.typ == "openai" || s.typ == "ollama" {
			stripThinkingWire(msgJSON)
		}
		toolJSON := toolSchemasToJSON(tools)
		var end core.StreamEnd
		switch s.typ {
		case "ollama":
			end = s.streamOllama(ctx, events, msgJSON, toolJSON)
		case "openai":
			end = s.streamOpenAI(ctx, events, msgJSON, toolJSON)
		case "anthropic":
			end = s.streamAnthropic(ctx, events, msgJSON, toolJSON)
		case "mock":
			end = s.streamMock(ctx, events, msgJSON, toolJSON)
		default:
			end = core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: fmt.Sprintf("unknown provider type: %s", s.typ)}
		}
		select {
		case <-ctx.Done():
		case events <- end:
		}
	}()
	return events
}

func (p *Provider) ModelName() string { return p.snapshot().modelName }

func (p *Provider) SetThinkingLevel(level string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.thinkingLevel = level
}

// SetModel points the base provider at another model in place. Runs and slots derive
// their own WithModel copies, so the switch never reaches a run already streaming.
func (p *Provider) SetModel(model string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.modelName = model
}

func (p *Provider) WithModel(model string) agent.Provider {
	cp := p.snapshot()
	cp.modelName = model
	return cp
}

// WithThinkingLevel returns a copy of the provider streaming at the given thinking.
// Copy discipline matches WithModel: the receiver is left unchanged, so per-run
// providers derived from the mounted base never mutate it.
func (p *Provider) WithThinkingLevel(level string) agent.Provider {
	cp := p.snapshot()
	cp.thinkingLevel = level
	return cp
}

// ListModelEntries fetches available models from the provider API with the capability.
// The ollama family's /api/tags lists "capabilities" per model (the keypool mirror
// passes it through); the openai/anthropic lists carry ids only, so Capabilities stays
// nil for those.
func (p *Provider) ListModelEntries() ([]core.ModelEntry, error) {
	return p.snapshot().listModelEntries()
}

// ListModels fetches available model names from the provider API - the
// plain projection of listModelEntries, the agent.Provider contract.
func (p *Provider) ListModels() ([]string, error) {
	entries, err := p.snapshot().listModelEntries()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names, nil
}

func (p *Provider) ModelInfo() (llm.ModelInfo, error) {
	ctx, err := p.snapshot().modelInfo()
	if err != nil {
		return llm.ModelInfo{}, err
	}
	return llm.ModelInfo{ContextWindow: ctx}, nil
}

// messagesToJSON serializes core.Message values to maps with a role field added.
func messagesToJSON(messages []core.Message, stringArgs bool) []map[string]any {
	msgJSON := make([]map[string]any, len(messages))
	for i, msg := range messages {
		data, _ := json.Marshal(msg)
		var m map[string]any
		json.Unmarshal(data, &m)
		switch msg.(type) {
		case core.System:
			m["role"] = "system"
		case core.User:
			m["role"] = "user"
		case core.Assistant:
			m["role"] = "assistant"
		case core.ToolResult:
			m["role"] = "tool"
		case core.YieldResult:
			m["role"] = "tool"
		}
		if calls, ok := m["tool_calls"].([]any); ok {
			wire := make([]map[string]any, 0, len(calls))
			for _, c := range calls {
				cm, ok := c.(map[string]any)
				if !ok {
					continue
				}
				args := cm["arguments"]
				if stringArgs {
					if argsMap, ok := args.(map[string]any); ok {
						if b, err := json.Marshal(argsMap); err == nil {
							args = string(b)
						}
					}
				}
				fn, _ := cm["function"].(map[string]any)
				if fn == nil {
					fn = map[string]any{}
				}
				fn["name"], _ = cm["name"].(string)
				if args != nil {
					fn["arguments"] = args
				}
				wire = append(wire, map[string]any{
					"id":       cm["id"],
					"type":     "function",
					"function": fn,
				})
			}
			m["tool_calls"] = wire
		}
		delete(m, "timestamp")
		// The tree pointer is store-level truth, never provider wire.
		delete(m, "parent_id")
		// Non-image attachment references are local disk paths. The agent side surfaces the
		// reference in its own context - the provider wire never carries it.
		delete(m, "attachments")
		msgJSON[i] = m
	}
	return msgJSON
}

// imagesToOllamaWire rewrites user-message images from the generic object shape. In
// place over the message maps: an object list sent to ollama 400s with "cannot
// unmarshal object into Alias.images.0" - verified live.
func imagesToOllamaWire(messages []map[string]any) {
	for _, m := range messages {
		if m["role"] != "user" {
			continue
		}
		imgs, ok := m["images"].([]any)
		if !ok || len(imgs) == 0 {
			continue
		}
		raw := make([]string, 0, len(imgs))
		for _, im := range imgs {
			ic, ok := im.(map[string]any)
			if !ok {
				continue
			}
			if b, ok := ic["base64"].(string); ok && b != "" {
				raw = append(raw, b)
			}
		}
		if len(raw) == len(imgs) {
			m["images"] = raw
		}
	}
}

// stripThinkingWire drops the thinking field from a prior assistant turn before it
// reaches the openai-compat or ollama wire. Neither schema defines it on a history row
// and the model never reads it, so the field is pure per-turn byte waste; anthropic
// rebuilds its own message shape and takes its thinking as a request parameter.
func stripThinkingWire(messages []map[string]any) {
	for _, m := range messages {
		delete(m, "thinking")
	}
}

func toolSchemasToJSON(tools []llm.ToolSchema) []map[string]any {
	toolJSON := make([]map[string]any, len(tools))
	for i, t := range tools {
		toolJSON[i] = map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"parameters":  t.Parameters,
		}
	}
	return toolJSON
}

func sendEvent(ctx context.Context, events chan<- core.ProviderStreamEvent, event core.ProviderStreamEvent) {
	select {
	case <-ctx.Done():
	case events <- event:
	}
}

// flushToolCalls sends accumulated tool-call events in index order.
func flushToolCalls[T any](ctx context.Context, events chan<- core.ProviderStreamEvent, pending map[int]*T, idFn func(*T) string, nameFn func(*T) string, jsonFn func(*T) string) {
	if len(pending) == 0 {
		return
	}
	indices := make([]int, 0, len(pending))
	for i := range pending {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	for _, i := range indices {
		entry := pending[i]
		var args map[string]any
		if err := json.Unmarshal([]byte(jsonFn(entry)), &args); err != nil {
			args = map[string]any{}
		}
		sendEvent(ctx, events, core.ToolCallEvent{
			Type:     "tool_call",
			ToolCall: core.ToolCall{ID: idFn(entry), Name: nameFn(entry), Arguments: args},
		})
	}
}

// buildListModelsRequest constructs the HTTP request for listing models.
func (p *Provider) buildListModelsRequest() (*http.Request, error) {
	switch p.typ {
	case "ollama":
		req, err := http.NewRequest("GET", p.baseURL+"/api/tags", nil)
		if err != nil {
			return nil, err
		}
		if p.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+p.apiKey)
		}
		return req, nil
	case "openai":
		req, err := http.NewRequest("GET", p.baseURL+"/models", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
		return req, nil
	case "anthropic":
		req, err := http.NewRequest("GET", p.baseURL+"/models", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", p.apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		return req, nil
	default:
		return nil, fmt.Errorf("unknown provider type: %s", p.typ)
	}
}

func (p *Provider) listModelEntries() ([]core.ModelEntry, error) {
	// The mock serves its model list directly - no request, no network.
	if p.typ == "mock" {
		return mockModelEntries(p.modelName), nil
	}
	req, err := p.buildListModelsRequest()
	if err != nil {
		return nil, err
	}

	resp, err := llm.HTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var result struct {
		Models []struct {
			Name         string   `json:"name"`
			ID           string   `json:"id"`
			Capabilities []string `json:"capabilities"`
		} `json:"models"`
		Data []struct {
			Name string `json:"name"`
			ID   string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	var entries []core.ModelEntry
	for _, m := range result.Models {
		if m.Name != "" {
			entries = append(entries, core.ModelEntry{Name: m.Name, Capabilities: m.Capabilities})
		}
	}
	for _, m := range result.Data {
		if m.ID != "" {
			entries = append(entries, core.ModelEntry{Name: m.ID})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, nil
}

func (p *Provider) modelInfo() (int, error) {
	switch p.typ {
	case "mock":
		// The mock exposes no context window; callers fall back to the configured default.
		return 0, nil
	case "ollama":
		body, _ := json.Marshal(map[string]any{"model": p.modelName})
		req, err := http.NewRequest("POST", p.baseURL+"/api/show", bytes.NewReader(body))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		if p.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+p.apiKey)
		}
		resp, err := llm.HTTPClient().Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var result struct {
			ModelInfo map[string]any `json:"model_info"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return 0, err
		}
		// model_info keys are "<arch>.context_length" e.g. "gemma4.context_length": 131072.
		for k, v := range result.ModelInfo {
			if strings.HasSuffix(k, ".context_length") {
				if n, ok := v.(float64); ok {
					return int(n), nil
				}
			}
		}
		return 0, nil
	case "openai", "anthropic":
		root := strings.TrimSuffix(p.baseURL, "/v1")
		body, _ := json.Marshal(map[string]any{"model": p.modelName})
		req, err := http.NewRequest("POST", root+"/api/show", bytes.NewReader(body))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		if p.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+p.apiKey)
		}
		resp, err := llm.HTTPClient().Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var result struct {
			ModelInfo map[string]any `json:"model_info"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return 0, err
		}
		for k, v := range result.ModelInfo {
			if strings.HasSuffix(k, ".context_length") {
				if n, ok := v.(float64); ok {
					return int(n), nil
				}
			}
		}
		return 0, nil
	default:
		return 0, nil
	}
}
