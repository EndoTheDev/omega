package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/EndoTheDev/omega/core"
)

// ViewToolName is the view tool's registered name: a one-tool run offers it beside the
// shell family, whatever the agent's tool selection says.
const ViewToolName = "view"

// ViewMedia is one file the view tool opened for the model during a call. Image carries
// the sniffed image content when the selected model sees images; Path, MediaType and
// Size name a video or a document the model accepts.
type ViewMedia struct {
	Path      string
	MediaType string
	Size      int64
	Image     *core.ImageContent
}

// ViewBox gathers the media one tool call stages for the model. The loop installs one
// per call (WithViewBox) and drains it when the call returns inline.
type ViewBox struct {
	mu    sync.Mutex
	media []ViewMedia
}

type viewBoxKey struct{}

// WithViewBox stamps box on ctx so a tool can stage media for the model.
func WithViewBox(ctx context.Context, box *ViewBox) context.Context {
	if box == nil {
		return ctx
	}
	return context.WithValue(ctx, viewBoxKey{}, box)
}

// StageViewMedia records one opened file on the call's ViewBox. It reports false when
// the call carries no box (a direct tool call outside the loop): the tool answer is
// then text only.
func StageViewMedia(ctx context.Context, m ViewMedia) bool {
	box, _ := ctx.Value(viewBoxKey{}).(*ViewBox)
	if box == nil {
		return false
	}
	box.mu.Lock()
	box.media = append(box.media, m)
	box.mu.Unlock()
	return true
}

// Take returns and clears the staged media.
func (b *ViewBox) Take() []ViewMedia {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.media
	b.media = nil
	return out
}

// ViewMessage builds the injected user message that carries staged media to the model:
// one [view] line per file, the image bytes in core.User.Images - the shape the
// provider wire already turns into image blocks. ok is false when media is empty.
func ViewMessage(media []ViewMedia) (core.User, bool) {
	if len(media) == 0 {
		return core.User{}, false
	}
	var text strings.Builder
	var images []core.ImageContent
	for i, m := range media {
		if i > 0 {
			text.WriteString("\n")
		}
		fmt.Fprintf(&text, "[view] %s (%s, %d bytes)", m.Path, m.MediaType, m.Size)
		if m.Image != nil {
			images = append(images, *m.Image)
		}
	}
	return core.NewUserWithImages(text.String(), images), true
}

// ViewUndelivered names the media a call staged when the call cannot hand it to the
// model (it converted to a background call, which settles as text outside the turn):
// one line per file so the answer never claims a delivery that did not happen.
func ViewUndelivered(media []ViewMedia) string {
	var text strings.Builder
	for i, m := range media {
		if i > 0 {
			text.WriteString("\n")
		}
		fmt.Fprintf(&text, "[view] %s (%s, %d bytes) was not delivered to the model: the call ran as a background call", m.Path, m.MediaType, m.Size)
	}
	return text.String()
}
