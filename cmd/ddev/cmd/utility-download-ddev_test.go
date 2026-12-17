package cmd

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/ddev/ddev/pkg/archive"
	"github.com/ddev/ddev/pkg/exec"
	"github.com/ddev/ddev/pkg/github"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/testcommon"
	"github.com/ddev/ddev/pkg/util"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// TestDownloadDdevDefaultOutputDir verifies the default download destination
// is a per-version directory under the user's home, not the current directory.
func TestDownloadDdevDefaultOutputDir(t *testing.T) {
	base := filepath.Join(util.GetHomeDir(), "tmp", "ddev-download-ddev")
	require.Equal(t, filepath.Join(base, "pr-8611"), defaultOutputDir("pr-8611"))
	require.Equal(t, filepath.Join(base, "v1.25.3"), defaultOutputDir("v1.25.3"))
}

// TestDownloadDdevVersionDirName verifies the version subdirectory is a single
// directory name even for branch names containing slashes or other characters
// that a path (or Windows) would choke on.
func TestDownloadDdevVersionDirName(t *testing.T) {
	require.Equal(t, "v1.25.3", versionDirName("v1.25.3"))
	require.Equal(t, "branch-20250101_feature", versionDirName("branch-20250101_feature"))
	require.Equal(t, "branch-feature-foo", versionDirName("branch-feature/foo"))
	require.Equal(t, "branch-a-b-c-d", versionDirName(`branch-a:b\c d`))
}

// TestDownloadDdevSpecVersions verifies each source resolves to its own
// subdirectory, so downloads of different builds don't mix together.
func TestDownloadDdevSpecVersions(t *testing.T) {
	linux := buildTarget{goos: "linux", osName: "linux", arch: "amd64"}
	require.Equal(t, "v1.25.3", resolveReleaseTag("ddev", "ddev", "v1.25.3", linux).version)
}

// TestDownloadDdevPSQuote verifies PowerShell single-quote escaping.
func TestDownloadDdevPSQuote(t *testing.T) {
	require.Equal(t, `'C:\Users\test'`, psQuote(`C:\Users\test`))
	require.Equal(t, `'it''s a test'`, psQuote("it's a test"))
}

// TestDownloadDdevPathHint verifies Windows users get Git Bash syntax, with
// PowerShell added only when MSYSTEM says the shell isn't Git Bash.
func TestDownloadDdevPathHint(t *testing.T) {
	header := "To use this build in the current shell (this window only):"

	require.Equal(t, []string{
		header,
		`  export PATH="/home/u/tmp/dl:$PATH"`,
		"  hash -r",
		"  ddev version",
	}, pathHint("/home/u/tmp/dl", "linux", ""))

	// Forward slashes keep the drive-letter conversion independent of the test host.
	winDir := "C:/Users/u/tmp/dl"
	require.Equal(t, []string{
		header,
		`  export PATH="/c/Users/u/tmp/dl:$PATH"`,
		"  hash -r",
		"  ddev version",
	}, pathHint(winDir, "windows", "MINGW64"))

	require.Equal(t, []string{
		header,
		"  In Git Bash:",
		`    export PATH="/c/Users/u/tmp/dl:$PATH"`,
		"    hash -r",
		"    ddev version",
		"  In PowerShell:",
		`    $env:PATH = "C:/Users/u/tmp/dl;$env:PATH"`,
		"    ddev version",
	}, pathHint(winDir, "windows", ""))

	// Real Windows paths use backslashes, which only a Windows host converts.
	if nodeps.IsWindows() {
		require.Equal(t, `  export PATH="/c/Users/u/tmp/dl:$PATH"`,
			pathHint(`C:\Users\u\tmp\dl`, "windows", "MINGW64")[1])
	}
}

// TestDownloadDdevPrintResult verifies the downloads are listed first,
// then the hints, with no blank line between them.
func TestDownloadDdevPrintResult(t *testing.T) {
	// Keep the expected GUI hint independent of the host's bubblewrap setup.
	t.Setenv("PATH", t.TempDir())
	dir := filepath.Join(t.TempDir(), "dl")
	ddev := filepath.Join(dir, "ddev")
	linux := buildTarget{goos: "linux", osName: "linux", arch: "amd64", isNative: true}
	capture := util.CaptureUserOut()
	printResult(ddev, filepath.Join(dir, "ddev-hostname"), filepath.Join(dir, "ddev-gui"), linux, true, false)
	out := capture()
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(ansi.Strip(l))
	}
	require.Equal(t, []string{
		"Downloaded ddev to " + ddev,
		"Downloaded ddev-hostname to " + filepath.Join(dir, "ddev-hostname"),
		"Downloaded the experimental GUI app to " + filepath.Join(dir, "ddev-gui"),
		"To use this build in the current shell (this window only):",
		fmt.Sprintf(`export PATH="%s:$PATH"`, dir),
		"hash -r",
		"ddev version",
		"To open the GUI app:",
		fmt.Sprintf("%q gui", ddev),
	}, lines)
}

