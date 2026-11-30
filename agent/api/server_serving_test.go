package api

import (
	"net/http"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// unservedProvider is a stack with no serving row: the pick is none (or its row was
// removed), so the run must fail loudly.
type unservedProvider struct{ *mockProvider }

func (p *unservedProvider) Serving() (agent.Provider, bool) { return nil, false }

func TestPinProviderWithoutServingRowFailsLoudly(t *testing.T) {
	base := newMockProvider("mock", scripted(
		core.ResponseChunk{Type: "response_chunk", Content: "never"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	))
	s := NewServer(agent.NewAgent(&unservedProvider{base}, nil, 0), nil, nil, nil, nil, nil)

	_, rerr := s.pinProvider(&chatRequest{})
	if rerr == nil {
		t.Fatal("a stack with no serving provider started a run")
	}
	if rerr.code != http.StatusInternalServerError || rerr.msg != "no provider configured" {
		t.Fatalf("run error = %+v, want 500 'no provider configured'", rerr)
	}
}
