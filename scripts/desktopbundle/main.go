// Command desktopbundle assembles the macOS desktop asset:
//
//	dist/omega-<version>-desktop-darwin-<arch>/
//	  omega.app/Contents/MacOS/omega
//	  omega.app/Contents/Info.plist
//	  omega.app/Contents/Resources/icon.icns
//	  omega.app/Contents/PkgInfo
//	  install.txt, uninstall.sh, the example configs
//	dist/omega-<version>-desktop-darwin-<arch>.zip
//
// The Windows packer's sibling, and the same rule: the image is read before anything is
// staged, so a binary built for the other slice never ships under this arch's name.
//
//	desktopbundle -version v0.19.2 -arch arm64 -binary dist/omega-arm64 \
//	    -icns icon.icns -out dist
package main

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Info.plist's fixed identity: the bundle id is the single-instance id and the login
// item's label, so changing it here changes all three.
const (
	bundleID          = "dev.omega.desktop"
	bundleName        = "omega"
	minimumSystem     = "12.0"
	applicationType   = "public.app-category.developer-tools"
	humanCopyright    = "MIT licensed"
	infoPlistFileName = "Info.plist"
)

// versionPattern is the release tag shape the bundle carries: a leading v, three numeric
// components, and an optional prerelease/build tail the nightly tags use.
var versionPattern = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)(?:[-+][0-9A-Za-z.-]+)?$`)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("desktopbundle", flag.ContinueOnError)
	flags.SetOutput(stderr)
	version := flags.String("version", "", "release tag the bundle carries (v0.19.2)")
	arch := flags.String("arch", "", "slice the asset ships: arm64 or amd64")
	binaryPath := flags.String("binary", "", "the built omega binary for that slice")
	icnsPath := flags.String("icns", "", "the .icns to bundle (scripts/desktopicon -icns)")
	outDir := flags.String("out", "dist", "where the stage and the zip are written")
	examplesDir := flags.String("examples", "cmd/omega/examples", "the example configs to ship beside the app")
	printName := flags.Bool("print-name", false, "print the asset path this pack would write, then exit")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	if *printName {
		version := strings.TrimSpace(*version)
		if _, err := shortVersion(version); err != nil {
			fmt.Fprintf(stderr, "desktopbundle: %v\n", err)
			return 1
		}
		if *arch != "arm64" && *arch != "amd64" {
			fmt.Fprintf(stderr, "desktopbundle: arch %q: the desktop asset ships arm64 (Apple Silicon) or amd64\n", *arch)
			return 1
		}
		fmt.Fprintf(stdout, "packaged %s\n", filepath.Join(*outDir, assetName(version, *arch)+".zip"))
		return 0
	}

	zipPath, err := pack(packOptions{
		version:     *version,
		arch:        *arch,
		binaryPath:  *binaryPath,
		icnsPath:    *icnsPath,
		outDir:      *outDir,
		examplesDir: *examplesDir,
	})
	if err != nil {
		fmt.Fprintf(stderr, "desktopbundle: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "packaged %s\n", zipPath)
	return 0
}

type packOptions struct {
	version     string
	arch        string
	binaryPath  string
	icnsPath    string
	outDir      string
	examplesDir string
}

// pack stages the bundle, writes the zip, and answers the zip's path.
func pack(opts packOptions) (string, error) {
	version := strings.TrimSpace(opts.version)
	short, err := shortVersion(version)
	if err != nil {
		return "", err
	}
	if opts.arch != "arm64" && opts.arch != "amd64" {
		return "", fmt.Errorf("arch %q: the desktop asset ships arm64 (Apple Silicon) or amd64", opts.arch)
	}
	if opts.binaryPath == "" {
		return "", errors.New("no -binary named")
	}
	if opts.icnsPath == "" {
		return "", errors.New("no -icns named: the bundle carries the app icon")
	}

	image, err := os.ReadFile(opts.binaryPath)
	if err != nil {
		return "", err
	}
	slice, err := machOArch(image)
	if err != nil {
		return "", fmt.Errorf("refusing to pack %s: %w", opts.binaryPath, err)
	}
	if slice != opts.arch {
		return "", fmt.Errorf("refusing to pack %s: the image is %s, the asset is %s", opts.binaryPath, slice, opts.arch)
	}

	icns, err := os.ReadFile(opts.icnsPath)
	if err != nil {
		return "", err
	}
	if len(icns) < 8 || string(icns[:4]) != "icns" {
		return "", fmt.Errorf("%s is not an .icns container", opts.icnsPath)
	}

	name := assetName(version, opts.arch)
	stage := filepath.Join(opts.outDir, name)
	if err := os.RemoveAll(stage); err != nil {
		return "", err
	}

	contents := filepath.Join(stage, "omega.app", "Contents")
	files := []bundleFile{
		{filepath.Join(contents, "MacOS", "omega"), image, 0o755},
		{filepath.Join(contents, infoPlistFileName), []byte(infoPlist(short, opts.arch)), 0o644},
		{filepath.Join(contents, "Resources", "icon.icns"), icns, 0o644},
		// PkgInfo is the classic APPL???? signature; AppKit still writes it and some
		// Finder paths read it.
		{filepath.Join(contents, "PkgInfo"), []byte("APPL????"), 0o644},
		{filepath.Join(stage, "install.txt"), []byte(installNotes(version)), 0o644},
		{filepath.Join(stage, "uninstall.sh"), []byte(uninstallScript), 0o755},
	}
	for _, example := range []string{"config.yaml.example", "mcp.yaml.example"} {
		source := filepath.Join(opts.examplesDir, example)
		data, err := os.ReadFile(source)
		if err != nil {
			return "", fmt.Errorf("the example config: %w", err)
		}
		files = append(files, bundleFile{filepath.Join(stage, example), data, 0o644})
	}
	for _, file := range files {
		if err := writeFile(file.path, file.data, file.mode); err != nil {
			return "", err
		}
	}

	zipPath := stage + ".zip"
	if err := zipStage(stage, files, zipPath); err != nil {
		return "", err
	}
	return zipPath, nil
}

// assetName is the ONE spelling of the darwin asset file: pack writes it, -print-name
// reports it, and scripts/desktop-package_test.sh holds release.yml to it.
func assetName(version, arch string) string {
	return "omega-" + version + "-desktop-darwin-" + arch
}

// bundleFile is one staged file with the mode the zip must carry: os.Stat cannot answer
// that on Windows (the host packs a darwin asset there too), so the plan holds it.
type bundleFile struct {
	path string
	data []byte
	mode os.FileMode
}

// shortVersion validates the tag and answers its numeric part: CFBundleVersion accepts
// digits and dots only, so a nightly tail stays in the filename and off the plist.
func shortVersion(version string) (string, error) {
	match := versionPattern.FindStringSubmatch(strings.TrimSpace(version))
	if match == nil {
		return "", fmt.Errorf("version %q is not a release tag (vX.Y.Z, an optional -tail allowed)", version)
	}
	return match[1], nil
}

// machOArch reads the slice's CPU type. The only image this ships is a thin 64-bit Mach-O;
// a fat (universal) file is named rather than guessed at.
func machOArch(image []byte) (string, error) {
	if len(image) < 8 {
		return "", errors.New("too short to be a Mach-O image")
	}
	switch magic := binary.LittleEndian.Uint32(image); magic {
	case 0xfeedfacf: // MH_MAGIC_64
	case 0xcafebabe, 0xbebafeca: // FAT_MAGIC / FAT_CIGAM
		return "", errors.New("a universal (fat) image is not what this asset ships: build one GOARCH slice")
	default:
		return "", fmt.Errorf("not a 64-bit Mach-O image (magic %#x)", magic)
	}
	switch cpu := binary.LittleEndian.Uint32(image[4:]); cpu {
	case 0x0100000c: // CPU_TYPE_ARM64
		return "arm64", nil
	case 0x01000007: // CPU_TYPE_X86_64
		return "amd64", nil
	default:
		return "", fmt.Errorf("unknown Mach-O cputype %#x", cpu)
	}
}

// infoPlist is the bundle's manifest. NSAllowsArbitraryLoads is deliberate: the window is
// a client of the user's own omega instances, on loopback and on whatever HTTP address the
// connection list carries, and ATS would refuse every one that is not a .local name.
func infoPlist(version, arch string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>` + bundleName + `</string>
	<key>CFBundleDisplayName</key>
	<string>` + bundleName + `</string>
	<key>CFBundleIdentifier</key>
	<string>` + bundleID + `</string>
	<key>CFBundleExecutable</key>
	<string>` + bundleName + `</string>
	<key>CFBundleIconFile</key>
	<string>icon.icns</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleSignature</key>
	<string>????</string>
	<key>CFBundleShortVersionString</key>
	<string>` + version + `</string>
	<key>CFBundleVersion</key>
	<string>` + version + `</string>
	<key>LSMinimumSystemVersion</key>
	<string>` + minimumSystem + `</string>
	<key>LSApplicationCategoryType</key>
	<string>` + applicationType + `</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSHumanReadableCopyright</key>
	<string>` + humanCopyright + `</string>
	<key>NSAppTransportSecurity</key>
	<dict>
		<key>NSAllowsArbitraryLoads</key>
		<true/>
	</dict>
</dict>
</plist>
`
}

