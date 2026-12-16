package files

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

// viewCapsFake is the scripted provider with the capability registry face the view tool
// asks: the selected model declares exactly caps.
type viewCapsFake struct {
	*testutil.Fake[agent.Provider]
	caps []string
}

func (p *viewCapsFake) ListModelEntries() ([]core.ModelEntry, error) {
	return []core.ModelEntry{{Name: p.ModelName(), Capabilities: p.caps}}, nil
}

type viewRunResult struct {
	result    core.ToolResult
	hasResult bool
	messages  []core.Message
	finish    string
	calls     int
}

// runViewCall drives one view call through the real mounted files capsule and the
// production loop: the model calls view on args, then answers "done".
func runViewCall(t *testing.T, root string, caps []string, args map[string]any) viewRunResult {
	t.Helper()
	return runViewTurn(t, root, caps, args, nil)
}

// runViewTurn is runViewCall with an optional captioner installed on the run.
func runViewTurn(t *testing.T, root string, caps []string, args map[string]any, captioner core.Captioner) viewRunResult {
	t.Helper()
	mctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{NewPlugin()}, mctx, nil, nil); err != nil {
		t.Fatalf("mount: %v", err)
	}
	fake := &viewCapsFake{
		Fake: testutil.NewScripts[agent.Provider]("view-model",
			[]core.ProviderStreamEvent{
				core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "v1", Name: agent.ViewToolName, Arguments: args}},
				core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
			},
			[]core.ProviderStreamEvent{
				core.ResponseChunk{Type: "response_chunk", Content: "done"},
				core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
			},
		),
		caps: caps,
	}
	events := make(chan core.Event, 256)
	done := make(chan struct{})
	go func() {
		defer close(events)
		defer close(done)
		loop.Loop{}.Run(core.WithRunWorkspace(context.Background(), root, ""), agent.LoopOptions{
			Provider:      agent.Provider(fake),
			Messages:      []core.Message{core.NewUser("look at this file")},
			ToolProviders: mctx.ToolProviders,
			Captioner:     captioner,
			MaxTurns:      5,
			Events:        events,
		})
	}()
	var out viewRunResult
	for e := range events {
		switch v := e.(type) {
		case core.ToolResultEvent:
			out.result = v.Message
			out.hasResult = true
		case core.AgentEnd:
			out.finish = v.FinishReason
		}
	}
	<-done
	out.messages = fake.LastMessages
	out.calls = fake.Calls()
	return out
}

// viewInjectedUser returns the injected user message the loop appends after a view call.
func viewInjectedUser(msgs []core.Message) (core.User, bool) {
	for _, m := range msgs {
		u, ok := m.(core.User)
		if !ok {
			continue
		}
		if strings.HasPrefix(u.Content, "[view] ") {
			return u, true
		}
	}
	return core.User{}, false
}

func writeViewFixture(t *testing.T, root, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write fixture %s: %v", name, err)
	}
	return path
}

// TestViewImageReachesTheModelAsImageContent: an image opened through view arrives at the
// provider as image content on the injected message (core.User.Images), not a text
// placeholder.
func TestViewImageReachesTheModelAsImageContent(t *testing.T) {
	root := t.TempDir()
	img := []byte("\x89PNG\r\n\x1a\nfixture-image-bytes")
	writeViewFixture(t, root, "shot.png", img)

	out := runViewCall(t, root, []string{"vision"}, map[string]any{"path": "shot.png"})
	if !out.hasResult || out.result.IsError {
		t.Fatalf("view result = %+v (has=%v), want a non-error result", out.result, out.hasResult)
	}
	if out.finish != "stop" || out.calls != 2 {
		t.Fatalf("finish=%q calls=%d, want stop and 2 provider calls", out.finish, out.calls)
	}
	u, ok := viewInjectedUser(out.messages)
	if !ok {
		t.Fatalf("the model's wire carries no injected view message: %+v", out.messages)
	}
	if len(u.Images) != 1 {
		t.Fatalf("injected user images = %d, want 1", len(u.Images))
	}
	if u.Images[0].MediaType != "image/png" {
		t.Errorf("image media type = %q, want image/png", u.Images[0].MediaType)
	}
	if want := base64.StdEncoding.EncodeToString(img); u.Images[0].Base64 != want {
		t.Errorf("image base64 = %q, want the file bytes %q", u.Images[0].Base64, want)
	}
	if !strings.Contains(u.Content, "shot.png") {
		t.Errorf("injected message content = %q, want the image path", u.Content)
	}
}

