package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newArchiveFile creates a temp file with the given content and returns its path.
func newArchiveFile(t *testing.T, content []byte) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "archive.tar.gz")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	return p
}

// checksumServer serves the given checksums.txt body.
func checksumServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The real contract: the caller passes the bare platform tag from assetNameForOS
// ("linux_arm64"), and checksums.txt lines carry the full release filename
// ("omega-v0.6.1-linux_arm64.tar.gz") - which CONTAINS the tag but never ends with it.

func TestVerifyChecksumMatch(t *testing.T) {
	content := []byte("fake archive content")
	archivePath := newArchiveFile(t, content)

	h := sha256.Sum256(content)
	realHash := hex.EncodeToString(h[:])
	assetName := "linux_arm64"

	body := fmt.Sprintf("abc123  omega-v0.6.1-darwin_arm64.tar.gz\n%s  omega-v0.6.1-%s.tar.gz\n", realHash, assetName)
	srv := checksumServer(t, body)

	if err := verifyChecksum(archivePath, srv.URL, assetName); err != nil {
		t.Fatalf("verifyChecksum returned error on match: %v", err)
	}
}

func TestVerifyChecksumMismatch(t *testing.T) {
	content := []byte("fake archive content")
	archivePath := newArchiveFile(t, content)
	assetName := "linux_arm64"

	body := "0000000000000000000000000000000000000000000000000000000000000000  omega-v0.6.1-linux_arm64.tar.gz\n"
	srv := checksumServer(t, body)

	err := verifyChecksum(archivePath, srv.URL, assetName)
	if err == nil {
		t.Fatal("verifyChecksum returned nil on mismatch, want error")
	}
	if !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("verifyChecksum error = %q, want substring 'checksum mismatch'", err.Error())
	}
}

func TestVerifyChecksumNoEntry(t *testing.T) {
	content := []byte("fake archive content")
	archivePath := newArchiveFile(t, content)
	assetName := "linux_arm64"

	body := "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789  omega-v0.6.1-windows_amd64.zip\n"
	srv := checksumServer(t, body)

	err := verifyChecksum(archivePath, srv.URL, assetName)
	if err == nil {
		t.Fatal("verifyChecksum returned nil on missing entry, want error")
	}
	if !strings.Contains(err.Error(), "no entry") {
		t.Errorf("verifyChecksum error = %q, want substring 'no entry'", err.Error())
	}
}

func TestVerifyChecksumHTTPError(t *testing.T) {
	content := []byte("fake archive content")
	archivePath := newArchiveFile(t, content)
	assetName := "linux_arm64"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	err := verifyChecksum(archivePath, srv.URL, assetName)
	if err == nil {
		t.Fatal("verifyChecksum returned nil on HTTP 500, want error")
	}
	if !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("verifyChecksum error = %q, want substring 'HTTP 500'", err.Error())
	}
}

// checksums.txt lists release assets, nothing else: one line per published
// archive. The caller passes the bare goos_goarch tag from assetNameForOS and
// the matcher takes the FIRST line whose filename carries it, so a line may
// only carry a tag that belongs to it - the desktop archives are named
// desktop-linux-<arch> (dash), which keeps them off the server archive's
// linux_<arch> (underscore) entry.

// TestVerifyChecksumReleaseFilenameShape runs the matcher over the file
// scripts/release-checksums.sh writes for a release that ships both desktop
// families and both darwin tags. The desktop lines sort ahead of the server
// archives, so a matcher that picks the wrong line reads a decoy hash.
func TestVerifyChecksumReleaseFilenameShape(t *testing.T) {
	// Generator order: the zip assets, then the tar.gz assets, C-collated.
	files := []string{
		"omega-v0.19.3-windows-desktop.zip",
		"omega-v0.19.3-windows_amd64.zip",
		"omega-v0.19.3-desktop-linux-amd64.tar.gz",
		"omega-v0.19.3-desktop-linux-arm64.tar.gz",
		"omega-v0.19.3-darwin_amd64.tar.gz",
		"omega-v0.19.3-darwin_arm64.tar.gz",
		"omega-v0.19.3-linux_amd64.tar.gz",
		"omega-v0.19.3-linux_arm64.tar.gz",
	}
	decoy := strings.Repeat("0", 64)
	for _, tc := range []struct{ assetName, assetFile string }{
		{"windows_amd64", "omega-v0.19.3-windows_amd64.zip"},
		{"darwin_arm64", "omega-v0.19.3-darwin_arm64.tar.gz"},
		{"linux_amd64", "omega-v0.19.3-linux_amd64.tar.gz"},
		{"linux_arm64", "omega-v0.19.3-linux_arm64.tar.gz"},
	} {
		t.Run(tc.assetFile, func(t *testing.T) {
			content := []byte("fake archive " + tc.assetFile)
			archivePath := newArchiveFile(t, content)
			h := sha256.Sum256(content)
			realHash := hex.EncodeToString(h[:])

			var b strings.Builder
			for _, name := range files {
				hash := decoy
				if name == tc.assetFile {
					hash = realHash
				}
				fmt.Fprintf(&b, "%s  %s\n", hash, name)
			}
			srv := checksumServer(t, b.String())

			if err := verifyChecksum(archivePath, srv.URL, tc.assetName); err != nil {
				t.Fatalf("verifyChecksum failed on the release-file shape: %v", err)
			}
		})
	}
}