// installNotes is the readme inside the archive: the Gatekeeper path a first launch needs
// while the app is unsigned, then the normal launch.
func installNotes(version string) string {
	return `omega ` + version + ` - macOS desktop

1. Drag omega.app into /Applications (or anywhere you keep apps).
2. First launch: in Finder, right-click omega.app and choose Open, then Open in the
   dialog. omega is unsigned - there is no Apple developer account behind it - so
   Gatekeeper blocks a plain double-click the FIRST time. Every later launch is a normal
   double-click.
   If the dialog offers only Cancel, clear the download quarantine once and open it:
     xattr -dr com.apple.quarantine /Applications/omega.app
3. With no config yet, the first launch opens Terminal and runs ` + "`omega setup`" + `. Run the
   wizard, then open omega again: the window comes up.

The window is a client of the local agent. The first launch starts ` + "`omega serve`" + ` as a
background instance and the window loads its origin; quitting omega stops an agent this
launch started and leaves one it found running. The tray has the connections, the window
options and Updates.

Uninstall: run ./uninstall.sh, or drag omega.app to the Trash and remove the login item
in System Settings > General > Login Items.

Intel Macs: use the desktop-darwin-amd64 asset; Apple Silicon uses desktop-darwin-arm64
(an Intel asset runs under Rosetta, slowly, if you pick the wrong one).
`
}