// TestViewImageOnABlindModelAnswersOneLine: a model without the vision flag gets one
// line and no image content, and the run goes on.
func TestViewImageOnABlindModelAnswersOneLine(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "shot.png", []byte("\x89PNG\r\n\x1a\nfixture-image-bytes"))

	out := runViewCall(t, root, nil, map[string]any{"path": "shot.png"})
	if !out.hasResult || out.result.IsError {
		t.Fatalf("view result = %+v (has=%v), want a non-error one-line result", out.result, out.hasResult)
	}
	if strings.Contains(out.result.Content, "\n") {
		t.Fatalf("blind-model answer = %q, want one line", out.result.Content)
	}
	if !strings.Contains(out.result.Content, "cannot see images") {
		t.Errorf("blind-model answer = %q, want the cannot-see-images line", out.result.Content)
	}
	if out.finish != "stop" || out.calls != 2 {
		t.Fatalf("finish=%q calls=%d, want stop and 2 provider calls", out.finish, out.calls)
	}
	if _, ok := viewInjectedUser(out.messages); ok {
		t.Fatalf("a blind model received an injected view message: %+v", out.messages)
	}
}

// viewFakeCaptioner is an active captioner a blind-model run installs.
type viewFakeCaptioner struct {
	caption string
	calls   int
}

func (c *viewFakeCaptioner) Caption(_ context.Context, _ core.ImageContent) (string, error) {
	c.calls++
	return c.caption, nil
}

// TestViewImageOnABlindModelWithCaptionerReachesTheModelAsCaption: on a blind main
// model with an active captioner, view stages the image and the loop captions the
// injected message - the provider sees the caption text, no image bytes and no refusal.
func TestViewImageOnABlindModelWithCaptionerReachesTheModelAsCaption(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "shot.png", []byte("\x89PNG\r\n\x1a\nfixture-image-bytes"))
	cap := &viewFakeCaptioner{caption: "a drawn red square"}

	out := runViewTurn(t, root, nil, map[string]any{"path": "shot.png"}, cap)
	if !out.hasResult || out.result.IsError {
		t.Fatalf("view result = %+v (has=%v), want a non-error result", out.result, out.hasResult)
	}
	if strings.Contains(out.result.Content, "cannot see images") {
		t.Fatalf("a blind model with an active captioner refused the image: %q", out.result.Content)
	}
	if cap.calls != 1 {
		t.Fatalf("captioner calls = %d, want 1", cap.calls)
	}
	u, ok := viewInjectedUser(out.messages)
	if !ok {
		t.Fatalf("the model's wire carries no injected view message: %+v", out.messages)
	}
	if len(u.Images) != 0 {
		t.Fatalf("captioned view message kept %d image blocks, want none", len(u.Images))
	}
	if !strings.Contains(u.Content, "[image: a drawn red square]") {
		t.Errorf("injected message = %q, want the captioner's text", u.Content)
	}
	if out.finish != "stop" || out.calls != 2 {
		t.Fatalf("finish=%q calls=%d, want stop and 2 provider calls", out.finish, out.calls)
	}
}

