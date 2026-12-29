package cmd

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func newRootCommandForCustomCommands() *cobra.Command {
	rootCmd := &cobra.Command{Use: "ddev"}
	rootCmd.AddCommand(&cobra.Command{Use: "existing"})
	return rootCmd
}

func registeredCommand(t *testing.T, commandsDir, command string) *cobra.Command {
	t.Helper()

	rootCmd := newRootCommandForCustomCommands()
	require.NoError(t, addCustomCommandsFromDir(rootCmd, nil, commandsDir, []string{command}, true, map[string]int{}))
	for _, added := range rootCmd.Commands() {
		if added.Name() == command {
			return added
		}
	}
	return nil
}

func newHostCommandsDir(t *testing.T) string {
	t.Helper()

	commandsDir := filepath.Join(t.TempDir(), "host")
	require.NoError(t, os.MkdirAll(commandsDir, 0755))
	return commandsDir
}

func writeHostAppCommandForTest(t *testing.T, commandsDir, command, directive, body string) string {
	t.Helper()

	script := "#!/usr/bin/env bash\n## CanRunGlobally: true\n"
	if directive != "" {
		script += "## HostApp: " + directive + "\n"
	}
	script += body
	scriptPath := filepath.Join(commandsDir, command)
	require.NoError(t, os.WriteFile(scriptPath, []byte(script), 0755))
	return scriptPath
}

func bundledHostCommandPath(t *testing.T, command string) string {
	t.Helper()

	scriptPath := filepath.Join("..", "..", "..", "pkg", "ddevapp", "global_dotddev_assets", "commands", "host", command)
	require.FileExists(t, scriptPath)
	return scriptPath
}

func bundledHostAppDirective(t *testing.T, command string) string {
	t.Helper()

	content, err := os.ReadFile(bundledHostCommandPath(t, command))
	require.NoError(t, err)
	for line := range strings.SplitSeq(string(content), "\n") {
		directive, ok := strings.CutPrefix(line, "## HostApp:")
		if ok {
			return strings.TrimSpace(directive)
		}
	}
	t.Fatalf("no HostApp directive in bundled %s command", command)
	return ""
}

func writeFakeHostCommand(t *testing.T, dir, name, body string) string {
	t.Helper()

	scriptPath := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(scriptPath, []byte("#!/usr/bin/env bash\n"+body+"\n"), 0755))
	return scriptPath
}

// writeFakeHostApp writes a fake app that records its arguments in $ARGS_LOG.
// Host commands launch apps in the background, and bash flushes the log one
// argument at a time, so the finished log is renamed into place to keep
// readLoggedArgs from seeing part of it.
func writeFakeHostApp(t *testing.T, dir, name string) string {
	t.Helper()

	return writeFakeHostCommand(t, dir, name, `printf '%s\0' "$@" > "$ARGS_LOG.tmp" && mv "$ARGS_LOG.tmp" "$ARGS_LOG"`)
}

func runBundledHostCommand(t *testing.T, command, ostype string, env map[string]string) string {
	t.Helper()

	scriptPath := filepath.ToSlash(bundledHostCommandPath(t, command))
	cmd := exec.Command("bash", "-c", `OSTYPE="$1"; script="$2"; set --; source "$script"`, "bash", ostype, scriptPath)
	cmd.Env = os.Environ()
	for key, value := range env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	return string(output)
}

// readLoggedArgs waits for the log of a writeFakeHostApp app and returns its arguments.
func readLoggedArgs(t *testing.T, path string) []string {
	t.Helper()

	var content []byte
	require.Eventually(t, func() bool {
		var err error
		content, err = os.ReadFile(path)
		return err == nil
	}, 5*time.Second, 50*time.Millisecond)
	return strings.Split(strings.TrimSuffix(string(content), "\x00"), "\x00")
}

// skipLinuxExecutableBitOnWindows skips tests that resolve with goos "linux",
// which requires the executable bit that Windows files don't have
func skipLinuxExecutableBitOnWindows(t *testing.T) {
	t.Helper()
	if nodeps.IsWindows() {
		t.Skip("Linux HostApp resolution needs Unix executable bits, which Windows files don't have")
	}
}

