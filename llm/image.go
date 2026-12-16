package llm

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"github.com/EndoTheDev/omega/core"
	"os"
)

// imageMagic holds magic-byte signatures for supported image formats.
var imageMagic = []struct {
	MediaType string
	prefix    []byte
}{
	{"image/png", []byte{0x89, 0x50, 0x4e, 0x47}}, // \x89PNG
	{"image/jpeg", []byte{0xff, 0xd8, 0xff}},      // \xff\xd8\xff
	{"image/gif", []byte{'G', 'I', 'F', '8'}},     // GIF8
	{"image/webp", []byte{'R', 'I', 'F', 'F'}},    // RIFF....WEBP (check WEBP at offset 8)
	{"image/bmp", []byte{'B', 'M'}},               // BM
}

// MaxImageBytes is the maximum image file size accepted by DetectImage.
const MaxImageBytes = 20 * 1024 * 1024 // 20 MB

// DetectImage reads a file and returns core.ImageContent if it's a supported image
// format, or nil if it's not an image.
func DetectImage(path string) (*core.ImageContent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	img, err := DetectImageBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return img, nil
}

// DetectImageBytes sniffs raw image bytes and returns core.ImageContent if they carry a
// supported image format, or nil if they don't. The byte-level counterpart of
// DetectImage - same magic checks, same MaxImageBytes cap - shared by file loading and
// the webui's remote URL attachment.
func DetectImageBytes(data []byte) (*core.ImageContent, error) {
	if len(data) > MaxImageBytes {
		return nil, fmt.Errorf("image too large (%d bytes, max %d)", len(data), MaxImageBytes)
	}

	mediaType := ImageMediaType(data)
	if mediaType == "" {
		return nil, nil // not an image
	}

	return &core.ImageContent{
		MediaType: mediaType,
		Base64:    base64.StdEncoding.EncodeToString(data),
	}, nil
}

// ImageMediaType returns the media type of raw image bytes, or "" when the leading
// bytes carry no supported image signature. A caller holding only a file header can
// sniff it before paying for the whole file.
func ImageMediaType(data []byte) string {
	for _, sig := range imageMagic {
		if len(data) < len(sig.prefix) {
			continue
		}
		if !bytes.HasPrefix(data, sig.prefix) {
			continue
		}
		// WebP needs a secondary check: bytes 8-12 are "WEBP".
		if sig.MediaType == "image/webp" {
			if len(data) < 12 || string(data[8:12]) != "WEBP" {
				continue
			}
		}
		return sig.MediaType
	}
	return ""
}