// TestViewFirstCallInABatchKeepsToolResultsTogether: a view call that is not last in
// its turn does not split the tool-result batch: both results stay consecutive and the
// one injected [view] message follows them.
func TestViewFirstCallInABatchKeepsToolResultsTogether(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "shot.png", []byte("\x89PNG\r\n\x1a\nfixture-image-bytes"))
	writeViewFixture(t, root, "note.txt", []byte("hello from note\n"))

	mctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{NewPlugin()}, mctx, nil, nil); err != nil {
		t.Fatalf("mount: %v", err)
	}
	fake := &viewCapsFake{
		Fake: testutil.NewScripts[agent.Provider]("view-model",
			[]core.ProviderStreamEvent{
				core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "v1", Name: agent.ViewToolName, Arguments: map[string]any{"path": "shot.png"}}},
				core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "r1", Name: "files.read", Arguments: map[string]any{"path": "note.txt"}}},
				core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
			},
			[]core.ProviderStreamEvent{
				core.ResponseChunk{Type: "response_chunk", Content: "done"},
				core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
			},
		),
		caps: []string{"vision"},
	}
	events := make(chan core.Event, 256)
	done := make(chan struct{})
	go func() {
		defer close(events)
		defer close(done)
		loop.Loop{}.Run(core.WithRunWorkspace(context.Background(), root, ""), agent.LoopOptions{
			Provider:      agent.Provider(fake),
			Messages:      []core.Message{core.NewUser("look at these")},
			ToolProviders: mctx.ToolProviders,
			MaxTurns:      5,
			Events:        events,
		})
	}()
	for range events {
	}
	<-done

	var resultAt []int
	injectedAt := -1
	for i, m := range fake.LastMessages {
		switch v := m.(type) {
		case core.ToolResult:
			if v.ToolCallID == "v1" || v.ToolCallID == "r1" {
				resultAt = append(resultAt, i)
			}
		case core.User:
			if strings.HasPrefix(v.Content, "[view] ") {
				injectedAt = i
			}
		}
	}
	if len(resultAt) != 2 {
		t.Fatalf("the provider wire holds %d of the batch's tool results, want 2", len(resultAt))
	}
	if resultAt[1] != resultAt[0]+1 {
		t.Fatalf("tool results sit at %v, want consecutive - the wire folds a tool-result batch", resultAt)
	}
	if injectedAt < 0 {
		t.Fatalf("the model's wire carries no injected view message: %+v", fake.LastMessages)
	}
	if injectedAt < resultAt[1] {
		t.Fatalf("injected view message at %d lands before the last tool result at %d", injectedAt, resultAt[1])
	}
}

// TestViewOutsideALoopSaysTheMediaWasNotDelivered: a direct call with no view channel
// answers that the media was not delivered instead of claiming it reached the model.
func TestViewOutsideALoopSaysTheMediaWasNotDelivered(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "shot.png", []byte("\x89PNG\r\n\x1a\nfixture-image-bytes"))
	fake := &viewCapsFake{
		Fake: testutil.New[agent.Provider]("view-model", core.StreamEnd{Type: "stream_end", FinishReason: "stop"}),
		caps: []string{"vision"},
	}
	ctx := agent.WithRunProvider(core.WithRunWorkspace(context.Background(), root, ""), fake)
	text, err := (&FileProvider{}).RunView(ctx, map[string]any{"path": "shot.png"})
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if !strings.Contains(text, "not delivered") {
		t.Errorf("answer = %q, want the media-was-not-delivered line", text)
	}
}

