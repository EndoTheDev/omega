package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

// Capability flags a model registry entry carries for an input kind the view tool can
// open: still images, video and documents (PDF).
const (
	visionCapability   = "vision"
	videoCapability    = "video"
	documentCapability = "document"
)

// captionSwitch is the consumer-owned face a captioner MAY satisfy to report whether
// captioning is enabled.
// The host installs the captioner from boot so the vision_model knob can flip live,
// which makes "off" a state rather than a missing pointer: a captioner that answers
// false is skipped exactly like a nil one (images ride to the main provider and a blind
// model fails loudly - the documented fallback).
type captionSwitch interface {
	CaptioningEnabled() bool
}

// captionerActive reports whether the installed captioner should run.
func captionerActive(c core.Captioner) bool {
	if c == nil {
		return false
	}
	if sw, ok := c.(captionSwitch); ok {
		return sw.CaptioningEnabled()
	}
	return true
}

// modelHasCapability reports whether the run's SELECTED model declares capability.
func modelHasCapability(p Provider, capability string) bool {
	lp, ok := p.(ModelCapabilitiesProvider)
	if !ok {
		return false
	}
	entries, err := lp.ListModelEntries()
	if err != nil {
		return false
	}
	name := p.ModelName()
	for _, e := range entries {
		if e.Name != name {
			continue
		}
		for _, c := range e.Capabilities {
			if c == capability {
				return true
			}
		}
		return false
	}
	return false
}

// ModelSeesImages reports whether the selected model declares vision input: the
// captioner's question and the view tool's.
func ModelSeesImages(p Provider) bool { return modelHasCapability(p, visionCapability) }

// ModelSeesVideo reports whether the selected model declares video input.
func ModelSeesVideo(p Provider) bool { return modelHasCapability(p, videoCapability) }

// ModelTakesDocuments reports whether the selected model takes a PDF as a document.
func ModelTakesDocuments(p Provider) bool { return modelHasCapability(p, documentCapability) }

// captionProviderKey is the context key carrying the provider the run itself streams.
// An auxiliary lane stored under the "default" sentinel reads it per call, so the
// choice never freezes to whatever model (or provider instance) happened to be selected
// when the knob was saved.
type captionProviderKey struct{}

// WithCaptionProvider stamps the run's provider onto the context for the auxiliary.
func WithCaptionProvider(ctx context.Context, provider Provider) context.Context {
	if provider == nil {
		return ctx
	}
	return context.WithValue(ctx, captionProviderKey{}, provider)
}

// CaptionProvider returns the run provider WithCaptionProvider recorded.
func CaptionProvider(ctx context.Context) Provider {
	provider, _ := ctx.Value(captionProviderKey{}).(Provider)
	return provider
}

// WithRunProvider stamps the run's provider on a tool call context so the tool can ask
// the selected model's capabilities. It fills the same slot the captioner reads.
func WithRunProvider(ctx context.Context, provider Provider) context.Context {
	return WithCaptionProvider(ctx, provider)
}

// RunProvider returns the provider the run stamped on ctx, or nil outside a loop.
func RunProvider(ctx context.Context) Provider { return CaptionProvider(ctx) }

// runCaptionerKey is the context key carrying the run's image captioner for tools.
type runCaptionerKey struct{}

// WithRunCaptioner stamps the run's captioner on a tool call context, so a tool can ask
// whether a blind model can still receive an image through it.
func WithRunCaptioner(ctx context.Context, c core.Captioner) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, runCaptionerKey{}, c)
}

// RunHasCaptioner reports whether the run that stamped ctx carries a captioner that is
// switched on right now.
func RunHasCaptioner(ctx context.Context) bool {
	c, _ := ctx.Value(runCaptionerKey{}).(core.Captioner)
	return captionerActive(c)
}

// ModelCanReceiveImages reports whether image content can reach the run's selected
// model: the model declares vision, or an active captioner describes the image on its
// way to a blind model.
func ModelCanReceiveImages(ctx context.Context) bool {
	return ModelSeesImages(RunProvider(ctx)) || RunHasCaptioner(ctx)
}

// CaptionUser rewrites one image-carrying user message for the MAIN model when a
// captioner is active and the model is blind: each image is described once (the
// Captioner owns the cache) and the copy carries the caption as a text block with the
// binary stripped. A nil or off captioner, a message with no images, or a model the
// registry marks vision-capable leaves the message untouched.
func CaptionUser(ctx context.Context, c core.Captioner, provider Provider, u core.User) (core.User, error) {
	if !captionerActive(c) || len(u.Images) == 0 || ModelSeesImages(provider) {
		return u, nil
	}
	ctx = WithCaptionProvider(ctx, provider)
	blocks := make([]string, 0, len(u.Images)+1)
	if text := strings.TrimRight(u.Content, "\n"); text != "" {
		blocks = append(blocks, text)
	}
	for _, img := range u.Images {
		caption, err := c.Caption(ctx, img)
		if err != nil {
			return core.User{}, fmt.Errorf("image captioner: %w", err)
		}
		blocks = append(blocks, "[image: "+caption+"]")
	}
	captioned := u
	captioned.Content = strings.Join(blocks, "\n")
	captioned.Images = nil
	return captioned, nil
}

// applyCaptions rewrites image-carrying user messages for the MAIN model: each image is
// described once (the Captioner owns the cache) and the loop-visible copy carries the
// caption as a text block with the binary stripped, so a caption-only main model never
// receives image content. A main model the registry marks vision-capable is left alone
// - the pixels ride to it directly and the auxiliary hop is skipped (no duplicate image
// processing).
func (a *Agent) applyCaptions(ctx context.Context, provider Provider, messages []core.Message) ([]core.Message, error) {
	if !captionerActive(a.captioner) {
		return messages, nil
	}
	hasImages := false
	for _, m := range messages {
		if u, ok := m.(core.User); ok && len(u.Images) > 0 {
			hasImages = true
			break
		}
	}
	if !hasImages {
		return messages, nil
	}
	// The aux hop exists for a BLIND main model. When the selected model declares vision
	// in its registry, the pixels go to it directly: captioning would duplicate the image
	// work (two provider calls, two image passes) for a model that can already see.
	if ModelSeesImages(provider) {
		if a.logger != nil {
			a.logger.Printf("captioner: %s sees images - auxiliary vision hop skipped", provider.ModelName())
		}
		return messages, nil
	}
	ctx = WithCaptionProvider(ctx, provider)
	out := make([]core.Message, len(messages))
	copy(out, messages)
	for i, m := range out {
		u, ok := m.(core.User)
		if !ok || len(u.Images) == 0 {
			continue
		}
		captioned, err := CaptionUser(ctx, a.captioner, provider, u)
		if err != nil {
			return nil, err
		}
		out[i] = captioned
	}
	return out, nil
}

// CaptionStore persists computed captions keyed by image content. Implemented by the
// store extension as a separate narrow interface, so StoreProvider consumers never need
// to know captions exist.
type CaptionStore interface {
	// GetImageCaption returns the persisted caption for the image id.
	GetImageCaption(ctx context.Context, imageID string) (caption string, ok bool, err error)
	// SaveImageCaption persists one caption. Failure is logged and ignored by the
	// captioner - an unpersisted caption only costs a later re-caption, never the turn.
	SaveImageCaption(ctx context.Context, imageID, caption string) error
}
