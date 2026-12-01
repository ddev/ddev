//go:build !linux

package main

// hasTrayHost is true: Windows has a notification area and macOS a menu bar.
func hasTrayHost() bool { return true }
