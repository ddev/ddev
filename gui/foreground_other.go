//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// handOffToRunningApp is for Windows, where a second launch must pass the
// foreground to the running app.
func handOffToRunningApp() bool { return false }

// raiseWindow is for Windows, where Focus can leave the window behind.
func raiseWindow(*application.WebviewWindow) {}
