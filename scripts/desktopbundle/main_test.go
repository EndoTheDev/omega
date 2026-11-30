package main

import (
	"archive/zip"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// machOFixture writes a minimal thin Mach-O header: the magic the packer reads and the
// CPU type that names the slice.
func machOFixture(t *testing.T, dir, name string, cpu uint32) string {
	t.Helper()
	header := make([]byte, 32)
	binary.LittleEndian.PutUint32(header[0:], 0xfeedfacf) // MH_MAGIC_64
	binary.LittleEndian.PutUint32(header[4:], cpu)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, header, 0o755); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// examplesFixture writes the two example configs the packer ships.
func examplesFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"config.yaml.example", "mcp.yaml.example"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// icnsFixture writes the container the packer validates: an 'icns' magic and a length.
func icnsFixture(t *testing.T, dir string) string {
	t.Helper()
	body := []byte("icns\x00\x00\x00\x08")
	path := filepath.Join(dir, "icon.icns")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const (
	cpuARM64  = 0x0100000c
	cpuX86_64 = 0x01000007
)

// TestPackWritesTheBundleAndTheZip is the packer's whole contract: the .app layout, the
// plist Finder reads, the executable bit Archive Utility restores, the install notes and
// the examples, all under the asset's one name.
func TestPackWritesTheBundleAndTheZip(t *testing.T) {
	dir := t.TempDir()
	binary := machOFixture(t, dir, "omega-arm64", cpuARM64)
	icns := icnsFixture(t, dir)
	out := filepath.Join(dir, "dist")

	zipPath, err := pack(packOptions{
		version:     "v0.19.2",
		arch:        "arm64",
		binaryPath:  binary,
		icnsPath:    icns,
		outDir:      out,
		examplesDir: examplesFixture(t),
	})
	if err != nil {
		t.Fatalf("pack: %v", err)
	}
	if want := filepath.Join(out, "omega-v0.19.2-desktop-darwin-arm64.zip"); zipPath != want {
		t.Fatalf("zip path = %q, want %q", zipPath, want)
	}

	root := "omega-v0.19.2-desktop-darwin-arm64/"
	want := map[string]os.FileMode{
		root + "omega.app/Contents/MacOS/omega":         0o755,
		root + "omega.app/Contents/Info.plist":          0o644,
		root + "omega.app/Contents/Resources/icon.icns": 0o644,
		root + "omega.app/Contents/PkgInfo":             0o644,
		root + "install.txt":                            0o644,
		root + "uninstall.sh":                           0o755,
		root + "config.yaml.example":                    0o644,
		root + "mcp.yaml.example":                       0o644,
	}

	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open %s: %v", zipPath, err)
	}
	defer reader.Close()

	found := map[string]*zip.File{}
	for _, file := range reader.File {
		if strings.HasSuffix(file.Name, "/") {
			continue
		}
		found[file.Name] = file
		if file.Mode().Perm() != want[file.Name] {
			t.Errorf("%s mode = %o, want %o", file.Name, file.Mode().Perm(), want[file.Name])
		}
	}
	for name := range want {
		if found[name] == nil {
			t.Errorf("%s is missing from the zip", name)
		}
	}
	if len(found) != len(want) {
		t.Errorf("zip carries %d files, want %d", len(found), len(want))
	}

	plist := readZipFile(t, found[root+"omega.app/Contents/Info.plist"])
	for _, needle := range []string{
		"<string>dev.omega.desktop</string>",
		"<string>omega</string>",
		"<key>CFBundleExecutable</key>",
		"<string>icon.icns</string>",
		"<string>0.19.2</string>",
		"<string>12.0</string>",
		"<key>NSAllowsArbitraryLoads</key>",
	} {
		if !strings.Contains(plist, needle) {
			t.Errorf("Info.plist is missing %q:\n%s", needle, plist)
		}
	}

	notes := readZipFile(t, found[root+"install.txt"])
	for _, needle := range []string{"right-click", "Open", "xattr -dr com.apple.quarantine", "omega setup"} {
		if !strings.Contains(notes, needle) {
			t.Errorf("install.txt does not name %q:\n%s", needle, notes)
		}
	}

	// the stage on disk is the same tree the zip carries
	if _, err := os.Stat(filepath.Join(out, "omega-v0.19.2-desktop-darwin-arm64", "omega.app", "Contents", "MacOS", "omega")); err != nil {
		t.Errorf("the staged binary is missing: %v", err)
	}
}

func readZipFile(t *testing.T, file *zip.File) string {
	t.Helper()
	if file == nil {
		t.Fatal("file is missing from the archive")
	}
	reader, err := file.Open()
	if err != nil {
		t.Fatalf("open %s: %v", file.Name, err)
	}
	defer reader.Close()
	var builder strings.Builder
	if _, err := io.Copy(&builder, reader); err != nil {
		t.Fatalf("read %s: %v", file.Name, err)
	}
	return builder.String()
}

// TestPackRefusesTheOtherSlice: the image is read before the tree is built, so a binary
// built for the other arch never ships under this asset's name.
func TestPackRefusesTheOtherSlice(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		cpu  uint32
		arch string
		want string
	}{
		{"amd64 image as arm64", cpuX86_64, "arm64", "the image is amd64"},
		{"arm64 image as amd64", cpuARM64, "amd64", "the image is arm64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary := machOFixture(t, dir, "omega-"+tc.arch, tc.cpu)
			_, err := pack(packOptions{
				version: "v0.19.2", arch: tc.arch, binaryPath: binary,
				icnsPath: icnsFixture(t, dir), outDir: filepath.Join(dir, "dist"),
				examplesDir: examplesFixture(t),
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("pack error = %v, want it to say %q", err, tc.want)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "dist")); statErr == nil {
				t.Fatal("a refused image still left a dist tree behind")
			}
		})
	}
}

