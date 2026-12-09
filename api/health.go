package api

// The health popover's sourced facts. The /health body and the pushed health topic
// share ONE body (api/ws.go healthState), so a reconnect fetch and the 5s frames can
// never disagree.

import (
	"context"
	"encoding/json"
	"io/fs"
	"strings"
	"time"

	"github.com/EndoTheDev/omega/agent"
	agentapi "github.com/EndoTheDev/omega/agent/api"
)

// healthProbeInterval is the provider reachability ladder.
const healthProbeInterval = 60 * time.Second

// storeProbeBudget bounds the store ping. A health read is one frame on
// a 5s heartbeat and one reconnect fetch - a wedged database must not
// hold either, so a ping that cannot answer inside this budget is
// reported unhealthy with the timeout as its detail.
const storeProbeBudget = 2 * time.Second

// lastErrorCap caps the last-error message on the wire (runes).
const lastErrorCap = 240

// monitorHealth runs the provider probe on its ladder until the server
// context ends. Started by Serve after the listener is up - the
// goroutine fence (mount never starts background work; the host does).
func (s *Server) monitorHealth(ctx context.Context) {
	s.probeProvider(ctx)
	ticker := time.NewTicker(healthProbeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.probeProvider(ctx)
		}
	}
}

// probeProvider asks the provider for its model list and caches the verdict.
// ModelInfo would be the wrong probe - it 404s on every non-ollama host
// (openai/anthropic/keypool-fronted lanes do not serve /api/show), which would paint a
// perfectly healthy provider "not reachable".
func (s *Server) probeProvider(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	ag := s.Agent()
	if ag == nil {
		return
	}
	provider := ag.Provider()
	if provider == nil {
		return
	}
	fact := &agentapi.HealthProvider{CheckedAt: time.Now().Unix()}
	if _, err := provider.ListModels(); err != nil {
		fact.Detail = clampOneLine(err.Error(), lastErrorCap)
	} else {
		fact.Reachable = true
	}
	s.healthMu.Lock()
	s.healthProvider = fact
	s.healthMu.Unlock()
}

// providerHealth returns a copy of the cached verdict, or nil before the first probe.
func (s *Server) providerHealth() *agentapi.HealthProvider {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if s.healthProvider == nil {
		return nil
	}
	fact := *s.healthProvider
	return &fact
}

// databaseHealth reads the store seam's fact: the module's state (on or off) and, when
// the mounted store carries the optional agent.StorePinger upgrade, whether its database
// answered a round trip on this very health read. A store that is off is a healthy state
// - the body says so instead of dropping the fact, so a lane whose chat cannot open a
// session never reports a plain "ok" with nothing beside it. Nil only for a process with
// no seam source at all (a directly constructed Server, no Context and no store): the
// body then stays the shape it had before the fact existed.
func (s *Server) databaseHealth() *agentapi.HealthDatabase {
	store := s.Store()
	if store == nil {
		if s.LiveServices() == nil {
			return nil
		}
		off := true
		return &agentapi.HealthDatabase{State: "off", Healthy: &off}
	}
	fact := &agentapi.HealthDatabase{State: "on"}
	pinger, ok := store.(agent.StorePinger)
	if !ok {
		return fact
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeProbeBudget)
	defer cancel()
	if err := pinger.Ping(ctx); err != nil {
		down := false
		fact.Healthy = &down
		fact.Detail = clampOneLine(err.Error(), lastErrorCap)
		return fact
	}
	up := true
	fact.Healthy = &up
	return fact
}

// lastErrorFact reads the logger seam's newest error through the optional. Nil when no
// logger is mounted or it does not carry the upgrade; a sourced fact with an EMPTY
// message when the logger has recorded no error since it opened (the popover renders
// that as "none", not as a gap).
func (s *Server) lastErrorFact() *agentapi.HealthError {
	logger := s.Logger()
	if logger == nil {
		return nil
	}
	records, ok := logger.(agent.LoggerLastError)
	if !ok {
		return nil
	}
	message, at, has := records.LastError()
	if !has {
		return &agentapi.HealthError{}
	}
	return &agentapi.HealthError{Message: clampOneLine(message, lastErrorCap), At: at.Unix()}
}

// clampOneLine flattens a message onto one line and caps it at n runes.
func clampOneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// bundleStampCap bounds the stamp /health will echo. The value is build output, but a
// health body must never carry an arbitrary payload from build.json.
const bundleStampCap = 64

// bundleStamp is the build identity of the SPA this process SERVES, read once from the
// embedded bundle's build.json (the webui build writes it beside index.html). The page
// compiles the same value into its own JS, so a cached page beside a newer server reads
// stale. Empty on a bundle that carries none (an older lane): no claim beats a guess.
func (s *Server) bundleStamp() string {
	s.bundleOnce.Do(func() { s.bundle = readBundleStamp(webuiFS) })
	return s.bundle
}

// readBundleStamp reads build.json from a bundle FS: absent, unreadable or malformed all
// mean the bundle names no build, which reads as no claim rather than as a mismatch.
func readBundleStamp(fsys fs.FS) string {
	b, err := fs.ReadFile(fsys, "build.json")
	if err != nil {
		return ""
	}
	var body struct {
		Build string `json:"build"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		return ""
	}
	stamp := strings.TrimSpace(body.Build)
	if stamp == "" || len(stamp) > bundleStampCap {
		return ""
	}
	return stamp
}