// TestViewPDFOnAModelWithoutDocumentsAnswersOneLine: a model that cannot take a PDF as a
// document gets one line and the run continues.
func TestViewPDFOnAModelWithoutDocumentsAnswersOneLine(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "doc.pdf", []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n"))

	out := runViewCall(t, root, []string{"vision"}, map[string]any{"path": "doc.pdf"})
	if !out.hasResult || out.result.IsError {
		t.Fatalf("view result = %+v (has=%v), want a non-error one-line result", out.result, out.hasResult)
	}
	if strings.Contains(out.result.Content, "\n") {
		t.Fatalf("pdf answer = %q, want one line", out.result.Content)
	}
	if !strings.Contains(out.result.Content, "cannot take a PDF as a document") {
		t.Errorf("pdf answer = %q, want the cannot-take-a-PDF line", out.result.Content)
	}
	if out.finish != "stop" || out.calls != 2 {
		t.Fatalf("finish=%q calls=%d, want stop and 2 provider calls", out.finish, out.calls)
	}
	if _, ok := viewInjectedUser(out.messages); ok {
		t.Fatalf("a model without documents received an injected view message: %+v", out.messages)
	}
}

// TestViewPDFOnAModelWithDocumentsReachesTheModelAsAPath: a model declaring document
// input receives the PDF path through the injected message.
func TestViewPDFOnAModelWithDocumentsReachesTheModelAsAPath(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "doc.pdf", []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n"))

	out := runViewCall(t, root, []string{"document"}, map[string]any{"path": "doc.pdf"})
	if !out.hasResult || out.result.IsError {
		t.Fatalf("view result = %+v (has=%v), want a non-error result", out.result, out.hasResult)
	}
	u, ok := viewInjectedUser(out.messages)
	if !ok {
		t.Fatalf("the model's wire carries no injected view message: %+v", out.messages)
	}
	if !strings.Contains(u.Content, "doc.pdf") || !strings.Contains(u.Content, "application/pdf") {
		t.Errorf("injected message = %q, want the PDF path and its media type", u.Content)
	}
	if len(u.Images) != 0 {
		t.Errorf("document injected %d image blocks, want none", len(u.Images))
	}
}

// TestViewVideoOnAModelWithoutVideoAnswersOneLine: a model that cannot handle video gets
// one line and the run continues.
func TestViewVideoOnAModelWithoutVideoAnswersOneLine(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "clip.mp4", []byte("\x00\x00\x00\x18ftypmp42fixture"))

	out := runViewCall(t, root, []string{"vision"}, map[string]any{"path": "clip.mp4"})
	if !out.hasResult || out.result.IsError {
		t.Fatalf("view result = %+v (has=%v), want a non-error one-line result", out.result, out.hasResult)
	}
	if strings.Contains(out.result.Content, "\n") {
		t.Fatalf("video answer = %q, want one line", out.result.Content)
	}
	if !strings.Contains(out.result.Content, "cannot handle video") {
		t.Errorf("video answer = %q, want the cannot-handle-video line", out.result.Content)
	}
	if out.finish != "stop" || out.calls != 2 {
		t.Fatalf("finish=%q calls=%d, want stop and 2 provider calls", out.finish, out.calls)
	}
	if _, ok := viewInjectedUser(out.messages); ok {
		t.Fatalf("a model without video received an injected view message: %+v", out.messages)
	}
}

// TestViewVideoReachesTheModelAsAPathThroughTheInjectedMessage: a model that accepts
// video receives the video path through the injected message seam.
func TestViewVideoReachesTheModelAsAPathThroughTheInjectedMessage(t *testing.T) {
	root := t.TempDir()
	writeViewFixture(t, root, "clip.mp4", []byte("\x00\x00\x00\x18ftypmp42fixture"))

	out := runViewCall(t, root, []string{"video"}, map[string]any{"path": "clip.mp4"})
	if !out.hasResult || out.result.IsError {
		t.Fatalf("view result = %+v (has=%v), want a non-error result", out.result, out.hasResult)
	}
	u, ok := viewInjectedUser(out.messages)
	if !ok {
		t.Fatalf("the model's wire carries no injected view message: %+v", out.messages)
	}
	if !strings.Contains(u.Content, "clip.mp4") || !strings.Contains(u.Content, "video/mp4") {
		t.Errorf("injected message = %q, want the video path and its media type", u.Content)
	}
	if len(u.Images) != 0 {
		t.Errorf("video injected %d image blocks, want none", len(u.Images))
	}
}

