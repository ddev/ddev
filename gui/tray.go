package main

import (
	"runtime"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// trayMenu keeps the tray menu in step with the projects.
type trayMenu struct {
	app  *application.App
	tray *application.SystemTray
	// srv is nil when ddev gui could not start.
	srv   *serveClient
	show  func()
	icons *trayIcons
	// navigate shows the window and a target, such as "about".
	navigate func(target string)
	last     []project
	// menu is built once and lists no projects: Wails keeps every item until
	// its menu is cleared, and KDE's tray may crash when an open menu gets
	// new items (#9275).
	menu              *application.Menu
	startAll, stopAll *application.MenuItem
}

// startTray adds the tray icon and its menu. toggle runs on a click.
func startTray(t *trayMenu, toggle func()) {
	t.tray = t.app.SystemTray.New()
	t.icons = newTrayIcons(t.tray, runtime.GOOS)
	if runtime.GOOS == "linux" {
		// Without a label, Wails names the item "Wails". The hover text shows
		// the label, so a tooltip would repeat it. macOS shows a label as text.
		t.tray.SetLabel("DDEV")
	} else {
		t.tray.SetTooltip("DDEV")
	}
	// Wails opens the menu on a right-click only if the tray has a menu when
	// the app starts, before follow's first status.
	t.build()
	t.update(nil)
	t.tray.SetMenu(t.menu)
	if runtime.GOOS != "darwin" {
		// As other Windows and Linux tray apps do, a click shows or hides the
		// window. A macOS menu bar extra opens its menu.
		t.tray.OnClick(toggle)
	}
	go t.follow()
}

func (t *trayMenu) follow() {
	waitForTrayWindow()
	first := true
	for {
		var changed <-chan struct{}
		var projects []project
		failed := t.srv == nil
		if t.srv != nil {
			changed = t.srv.Changed()
			var err error
			projects, err = t.srv.Projects()
			failed = err != nil
		}
		if first || !slices.Equal(projects, t.last) {
			first, t.last = false, projects
			application.InvokeAsync(func() { t.update(projects) })
		}
		running := 0
		if t.srv != nil {
			running = len(t.srv.RunningJobs())
		}
		t.icons.set(stateOf(projects, running, failed))
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
		}
	}
}

// build makes the menu. It shows no errors: the icon turns red, and the
// window says why.
func (t *trayMenu) build() {
	m := t.app.NewMenu()
	m.Add("Open DDEV").OnClick(func(*application.Context) { t.show() })
	m.AddSeparator()
	if t.srv != nil {
		t.startAll = m.Add("Start all").OnClick(t.global("start-all"))
		// The window asks before these.
		t.stopAll = m.Add("Stop all").OnClick(t.open("stop-all"))
		m.Add("Power off").OnClick(t.open("poweroff"))
		m.AddSeparator()
		m.Add("About DDEV").OnClick(t.open("about"))
	}
	m.Add("Quit DDEV app").OnClick(func(*application.Context) { t.app.Quit() })
	t.menu = m
}

// update enables Start all and Stop all when they have work.
func (t *trayMenu) update(projects []project) {
	if t.srv == nil {
		return
	}
	running := 0
	for _, p := range projects {
		if p.Up {
			running++
		}
	}
	setEnabled(t.startAll, len(projects) > running)
	setEnabled(t.stopAll, running > 0)
}

// setEnabled changes an item only if needed: on Linux each change sends the
// whole menu to the tray again.
func setEnabled(i *application.MenuItem, enabled bool) {
	if i.Enabled() != enabled {
		i.SetEnabled(enabled)
	}
}

func (t *trayMenu) global(action string) func(*application.Context) {
	return t.post("/api/actions/" + action)
}

func (t *trayMenu) open(target string) func(*application.Context) {
	return func(*application.Context) { t.navigate(target) }
}

func (t *trayMenu) post(path string) func(*application.Context) {
	return func(*application.Context) {
		if t.srv == nil {
			return
		}
		if err := t.srv.Post(path); err != nil {
			t.app.Dialog.Error().SetTitle("DDEV").SetMessage(err.Error()).Show()
		}
	}
}
