package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/datadir"
	"github.com/EndoTheDev/omega/llm"
)

// videoMediaTypes maps the video extensions the view tool recognizes to their MIME type.
var videoMediaTypes = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/x-m4v",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
	".avi":  "video/x-msvideo",
	".mpg":  "video/mpeg",
	".mpeg": "video/mpeg",
}

// pdfMagic opens every PDF file.
var pdfMagic = []byte("%PDF-")

// errViewOutside refuses a view path that resolves outside the run's workspace: the
// same verdict the file explorer's read jail gives a path that escapes the root.
var errViewOutside = errors.New("path escapes the working directory")

// ViewTool is the one file tool that opens a file for the model's vision: an image, a
// PDF or a video. The bytes never ride the tool result; they ride the injected message
// the loop appends after it.
func (p *FileProvider) ViewTool() core.Tool {
	return core.Tool{
		Description: "Open a file for your vision: an image (png, jpeg, gif, webp, bmp), a PDF, or a video. The model receives the file to look at. When the selected model cannot take the file's kind, the answer is one line and the run continues.",
		Parameters: object(map[string]any{
			"path": prop("string", "Path of the file, relative to the workspace or absolute inside it."),
		}, "path"),
		Run:      p.RunView,
		ReadOnly: true,
	}
}

// RunView opens one file for the model. The path passes the same root jail and db-door
// guard the file reads pass; an image rides the injected message as image content, a
// video or PDF as a path reference when the selected model declares that input, and a
// model that cannot take the kind answers one line with no error.
func (p *FileProvider) RunView(ctx context.Context, args map[string]any) (string, error) {
	raw, err := argString(args, "path")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("path must not be empty")
	}
	path, err := resolveViewPath(ctx, raw)
	if err != nil {
		return "", err
	}
	if p.guard.DenyFile(path) {
		return "", datadir.DBDenied(path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("view %s: %w", raw, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("view %s: is a directory", raw)
	}
	return p.viewFile(ctx, path, info.Size())
}

// resolveViewPath roots a view path at the run's workspace and refuses anything that
// resolves outside it, with the root jail the file explorer's read half runs
// (validateRelPath, resolveUnderRoot, ensureUnderRoot). A run with no workspace root
// has no boundary to judge and keeps files.read's behavior: the path rides as given.
func resolveViewPath(ctx context.Context, path string) (string, error) {
	root := core.RunWorkspace(ctx)
	if root == "" {
		return path, nil
	}
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return "", errViewOutside
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return "", errViewOutside
	}
	clean, err := validateRelPath(rel)
	if err != nil {
		return "", fmt.Errorf("path refused: %v", err)
	}
	realRoot, resolved, err := resolveUnderRoot(root, clean)
	if err != nil {
		return "", fmt.Errorf("path refused: %v", err)
	}
	if err := ensureUnderRoot(realRoot, resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

func (p *FileProvider) viewFile(ctx context.Context, path string, size int64) (string, error) {
	head, err := sniffHead(path, 16)
	if err != nil {
		return "", fmt.Errorf("view %s: %w", path, err)
	}
	if llm.ImageMediaType(head) != "" {
		return openImage(ctx, path, size)
	}
	if bytes.HasPrefix(head, pdfMagic) {
		return openDocument(ctx, path, size)
	}
	if mediaType, ok := videoMediaTypes[strings.ToLower(filepath.Ext(path))]; ok {
		return openVideo(ctx, path, size, mediaType)
	}
	return fmt.Sprintf("view cannot open %s: not an image, PDF or video", path), nil
}

// openImage reads the whole image and stages it as image content when the run can
// deliver an image to its model: a vision model gets the pixels, a blind model with an
// active captioner gets the caption the loop builds through agent.CaptionUser.
func openImage(ctx context.Context, path string, size int64) (string, error) {
	if !agent.ModelCanReceiveImages(ctx) {
		return fmt.Sprintf("the selected model cannot see images and no captioner is active - view cannot open %s", path), nil
	}
	img, err := llm.DetectImage(path)
	if err != nil {
		return "", err
	}
	if img == nil {
		return fmt.Sprintf("view cannot open %s: not an image, PDF or video", path), nil
	}
	return stageView(ctx, "image", agent.ViewMedia{Path: path, MediaType: img.MediaType, Size: size, Image: img}), nil
}

// openDocument stages the PDF path when the selected model takes documents.
func openDocument(ctx context.Context, path string, size int64) (string, error) {
	if !agent.ModelTakesDocuments(agent.RunProvider(ctx)) {
		return fmt.Sprintf("the selected model cannot take a PDF as a document - view cannot open %s", path), nil
	}
	return stageView(ctx, "PDF", agent.ViewMedia{Path: path, MediaType: "application/pdf", Size: size}), nil
}

// openVideo stages the video path when the selected model accepts video input.
func openVideo(ctx context.Context, path string, size int64, mediaType string) (string, error) {
	if !agent.ModelSeesVideo(agent.RunProvider(ctx)) {
		return fmt.Sprintf("the selected model cannot handle video - view cannot open %s", path), nil
	}
	return stageView(ctx, "video", agent.ViewMedia{Path: path, MediaType: mediaType, Size: size}), nil
}

// stageView hands one opened file to the call's view box and answers the tool result
// line. The delivery line appears only when the loop can actually inject the file: a
// call with no view channel (a direct call outside the loop) says the media was not
// delivered instead of claiming it was.
func stageView(ctx context.Context, kind string, m agent.ViewMedia) string {
	if agent.StageViewMedia(ctx, m) {
		return fmt.Sprintf("opened %s %s (%s, %d bytes) for the model", kind, m.Path, m.MediaType, m.Size)
	}
	return fmt.Sprintf("view opened %s %s (%s, %d bytes) but the media was not delivered to the model - this call has no view channel", kind, m.Path, m.MediaType, m.Size)
}

// sniffHead reads the file's leading bytes: enough for the image, PDF and signature
// checks without loading a large video just to classify it.
func sniffHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	k, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:k], nil
}