// TestViewRefusesAPathOutsideTheWorkspace: the view path passes the file explorer's root
// jail - a traversal, an absolute path outside the root and a symlink escape all refuse
// with the same verdict the file routes give, while an absolute path inside resolves.
func TestViewRefusesAPathOutsideTheWorkspace(t *testing.T) {
	ws := t.TempDir()
	outsideDir := t.TempDir()
	outside := writeViewFixture(t, outsideDir, "shot.png", []byte("\x89PNG\r\n\x1a\noutside"))
	inside := writeViewFixture(t, ws, "shot.png", []byte("\x89PNG\r\n\x1a\ninside"))

	p := &FileProvider{}
	ctx := core.WithRunWorkspace(context.Background(), ws, "")

	for _, path := range []string{"../shot.png", outside} {
		_, err := p.RunView(ctx, map[string]any{"path": path})
		if err == nil || !strings.Contains(err.Error(), "path escapes the working directory") {
			t.Errorf("view %q: err = %v, want the escapes-the-working-directory refusal", path, err)
		}
	}

	if _, err := p.RunView(ctx, map[string]any{"path": inside}); err != nil {
		t.Errorf("view of an absolute in-root path: %v", err)
	}

	link := filepath.Join(ws, "escape.png")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable on this host: %v", err)
	}
	if _, err := p.RunView(ctx, map[string]any{"path": "escape.png"}); err == nil || !strings.Contains(err.Error(), "path escapes the working directory") {
		t.Errorf("view of a symlink escape: err = %v, want the escapes-the-working-directory refusal", err)
	}
}

// viewShellTools is the shell family the one-tool mode keeps beside view.
type viewShellTools struct{}

func (viewShellTools) Tools() map[string]core.Tool {
	return map[string]core.Tool{
		"shell.run":  {Description: "run a command"},
		"shell.list": {Description: "list background commands"},
		"shell.read": {Description: "read a command log"},
		"shell.kill": {Description: "stop a background command"},
	}
}

// offeredToolNames runs one turn and returns the sorted tool names the provider saw.
func offeredToolNames(t *testing.T, providers []core.ToolProvider, mode string) []string {
	t.Helper()
	provider := testutil.New[agent.Provider]("plain", core.StreamEnd{Type: "stream_end", FinishReason: "stop"})
	events := make(chan core.Event, 64)
	done := make(chan struct{})
	go func() {
		defer close(events)
		defer close(done)
		loop.Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("hi")},
			ToolProviders: providers,
			Mode:          mode,
			MaxTurns:      2,
			Events:        events,
		})
	}()
	for range events {
	}
	<-done
	names := make([]string, 0, len(provider.LastTools))
	for _, schema := range provider.LastTools {
		names = append(names, schema.Name)
	}
	sort.Strings(names)
	return names
}

// TestViewOneToolRunOffersShellAndView: the one-tool run list holds exactly the shell
// family plus view; normal mode offers view beside the selected tools.
func TestViewOneToolRunOffersShellAndView(t *testing.T) {
	mctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{NewPlugin()}, mctx, nil, nil); err != nil {
		t.Fatalf("mount: %v", err)
	}
	providers := append(append([]core.ToolProvider(nil), mctx.ToolProviders...), viewShellTools{})

	want := []string{"shell.kill", "shell.list", "shell.read", "shell.run", agent.ViewToolName}
	if got := offeredToolNames(t, providers, agent.ModeOneTool); !reflect.DeepEqual(got, want) {
		t.Fatalf("one-tool offered tools = %v, want exactly %v", got, want)
	}

	got := offeredToolNames(t, providers, agent.ModeNormal)
	for _, name := range []string{agent.ViewToolName, "files.read", "shell.run"} {
		found := false
		for _, n := range got {
			if n == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("normal mode offered tools = %v, want %s among them", got, name)
		}
	}
}