func createCurrentPlatformHostApp(t *testing.T) (string, string) {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	switch {
	case nodeps.IsWSL2():
		t.Skip("WSL2 Windows system mounts are outside the test workspace")
	case nodeps.IsWindows():
		t.Setenv("LOCALAPPDATA", home)
		appPath := filepath.Join(home, "Programs", "TestApp", "testapp.exe")
		require.NoError(t, os.MkdirAll(filepath.Dir(appPath), 0755))
		require.NoError(t, os.WriteFile(appPath, nil, 0644))
		return "TestApp/testapp.exe", appPath
	case nodeps.IsMacOS():
		appPath := filepath.Join(home, "Applications", "TestApp.app")
		require.NoError(t, os.MkdirAll(appPath, 0755))
		return "TestApp.app", appPath
	default:
		binDir := t.TempDir()
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		appPath := filepath.Join(binDir, "testapp")
		require.NoError(t, os.WriteFile(appPath, []byte("#!/bin/sh\n"), 0755))
		return "testapp", appPath
	}
	panic("unreachable")
}

func TestHostAppSearchDirsDarwin(t *testing.T) {
	home := t.TempDir()
	apps := t.TempDir()
	dirs := hostAppSearchDirs("darwin", false, hostAppEnv{HomeDir: home, MacApplicationsRoot: apps})
	require.Equal(t, []string{
		filepath.Join(home, "Applications"),
		apps,
		filepath.Join(apps, "Setapp"),
		"/Network/Applications",
	}, dirs)
}

func TestHostAppSearchDirsLinux(t *testing.T) {
	bin := t.TempDir()
	snapBin := t.TempDir()
	systemFlatpakBin := t.TempDir()
	userFlatpakBin := t.TempDir()
	dirs := hostAppSearchDirs("linux", false, hostAppEnv{
		PathEnv:          bin,
		SnapBin:          snapBin,
		SystemFlatpakBin: systemFlatpakBin,
		UserFlatpakBin:   userFlatpakBin,
	})
	require.Equal(t, []string{
		bin,
		snapBin,
		systemFlatpakBin,
		userFlatpakBin,
	}, dirs)
}

func TestHostAppSearchDirsWindows(t *testing.T) {
	programFiles := t.TempDir()
	programFilesX86 := t.TempDir()
	localAppData := t.TempDir()
	dirs := hostAppSearchDirs("windows", false, hostAppEnv{
		ProgramFiles:    programFiles,
		ProgramFilesX86: programFilesX86,
		LocalAppData:    localAppData,
	})
	require.Equal(t, []string{
		programFiles,
		programFilesX86,
		filepath.Join(localAppData, "Programs"),
		localAppData,
	}, dirs)
}

// TestResolveHostAppWindowsLocalAppData checks that DBeaver's per-user
// install in %LOCALAPPDATA%\DBeaver is found.
func TestResolveHostAppWindowsLocalAppData(t *testing.T) {
	localAppData := t.TempDir()
	appPath := filepath.Join(localAppData, "DBeaver", "dbeaver.exe")
	require.NoError(t, os.MkdirAll(filepath.Dir(appPath), 0755))
	require.NoError(t, os.WriteFile(appPath, []byte(""), 0644))

	got := resolveHostApp(bundledHostAppDirective(t, "dbeaver"), "windows", false, hostAppEnv{LocalAppData: localAppData})
	require.Equal(t, appPath, got)
}

func TestHostAppSearchDirsWSL2(t *testing.T) {
	root := t.TempDir()
	mounts := filepath.Join(root, "mnt")
	windowsMount := filepath.Join(mounts, "c")
	bin := filepath.Join(root, "usr", "local", "bin")
	windowsPaths := []string{
		filepath.Join(windowsMount, "Windows", "System32"),
		filepath.Join(mounts, "d", "Tools"),
	}
	snapBin := filepath.Join(root, "snap", "bin")
	systemFlatpakBin := filepath.Join(root, "var", "lib", "flatpak", "exports", "bin")
	userFlatpakBin := filepath.Join(root, "home", "user", ".local", "share", "flatpak", "exports", "bin")
	dirs := hostAppSearchDirs("linux", true, hostAppEnv{
		PathEnv:          strings.Join(append([]string{bin}, windowsPaths...), string(os.PathListSeparator)),
		WindowsMount:     windowsMount,
		SnapBin:          snapBin,
		SystemFlatpakBin: systemFlatpakBin,
		UserFlatpakBin:   userFlatpakBin,
	})
	require.Equal(t, []string{
		bin,
		snapBin,
		systemFlatpakBin,
		userFlatpakBin,
		filepath.Join(windowsMount, "Program Files"),
		filepath.Join(windowsMount, "Program Files (x86)"),
	}, dirs)
}

