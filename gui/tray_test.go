package main

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func items(m *application.Menu) []*application.MenuItem {
	var l []*application.MenuItem
	for i := 0; m.ItemAt(i) != nil; i++ {
		l = append(l, m.ItemAt(i))
	}
	return l
}

func labels(m *application.Menu) []string {
	var l []string
	for _, i := range items(m) {
		l = append(l, i.Label())
	}
	return l
}

// A menu built anew for each status once kept about 37 KB per status with
// 25 projects, as Wails keeps every item it makes.
func TestTrayMenu(t *testing.T) {
	tm := &trayMenu{app: &application.App{Menu: &application.MenuManager{}}, srv: &serveClient{}}
	tm.build()
	require.Equal(t, []string{"Open DDEV", "", "Start all", "Stop all", "Power off", "", "About DDEV", "Quit DDEV app"}, labels(tm.menu))
	menu, built := tm.menu, items(tm.menu)

	stopped := []project{{Name: "a", Status: "stopped"}, {Name: "b", Status: "stopped"}}
	running := []project{{Name: "a", Status: "running", Up: true}, {Name: "b", Status: "stopped"}}
	tm.update(stopped)
	require.True(t, tm.startAll.Enabled())
	require.False(t, tm.stopAll.Enabled())
	tm.update(running)
	require.True(t, tm.stopAll.Enabled())
	tm.update(running[:1])
	require.False(t, tm.startAll.Enabled())

	require.Same(t, menu, tm.menu)
	for i, item := range items(tm.menu) {
		require.Same(t, built[i], item, "a status keeps the items")
	}
}

func TestTrayWithoutDdev(t *testing.T) {
	tm := &trayMenu{app: &application.App{Menu: &application.MenuManager{}}}
	tm.build()
	tm.update(nil)
	require.Equal(t, []string{"Open DDEV", "", "Quit DDEV app"}, labels(tm.menu))
}
