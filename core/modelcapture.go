package core

// The developer panel's capture contract: ONE model call, exactly as the loop sent it.
// The capture is ALWAYS ON; the settings switch only shows or hides the panel that reads
// it. Live copies are bounded by the reader (64 captures, 256 KB of section text each, a
// visible truncation marker); the session file keeps the untruncated copy.
//
// Sections carry the wire in parts so a reader can bill each part by itself. Tokens is an
// estimate (the wire has no per-section meter); Usage carries the model's own report once
// it lands.

type CaptureSection struct {
	Name   string `json:"name"`
	Order  int    `json:"order"`
	Tokens int    `json:"tokens"`
	Bytes  int    `json:"bytes"`
	Text   string `json:"text"`
	// TextSameAsPrevious marks a stored section whose text repeats the record before it in
	// the chat: the text is stored once per chat and the reader resolves the mark.
	TextSameAsPrevious bool `json:"text_same_as_previous,omitempty"`
	// Truncated marks a LIVE copy shortened at the ring's ceiling.
	Truncated bool `json:"truncated,omitempty"`
}

// CaptureUsage is the call's own token report, filled when the stream ends.
// CachedTokens is the part of the prompt the provider already had read; nil when the
// provider sent no figure, never a zero for a missing one.
type CaptureUsage struct {
	PromptTokens     int  `json:"prompt_tokens"`
	CompletionTokens int  `json:"completion_tokens"`
	CachedTokens     *int `json:"cached_tokens,omitempty"`
}

// ModelCapture is one model request plus whatever came back.
type ModelCapture struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	Session string `json:"session,omitempty"`
	Origin  string `json:"origin,omitempty"`
	Turn    int    `json:"turn"`
	Model   string `json:"model"`

	Sections []CaptureSection `json:"sections"`
	Tools    []string         `json:"tools,omitempty"`
	// Bytes is the total wire size before any truncation.
	Bytes int `json:"bytes"`
	// Truncated marks a LIVE copy that hit the 256 KB ceiling; the session copy is whole.
	Truncated bool `json:"truncated,omitempty"`

	// The response half.
	Status       string       `json:"status,omitempty"` // "ok", "error"
	FinishReason string       `json:"finish_reason,omitempty"`
	Error        string       `json:"error,omitempty"`
	DurationMs   int64        `json:"duration_ms,omitempty"`
	Usage        CaptureUsage `json:"usage"`
	// Answer is what this call answered, rendered as the next call's history renders it:
	// its text plus any tool call it made. A call that answered with a call alone still
	// leaves an answer; the wire holds what was SENT, the answer is what came back.
	Answer string `json:"answer,omitempty"`
	// AnswerTruncated marks a LIVE copy whose answer hit the ring's ceiling.
	AnswerTruncated bool `json:"answer_truncated,omitempty"`
}

// ModelRequestEvent carries the capture to the spine. The payload rides `json:"-"`: the run
// forwards every event to the chat SSE stream, and a prompt can be megabytes. The panel
// reads the capture from the observability ring, never from the chat stream.
type ModelRequestEvent struct {
	Type    string       `json:"type"`
	Capture ModelCapture `json:"-"`
}

func (ModelRequestEvent) isEvent() {}

// ModelResponseEvent reports what came back: status, finish reason, duration and usage.
type ModelResponseEvent struct {
	Type             string `json:"type"`
	CaptureID        string `json:"capture_id,omitempty"`
	Status           string `json:"status,omitempty"`
	FinishReason     string `json:"finish_reason,omitempty"`
	Error            string `json:"error,omitempty"`
	DurationMs       int64  `json:"duration_ms,omitempty"`
	PromptTokens     int    `json:"prompt_tokens,omitempty"`
	CompletionTokens int    `json:"completion_tokens,omitempty"`
	CachedTokens     *int   `json:"cached_tokens,omitempty"`
	// Answer rides json:"-" like the capture: the chat SSE forwards every event, and the
	// answer is already on that stream as its own chunks. Only the capture observer reads it.
	Answer string `json:"-"`
}

func (ModelResponseEvent) isEvent() {}