func TestResolveHostAppMatchesHomeApplications(t *testing.T) {
	home := t.TempDir()
	apps := t.TempDir()
	appPath := filepath.Join(home, "Applications", "Sequel Ace.app")
	require.NoError(t, os.MkdirAll(appPath, 0755))

	got := resolveHostApp("Sequel Ace.app", "darwin", false, hostAppEnv{HomeDir: home, MacApplicationsRoot: apps})
	require.Equal(t, appPath, got)
}

func TestResolveHostAppSetapp(t *testing.T) {
	home := t.TempDir()
	apps := t.TempDir()
	appPath := filepath.Join(apps, "Setapp", "TablePlus.app")
	require.NoError(t, os.MkdirAll(appPath, 0755))

	got := resolveHostApp("TablePlus.app,TablePlus/TablePlus.exe", "darwin", false, hostAppEnv{HomeDir: home, MacApplicationsRoot: apps})
	require.Equal(t, appPath, got)
}

func TestResolveHostAppUsesFirstMatchingCandidate(t *testing.T) {
	skipLinuxExecutableBitOnWindows(t)
	bin := t.TempDir()
	first := filepath.Join(bin, "dbeaver")
	second := filepath.Join(bin, "dbeaver-ce")
	require.NoError(t, os.WriteFile(first, []byte("#!/bin/sh\n"), 0755))
	require.NoError(t, os.WriteFile(second, []byte("#!/bin/sh\n"), 0755))

	got := resolveHostApp("dbeaver,dbeaver-ce", "linux", false, hostAppEnv{PathEnv: bin})
	require.Equal(t, first, got)
}

func TestResolveHostAppLinuxPath(t *testing.T) {
	skipLinuxExecutableBitOnWindows(t)
	bin := t.TempDir()
	nonExecutable := filepath.Join(bin, "dbeaver-ce")
	executable := filepath.Join(bin, "dbeaver")
	require.NoError(t, os.WriteFile(nonExecutable, []byte("#!/bin/sh\n"), 0644))
	require.NoError(t, os.WriteFile(executable, []byte("#!/bin/sh\n"), 0755))

	got := resolveHostApp("dbeaver-ce,dbeaver", "linux", false, hostAppEnv{PathEnv: bin})
	require.Equal(t, executable, got)
}

func TestResolveHostAppWindowsPerUserRelativeExecutable(t *testing.T) {
	localAppData := t.TempDir()
	relativeExecutable := filepath.Join("DBeaver", "dbeaver.exe")
	appPath := filepath.Join(localAppData, "Programs", relativeExecutable)
	require.NoError(t, os.MkdirAll(filepath.Dir(appPath), 0755))
	require.NoError(t, os.WriteFile(appPath, nil, 0644))

	got := resolveHostApp("DBeaver/dbeaver.exe", "windows", false, hostAppEnv{LocalAppData: localAppData})
	require.Equal(t, appPath, got)

	plainNamePath := filepath.Join(localAppData, "Programs", "DBeaver.exe")
	require.NoError(t, os.WriteFile(plainNamePath, nil, 0644))
	got = resolveHostApp("DBeaver", "windows", false, hostAppEnv{LocalAppData: localAppData})
	require.Equal(t, plainNamePath, got)
}

func TestResolveHostAppWSL2RelativeExecutable(t *testing.T) {
	windowsMount := t.TempDir()
	appPath := filepath.Join(windowsMount, "Program Files", "DBeaver", "dbeaver.exe")
	require.NoError(t, os.MkdirAll(filepath.Dir(appPath), 0755))
	require.NoError(t, os.WriteFile(appPath, nil, 0644))

	got := resolveHostApp("DBeaver/dbeaver.exe", "linux", true, hostAppEnv{WindowsMount: windowsMount})
	require.Equal(t, appPath, got)
}