// TestDownloadDdevClearMacQuarantine verifies the auto-unblock is attempted
// only when the xattr tool is available (i.e. on macOS), and never panics.
func TestDownloadDdevClearMacQuarantine(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "somefile")
	require.NoError(t, os.WriteFile(f, []byte("x"), 0644))

	attempted := clearMacQuarantine([]string{f})
	if nodeps.IsMacOS() {
		require.True(t, attempted, "xattr should be available on macOS")
	}
}

// TestDownloadDdevClearWindowsBlock verifies the auto-unblock is attempted
// only when PowerShell is available (i.e. on Windows), and never panics.
func TestDownloadDdevClearWindowsBlock(t *testing.T) {
	tmp := t.TempDir()
	f := filepath.Join(tmp, "somefile")
	require.NoError(t, os.WriteFile(f, []byte("x"), 0644))

	attempted := clearWindowsBlock([]string{f})
	if nodeps.IsWindows() {
		require.True(t, attempted, "PowerShell should be available on Windows")
	}
}

// TestDownloadDdevResolveTarget verifies OS/arch mapping, .exe suffix, native
// detection, and rejection of unsupported values.
func TestDownloadDdevResolveTarget(t *testing.T) {
	tests := []struct {
		osFlag, archFlag  string
		wantGoos, wantOS  string
		wantArch, wantExe string
		wantErr           bool
	}{
		{"macos", "arm64", "darwin", "macos", "arm64", "", false},
		{"darwin", "amd64", "darwin", "macos", "amd64", "", false},
		{"linux", "amd64", "linux", "linux", "amd64", "", false},
		{"windows", "amd64", "windows", "windows", "amd64", ".exe", false},
		{"windows", "arm64", "windows", "windows", "arm64", ".exe", false},
		{"freebsd", "amd64", "", "", "", "", true},
		{"linux", "386", "", "", "", "", true},
	}
	for _, tc := range tests {
		got, err := resolveTarget(tc.osFlag, tc.archFlag)
		if tc.wantErr {
			require.Error(t, err, "os=%q arch=%q", tc.osFlag, tc.archFlag)
			continue
		}
		require.NoError(t, err, "os=%q arch=%q", tc.osFlag, tc.archFlag)
		require.Equal(t, tc.wantGoos, got.goos)
		require.Equal(t, tc.wantOS, got.osName)
		require.Equal(t, tc.wantArch, got.arch)
		require.Equal(t, tc.wantExe, got.exeExt)
	}

	// Defaults should match the current machine and be marked native.
	native, err := resolveTarget("", "")
	require.NoError(t, err)
	require.Equal(t, runtime.GOOS, native.goos)
	require.Equal(t, runtime.GOARCH, native.arch)
	require.True(t, native.isNative, "no overrides should produce a native target")
}

// TestDownloadDdevArtifactName locks down the CI artifact naming (hyphen after ddev).
func TestDownloadDdevArtifactName(t *testing.T) {
	require.Equal(t, "ddev-linux-amd64", buildTarget{osName: "linux", arch: "amd64"}.artifactName())
	require.Equal(t, "ddev-macos-arm64", buildTarget{osName: "macos", arch: "arm64"}.artifactName())
	require.Equal(t, "ddev-windows-amd64", buildTarget{osName: "windows", arch: "amd64"}.artifactName())
}

// TestDownloadDdevReleaseAssetName locks down goreleaser release naming: underscore
// after ddev, the tag embedded verbatim (already includes the "v"), and .zip on
// Windows.
func TestDownloadDdevReleaseAssetName(t *testing.T) {
	require.Equal(t, "ddev_linux-amd64.v1.25.3.tar.gz",
		buildTarget{goos: "linux", osName: "linux", arch: "amd64"}.releaseAssetName("v1.25.3"))
	require.Equal(t, "ddev_macos-arm64.v1.25.3.tar.gz",
		buildTarget{goos: "darwin", osName: "macos", arch: "arm64"}.releaseAssetName("v1.25.3"))
	require.Equal(t, "ddev_windows-amd64.v1.25.3.zip",
		buildTarget{goos: "windows", osName: "windows", arch: "amd64"}.releaseAssetName("v1.25.3"))
}

