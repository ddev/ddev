package cmd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ddev/ddev/pkg/fileutil"
	"github.com/ddev/ddev/pkg/util"
)

type hostAppEnv struct {
	HomeDir             string
	PathEnv             string
	ProgramFiles        string
	ProgramFilesX86     string
	LocalAppData        string
	WindowsMount        string
	MacApplicationsRoot string
}

func currentHostAppEnv() hostAppEnv {
	homeDir, _ := os.UserHomeDir()
	return hostAppEnv{
		HomeDir:             homeDir,
		PathEnv:             os.Getenv("PATH"),
		ProgramFiles:        os.Getenv("ProgramFiles"),
		ProgramFilesX86:     os.Getenv("ProgramFiles(x86)"),
		LocalAppData:        os.Getenv("LOCALAPPDATA"),
		WindowsMount:        "/mnt/c",
		MacApplicationsRoot: "/Applications",
	}
}

func hostAppSearchDirs(goos string, wsl2 bool, env hostAppEnv) []string {
	dirs := []string{}
	switch {
	case wsl2:
		dirs = append(dirs, filepath.Join(env.WindowsMount, "Program Files"), filepath.Join(env.WindowsMount, "Program Files (x86)"))
	case goos == "darwin":
		dirs = append(dirs,
			filepath.Join(env.HomeDir, "Applications"),
			env.MacApplicationsRoot,
			filepath.Join(env.MacApplicationsRoot, "Setapp"),
			"/Network/Applications",
		)
	case goos == "linux":
		for dir := range strings.SplitSeq(env.PathEnv, string(os.PathListSeparator)) {
			if dir != "" {
				dirs = append(dirs, dir)
			}
		}
		dirs = append(dirs,
			"/snap/bin",
			"/var/lib/flatpak/exports/bin",
			filepath.Join(env.HomeDir, ".local", "share", "flatpak", "exports", "bin"),
		)
	case goos == "windows":
		for _, dir := range []string{env.ProgramFiles, env.ProgramFilesX86} {
			if dir != "" {
				dirs = append(dirs, dir)
			}
		}
		if env.LocalAppData != "" {
			dirs = append(dirs, filepath.Join(env.LocalAppData, "Programs"))
		}
	}
	return dirs
}

func resolveHostApp(directive, goos string, wsl2 bool, env hostAppEnv) string {
	dirs := hostAppSearchDirs(goos, wsl2, env)
	for candidate := range strings.SplitSeq(directive, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || filepath.IsAbs(candidate) {
			continue
		}

		var name string
		hasPathSeparator := strings.ContainsAny(candidate, `/\`)
		if hasPathSeparator {
			name = filepath.FromSlash(candidate)
		} else {
			name = hostAppName(candidate, goos)
		}

		for _, dir := range dirs {
			appPath := filepath.Join(dir, name)
			if hostAppPathExists(appPath, goos, wsl2) {
				return appPath
			}
		}
	}
	return ""
}

func hostAppName(name, goos string) string {
	switch goos {
	case "darwin":
		if !strings.HasSuffix(name, ".app") {
			return name + ".app"
		}
	case "windows":
		if !strings.HasSuffix(name, ".exe") {
			return name + ".exe"
		}
	}
	return name
}

func hostAppPathExists(appPath, goos string, wsl2 bool) bool {
	if goos == "darwin" && strings.HasSuffix(appPath, ".app") {
		return fileutil.IsDirectory(appPath)
	}
	if !fileutil.FileExists(appPath) {
		return false
	}
	if goos == "linux" && !wsl2 {
		info, err := os.Stat(appPath)
		return err == nil && !info.IsDir() && info.Mode()&0111 != 0
	}
	return true
}

func hostAppExportPath(appPath, goos string) string {
	if goos != "windows" || appPath == "" {
		return appPath
	}
	return util.WindowsPathToCygwinPath(strings.ReplaceAll(appPath, `\`, "/"))
}