func TestResolveHostAppWSL2Path(t *testing.T) {
	skipLinuxExecutableBitOnWindows(t)
	bin := t.TempDir()
	appPath := filepath.Join(bin, "dbeaver")
	require.NoError(t, os.WriteFile(appPath, []byte("#!/bin/sh\n"), 0755))

	got := resolveHostApp("dbeaver", "linux", true, hostAppEnv{HomeDir: t.TempDir(), PathEnv: bin})
	require.Equal(t, appPath, got)
}

func TestResolveBundledDBeaverWSL2SkipsDirectory(t *testing.T) {
	windowsMount := t.TempDir()
	installDir := filepath.Join(windowsMount, "Program Files", "DBeaver")
	require.NoError(t, os.MkdirAll(installDir, 0755))
	appPath := filepath.Join(installDir, "dbeaver.exe")
	require.NoError(t, os.WriteFile(appPath, nil, 0644))

	got := resolveHostApp(bundledHostAppDirective(t, "dbeaver"), "linux", true, hostAppEnv{
		HomeDir:      t.TempDir(),
		PathEnv:      t.TempDir(),
		WindowsMount: windowsMount,
	})
	require.Equal(t, appPath, got)
}

func TestBundledDBeaverLinuxAliases(t *testing.T) {
	directive := bundledHostAppDirective(t, "dbeaver")
	for _, alias := range []string{"dbeaver", "dbeaver-ce", "dbeaver-le", "dbeaver-ue", "dbeaver-ee"} {
		require.Contains(t, strings.Split(directive, ","), alias)
	}
}

func TestHostBinaryExistsRegistration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	commandsDir := newHostCommandsDir(t)
	binaryPath := filepath.Join(home, "testbinary")
	require.NoError(t, os.WriteFile(binaryPath, nil, 0755))

	script := "#!/usr/bin/env bash\n## CanRunGlobally: true\n## HostBinaryExists: ~/testbinary\n"
	require.NoError(t, os.WriteFile(filepath.Join(commandsDir, "testbinary"), []byte(script), 0755))

	require.NotNil(t, registeredCommand(t, commandsDir, "testbinary"))
	require.NoError(t, os.Remove(binaryPath))
	require.Nil(t, registeredCommand(t, commandsDir, "testbinary"))
}

func TestHostAppExportPath(t *testing.T) {
	require.Equal(t, "/c/Program Files/DBeaver/dbeaver.exe", hostAppExportPath("C:\\Program Files\\DBeaver\\dbeaver.exe", "windows"))
	require.Equal(t, "/Applications/DBeaver.app", hostAppExportPath("/Applications/DBeaver.app", "darwin"))
}

func TestResolveHostAppMissingReturnsEmpty(t *testing.T) {
	got := resolveHostApp("MissingApp", "darwin", false, hostAppEnv{HomeDir: t.TempDir(), MacApplicationsRoot: t.TempDir()})
	require.Empty(t, got)
}

func TestHostAppDirectiveRegistration(t *testing.T) {
	directive, appPath := createCurrentPlatformHostApp(t)
	commandsDir := newHostCommandsDir(t)
	writeHostAppCommandForTest(t, commandsDir, "testhostapp", directive, "")

	require.NotNil(t, registeredCommand(t, commandsDir, "testhostapp"))
	require.NoError(t, os.RemoveAll(appPath))
	require.Nil(t, registeredCommand(t, commandsDir, "testhostapp"))
}

func TestHostCommandExportsHostApp(t *testing.T) {
	directive, appPath := createCurrentPlatformHostApp(t)
	commandsDir := newHostCommandsDir(t)
	logPath := filepath.Join(t.TempDir(), "host-app.log")
	t.Setenv("DDEV_HOST_APP_LOG", logPath)
	t.Setenv("DDEV_HOST_APP", "stale")

	body := "printf '%s' \"$DDEV_HOST_APP\" > \"$DDEV_HOST_APP_LOG\"\n"
	writeHostAppCommandForTest(t, commandsDir, "testhostapp", directive, body)
	command := registeredCommand(t, commandsDir, "testhostapp")
	require.NotNil(t, command)
	command.Run(command, nil)

	logged, err := os.ReadFile(logPath)
	require.NoError(t, err)
	expected := appPath
	if nodeps.IsWindows() {
		expected = hostAppExportPath(appPath, "windows")
	}
	require.Equal(t, expected, string(logged))

	writeHostAppCommandForTest(t, commandsDir, "nohostapp", "", body)
	command = registeredCommand(t, commandsDir, "nohostapp")
	require.NotNil(t, command)
	command.Run(command, nil)

	logged, err = os.ReadFile(logPath)
	require.NoError(t, err)
	require.Empty(t, string(logged))
}