// TestDownloadDdevArtifactNeedsToken verifies that artifact downloads stop
// before any API call when no token is set.
func TestDownloadDdevArtifactNeedsToken(t *testing.T) {
	for _, name := range []string{"DDEV_GITHUB_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"} {
		t.Setenv(name, "")
	}
	linux := buildTarget{goos: "linux", osName: "linux", arch: "amd64"}
	_, err := resolveArtifactURL("ddev", "ddev", "pr-build.yml", linux, github.WorkflowRunFilter{Branch: "main"})
	require.ErrorIs(t, err, errArtifactNeedsToken)
	_, err = resolvePRViaAPI("ddev", "ddev", 1, linux)
	require.ErrorIs(t, err, errArtifactNeedsToken)
}

// TestDownloadDdevURLs verifies the release URLs that are built without any
// network access.
func TestDownloadDdevURLs(t *testing.T) {
	linux := buildTarget{goos: "linux", osName: "linux", arch: "amd64"}

	rel := resolveReleaseTag("ddev", "ddev", "v1.25.3", linux)
	require.Equal(t, "https://github.com/ddev/ddev/releases/download/v1.25.3/ddev_linux-amd64.v1.25.3.tar.gz", rel.url)
	require.Equal(t, "https://github.com/ddev/ddev/releases/download/v1.25.3/checksums.txt", rel.shaSumURL)
	require.False(t, rel.isZip)
	require.Empty(t, rel.guiZipURL)

	mac := buildTarget{goos: "darwin", osName: "macos", arch: "arm64"}
	relMac := resolveReleaseTag("ddev", "ddev", "v1.26.0", mac)
	require.Equal(t, "https://github.com/ddev/ddev/releases/download/v1.26.0/ddev_macos-arm64.v1.26.0.tar.gz", relMac.url)
	require.Equal(t, "https://github.com/ddev/ddev/releases/download/v1.26.0/ddev-gui_macos-universal.v1.26.0.zip", relMac.guiZipURL)

	// Windows release uses a zip archive.
	win := buildTarget{goos: "windows", osName: "windows", arch: "amd64", exeExt: ".exe"}
	relWin := resolveReleaseTag("ddev", "ddev", "v1.25.3", win)
	require.Equal(t, "https://github.com/ddev/ddev/releases/download/v1.25.3/ddev_windows-amd64.v1.25.3.zip", relWin.url)
	require.True(t, relWin.isZip)
}

// TestDownloadDdevExtractAndCopy exercises the real unzip + copyExecutable path used
// after a download: a flat artifact zip is extracted and its ddev binary is
// copied into the output directory with an executable mode.
func TestDownloadDdevExtractAndCopy(t *testing.T) {
	tmp := t.TempDir()

	// Build a flat artifact zip like the ones CI uploads.
	zipPath := filepath.Join(tmp, "ddev-linux-amd64.zip")
	zf, err := os.Create(zipPath)
	require.NoError(t, err)
	zw := zip.NewWriter(zf)
	for _, name := range []string{"ddev", "ddev-hostname", "mkcert"} {
		w, werr := zw.Create(name)
		require.NoError(t, werr)
		_, werr = w.Write([]byte("#!/bin/sh\necho " + name + "\n"))
		require.NoError(t, werr)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, zf.Close())

	extractDir := filepath.Join(tmp, "extracted")
	require.NoError(t, archive.Unzip(zipPath, extractDir, ""))
	require.FileExists(t, filepath.Join(extractDir, "ddev"))
	require.FileExists(t, filepath.Join(extractDir, "ddev-hostname"))

	outDir := filepath.Join(tmp, "out")
	require.NoError(t, os.MkdirAll(outDir, 0755))

	dest := filepath.Join(outDir, "ddev")
	require.NoError(t, copyExecutable(filepath.Join(extractDir, "ddev"), dest))
	require.FileExists(t, dest)

	if !nodeps.IsWindows() {
		info, statErr := os.Stat(dest)
		require.NoError(t, statErr)
		require.NotZero(t, info.Mode()&0111, "copied binary must be executable")
	}
}