// TestPackRefusesNonMachO: an ELF or PE binary is not a mac asset, and a universal image is
// named rather than guessed at.
func TestPackRefusesNonMachO(t *testing.T) {
	dir := t.TempDir()
	icns := icnsFixture(t, dir)
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"elf", []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0}, "not a 64-bit Mach-O"},
		{"short", []byte{1, 2}, "too short"},
		{"fat", []byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 0}, "universal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "omega-"+tc.name)
			if err := os.WriteFile(path, tc.data, 0o755); err != nil {
				t.Fatal(err)
			}
			_, err := pack(packOptions{
				version: "v0.19.2", arch: "arm64", binaryPath: path,
				icnsPath: icns, outDir: filepath.Join(dir, "dist"),
				examplesDir: examplesFixture(t),
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("pack error = %v, want it to say %q", err, tc.want)
			}
		})
	}
}

// TestShortVersion: the tag's numeric part is the plist's version; a nightly tail stays in
// the filename and off CFBundleVersion.
func TestShortVersion(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"v0.19.2", "0.19.2"},
		{"0.19.2", "0.19.2"},
		{"v0.19.2-nightly.20261129", "0.19.2"},
		{" v1.0.0 ", "1.0.0"},
	} {
		if got, err := shortVersion(tc.raw); err != nil || got != tc.want {
			t.Errorf("shortVersion(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "latest", "v1", "v1.2", "v1.2.3.4", "v1.2.x"} {
		if got, err := shortVersion(bad); err == nil {
			t.Errorf("shortVersion(%q) = %q, want a refusal", bad, got)
		}
	}
}

// TestPrintNameAnswersThePathPackWrites: -print-name is the packer's dry run, so the name
// it reports must be the file pack writes - the workflow captures this line and the
// consistency test holds release.yml to it.
func TestPrintNameAnswersThePathPackWrites(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr strings.Builder
	if code := run([]string{"-print-name", "-version", "v0.19.2-nightly.20261129", "-arch", "arm64", "-out", filepath.Join(dir, "dist")}, &stdout, &stderr); code != 0 {
		t.Fatalf("run -print-name = %d, stderr %q", code, stderr.String())
	}
	want := "packaged " + filepath.Join(dir, "dist", "omega-v0.19.2-nightly.20261129-desktop-darwin-arm64.zip") + "\n"
	if got := stdout.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "dist")); err == nil {
		t.Fatal("the dry run staged a dist tree")
	}

	// the same refusals pack makes, before it touches a binary
	for _, args := range [][]string{
		{"-print-name", "-version", "latest", "-arch", "arm64"},
		{"-print-name", "-version", "v0.19.2", "-arch", "riscv64"},
	} {
		var out, errOut strings.Builder
		if code := run(args, &out, &errOut); code == 0 {
			t.Fatalf("run %v answered %q, want a refusal", args, out.String())
		}
	}
}

// TestPackRefusesAnUnknownArch: the asset names two slices, not three.
func TestPackRefusesAnUnknownArch(t *testing.T) {
	_, err := pack(packOptions{version: "v0.19.2", arch: "riscv64"})
	if err == nil || !strings.Contains(err.Error(), "arm64") {
		t.Fatalf("pack error = %v, want it to name the two slices", err)
	}
}