// uninstallScript removes the bundle and the LaunchAgent the login-item row may have
// written. The path is guarded: the argument must name an .app.
const uninstallScript = `#!/bin/sh
# omega desktop: removes the app bundle and the login item this install may have written.
set -eu
app="${1:-/Applications/omega.app}"
case "$app" in
	*.app) ;;
	*) echo "refusing to remove $app: name an .app bundle" >&2; exit 1 ;;
esac
rm -rf "$app"
rm -f "${HOME}/Library/LaunchAgents/dev.omega.desktop.plist"
echo "omega desktop removed ($app)"
`

// writeFile creates the parent directories, writes the bytes and applies the mode: the
// zip carries the modes, and Archive Utility restores them on extract.
func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

// zipStage archives the plan with the stage's own name at the root, the shape the Windows
// packer's Compress-Archive produces. Modes come from the plan, never from the host's
// filesystem.
func zipStage(stage string, files []bundleFile, zipPath string) error {
	file, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(file)
	root := filepath.Dir(stage)

	directories := map[string]bool{}
	for _, entry := range files {
		relative, err := filepath.Rel(root, filepath.Dir(entry.path))
		if err != nil {
			writer.Close()
			file.Close()
			return err
		}
		for relative != "." {
			directories[relative] = true
			relative = filepath.Dir(relative)
		}
	}
	names := make([]string, 0, len(directories))
	for name := range directories {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		header := &zip.FileHeader{Name: path.Join(strings.Split(name, string(filepath.Separator))...) + "/"}
		header.SetMode(os.ModeDir | 0o755)
		if _, err := writer.CreateHeader(header); err != nil {
			writer.Close()
			file.Close()
			return err
		}
	}

	for _, entry := range files {
		relative, err := filepath.Rel(root, entry.path)
		if err != nil {
			writer.Close()
			file.Close()
			return err
		}
		header := &zip.FileHeader{
			Name:   path.Join(strings.Split(relative, string(filepath.Separator))...),
			Method: zip.Deflate,
		}
		header.SetMode(entry.mode)
		sink, err := writer.CreateHeader(header)
		if err != nil {
			writer.Close()
			file.Close()
			return err
		}
		if _, err := sink.Write(entry.data); err != nil {
			writer.Close()
			file.Close()
			return err
		}
	}
	if err := writer.Close(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
