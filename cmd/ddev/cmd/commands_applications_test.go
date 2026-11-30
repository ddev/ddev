package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func newRootCommandForCustomCommands() *cobra.Command {
	rootCmd := &cobra.Command{Use: "ddev"}
	rootCmd.AddCommand(&cobra.Command{Use: "existing"})
	return rootCmd
}

func commandNames(rootCmd *cobra.Command) []string {
	names := make([]string, 0, len(rootCmd.Commands()))
	for _, command := range rootCmd.Commands() {
		names = append(names, command.Name())
	}
	return names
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

func TestHostBinaryExistsHomeApplications(t *testing.T) {
	if !nodeps.IsMacOS() {
		t.Skip("macOS app lookup")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	appPath := filepath.Join(home, "Applications", "TestGUIApp.app")
	require.NoError(t, os.MkdirAll(appPath, 0755))

	commandsDir := t.TempDir()
	scriptPath := filepath.Join(commandsDir, "testguiapp")
	script := "#!/usr/bin/env bash\n## CanRunGlobally: true\n## Description: Test GUI app\n## HostBinaryExists: ~/Applications/TestGUIApp.app\n"
	require.NoError(t, os.WriteFile(scriptPath, []byte(script), 0755))

	rootCmd := newRootCommandForCustomCommands()
	require.NoError(t, addCustomCommandsFromDir(rootCmd, nil, commandsDir, []string{"testguiapp"}, true, map[string]int{}))
	require.Contains(t, commandNames(rootCmd), "testguiapp")

	require.NoError(t, os.RemoveAll(appPath))
	rootCmd = newRootCommandForCustomCommands()
	require.NoError(t, addCustomCommandsFromDir(rootCmd, nil, commandsDir, []string{"testguiapp"}, true, map[string]int{}))
	require.NotContains(t, commandNames(rootCmd), "testguiapp")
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
	home := t.TempDir()
	bin := t.TempDir()
	dirs := hostAppSearchDirs("linux", false, hostAppEnv{HomeDir: home, PathEnv: bin})
	require.Equal(t, []string{
		bin,
		"/snap/bin",
		"/var/lib/flatpak/exports/bin",
		filepath.Join(home, ".local", "share", "flatpak", "exports", "bin"),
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
	}, dirs)
}

func TestHostAppSearchDirsWSL2(t *testing.T) {
	windowsMount := t.TempDir()
	dirs := hostAppSearchDirs("linux", true, hostAppEnv{WindowsMount: windowsMount})
	require.Equal(t, []string{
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
	bin := t.TempDir()
	first := filepath.Join(bin, "dbeaver")
	second := filepath.Join(bin, "dbeaver-ce")
	require.NoError(t, os.WriteFile(first, []byte("#!/bin/sh\n"), 0755))
	require.NoError(t, os.WriteFile(second, []byte("#!/bin/sh\n"), 0755))

	got := resolveHostApp("dbeaver,dbeaver-ce", "linux", false, hostAppEnv{PathEnv: bin})
	require.Equal(t, first, got)
}

func TestResolveHostAppLinuxPath(t *testing.T) {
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