func TestBundledMacOSLaunchUsesHostApp(t *testing.T) {
	for _, testCase := range []struct {
		command string
		app     string
		env     map[string]string
		query   string
	}{
		{
			command: "tableplus",
			app:     "/Applications/TablePlus.app",
			env: map[string]string{
				"DDEV_DBIMAGE":      "mysql:8.0",
				"DDEV_HOST_DB_PORT": "3306",
				"DDEV_SITENAME":     "test",
			},
			query: "mysql://db:db@127.0.0.1:3306/db?Enviroment=local&Name=ddev-test",
		},
		{
			command: "sequelace",
			app:     "/Applications/Sequel Ace.app",
			env: map[string]string{
				"DDEV_PROJECT":      "test",
				"DDEV_TLD":          "ddev.site",
				"DDEV_HOST_DB_PORT": "3306",
			},
			query: "mysql://root:root@test.ddev.site:3306/db",
		},
	} {
		t.Run(testCase.command, func(t *testing.T) {
			binDir := t.TempDir()
			logPath := filepath.Join(t.TempDir(), "open.log")
			writeFakeHostApp(t, binDir, "open")

			env := map[string]string{
				"DDEV_PROJECT_STATUS": "running",
				"DDEV_HOST_APP":       testCase.app,
				"ARGS_LOG":            logPath,
				"PATH":                binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			}
			maps.Copy(env, testCase.env)
			output := runBundledHostCommand(t, testCase.command, "darwin", env)
			require.Empty(t, output)
			require.Equal(t, []string{
				testCase.query,
				"-a",
				testCase.app,
			}, readLoggedArgs(t, logPath))
		})
	}
}

func TestBundledHeidiSQLLinuxOmitsEmptyArguments(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "heidisql.log")
	fakePath := writeFakeHostApp(t, binDir, "heidisql")

	output := runBundledHostCommand(t, "heidisql", "linux", map[string]string{
		"DDEV_PROJECT_STATUS": "running",
		"DDEV_PROJECT":        "test",
		"DDEV_DATABASE":       "mysql:8.0",
		"DDEV_HOST_DB_PORT":   "3306",
		"DDEV_HOST_APP":       fakePath,
		"ARGS_LOG":            logPath,
	})
	require.Empty(t, output)
	require.Equal(t, []string{
		"--nettype=0",
		"--host=127.0.0.1",
		"--port=3306",
		"--user=root",
		"--password=root",
		"--description=ddev-test",
	}, readLoggedArgs(t, logPath))
}

func TestBundledDBeaverMacOSLaunchesBundleExecutable(t *testing.T) {
	appPath := filepath.Join(t.TempDir(), "DBeaver.app")
	executablePath := filepath.Join(appPath, "Contents", "MacOS", "dbeaver")
	logPath := filepath.Join(t.TempDir(), "dbeaver.log")
	require.NoError(t, os.MkdirAll(filepath.Dir(executablePath), 0755))
	writeFakeHostApp(t, filepath.Dir(executablePath), filepath.Base(executablePath))

	runBundledHostCommand(t, "dbeaver", "darwin", map[string]string{
		"DDEV_PROJECT_STATUS": "running",
		"DDEV_PROJECT":        "test",
		"DDEV_DATABASE":       "mysql:8.0",
		"DDEV_HOST_DB_PORT":   "3306",
		"DDEV_HOST_APP":       appPath,
		"ARGS_LOG":            logPath,
	})
	require.Equal(t, []string{
		"-con",
		"name=ddev-test|driver=mysql|database=db|user=root|password=root|savePassword=true|showSystemObjects=true|showUtilityObjects=true|prop.allowPublicKeyRetrieval=true|prop.useSSL=false|host=127.0.0.1|port=3306|openConsole=true|folder=DDEV",
	}, readLoggedArgs(t, logPath))
}