// TestDownloadDdevCopyGUIApp checks that the GUI app in a CI
// artifact lands next to ddev, and that a build without it is no error.
func TestDownloadDdevCopyGUIApp(t *testing.T) {
	extract, out := t.TempDir(), t.TempDir()
	linux := buildTarget{goos: "linux", osName: "linux", arch: "amd64"}

	dest, err := copyGUIApp(extract, out, linux)
	require.NoError(t, err)
	require.Empty(t, dest, "an artifact without the app")

	require.NoError(t, os.WriteFile(filepath.Join(extract, "ddev-gui"), []byte("#!/bin/sh\n"), 0o644))
	dest, err = copyGUIApp(extract, out, linux)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(out, "ddev-gui"), dest)
	require.FileExists(t, dest)

	if !nodeps.IsMacOS() {
		return
	}
	// DDEV.app arrives zipped by ditto, which keeps its permissions.
	app := filepath.Join(t.TempDir(), "DDEV.app")
	require.NoError(t, os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(app, "Contents", "MacOS", "ddev-gui"), []byte("#!/bin/sh\n"), 0o755))
	macExtract := t.TempDir()
	zipOut, err := exec.RunHostCommand("ditto", "-c", "-k", "--keepParent", app, filepath.Join(macExtract, "DDEV.app.zip"))
	require.NoError(t, err, zipOut)
	dest, err = copyGUIApp(macExtract, out, buildTarget{goos: "darwin", osName: "macos", arch: "arm64"})
	require.NoError(t, err)
	require.Equal(t, filepath.Join(out, "DDEV.app"), dest)
	info, err := os.Stat(filepath.Join(dest, "Contents", "MacOS", "ddev-gui"))
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&0o111, "the app's executable must stay executable")
}

// TestDownloadDdevFlagGroups verifies the mutually-exclusive / one-required source
// selectors on a throwaway command (so the shared command's flag state is not
// mutated).
func TestDownloadDdevFlagGroups(t *testing.T) {
	newCmd := func() *cobra.Command {
		c := &cobra.Command{Use: "download-ddev", Run: func(_ *cobra.Command, _ []string) {}}
		c.SilenceUsage = true
		c.SilenceErrors = true
		registerDownloadDdevFlags(c)
		return c
	}

	// No source selector -> error (one required).
	none := newCmd()
	none.SetArgs([]string{})
	require.Error(t, none.Execute(), "no source selector should be rejected")

	// Two source selectors -> error (mutually exclusive).
	two := newCmd()
	two.SetArgs([]string{"--pr", "1", "--head"})
	require.Error(t, two.Execute(), "two source selectors should be rejected")

	// A single selector passes flag validation (the no-op Run does nothing).
	one := newCmd()
	one.SetArgs([]string{"--head"})
	require.NoError(t, one.Execute(), "a single source selector should pass validation")

	// A --tag value passes flag validation.
	tag := newCmd()
	tag.SetArgs([]string{"--tag", "v1.2.3"})
	require.NoError(t, tag.Execute(), "--tag should be accepted")
}

// TestDownloadDdevHeadDownload is a live, opt-in integration test (gated on
// DDEV_RUN_DOWNLOAD_DDEV_TEST, which the nginx-fpm CI job sets) that runs the
// real `ddev utility download-ddev --head` and then runs the downloaded binary.
//
// It exercises only --head: it always resolves (main is built continuously),
// reads the same kind of builds-repository release as --pr, and covers the
// download → checksum → extract → copy pipeline every source shares.
func TestDownloadDdevHeadDownload(t *testing.T) {
	if nodeps.IsEnvFalse("DDEV_RUN_DOWNLOAD_DDEV_TEST") {
		t.Skip("Skip live download test unless DDEV_RUN_DOWNLOAD_DDEV_TEST=true")
	}

	outDir := testcommon.CreateTmpDir(filepath.Base(t.Name()))
	defer testcommon.CleanupDir(outDir)

	out, err := exec.RunHostCommand(DdevBin, "utility", "download-ddev", "--head", "--output", outDir)
	require.NoError(t, err, "download-ddev --head failed, out='%s'", out)
	require.NotContains(t, out, "Could not use the main build release", "the ddev-main-builds release was not used, out='%s'", out)

	exe := ""
	if nodeps.IsWindows() {
		exe = ".exe"
	}
	ddevPath := filepath.Join(outDir, "ddev"+exe)
	require.FileExists(t, ddevPath)
	require.FileExists(t, filepath.Join(outDir, "ddev-hostname"+exe))

	// --head downloads the current machine's build, so the copied binary must run.
	out, err = exec.RunHostCommand(ddevPath, "version")
	require.NoError(t, err, "downloaded ddev failed to run, out='%s'", out)
	require.Contains(t, out, "DDEV version")
}
