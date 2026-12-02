package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// desktop is the only MyGo dependency the app model needs. Tests use a fake.
type desktop struct{ win *mygo.Window }

func (d *desktop) Update(fn func()) {
	if d.win != nil {
		d.win.Update(fn)
	}
}

func (d *desktop) Close() {
	if d.win != nil {
		d.win.Close()
	}
}

func main() {
	agent.ExtendPath() // agents that are node scripts need node on PATH when started from Finder
	// The archive has one writer across processes as well as goroutines.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	d := &desktop{}
	a := newApp(d, agent.Runners())
	// Load before starting the native event loop. A database that cannot be
	// opened or read disables writes for this launch, so the file stays
	// available for recovery.
	// The language applies before the first frame: load errors below are
	// written in it.
	setLang(loadSettings(settingsPath()).Language)
	// Sync stays off, with no request to any server, until a server URL is
	// set and this device signed in (Settings → Sync).
	a.syncCfg = cloudsync.Load(a.syncConfigDir())
	dbFile := databasePath()
	a.dbPath = dbFile
	if st, err := store.Open(dbFile); err != nil {
		a.historyError = T("Database tidak dibuka; penyimpanan dinonaktifkan. ") + dbFile + ": " + err.Error()
	} else {
		defer st.Close()
		if !a.syncCfg.Enabled() {
			if err := st.ForgetSyncState(); err != nil {
				log.Printf("orqestra: clearing sync state: %v", err)
			}
		}
		if err := a.openStore(st, historyPath()); err != nil {
			a.historyError = T("Data tidak dimuat; penyimpanan dinonaktifkan. ") + dbFile + ": " + err.Error()
		} else {
			writer := newHistoryWriter(saveSessions(st))
			defer writer.close()
			a.saveHistory = writer.submit
			a.record = func(fn func(*store.Store) error) { writer.do(func() error { return fn(st) }, a.recordDone) }
			if a.syncCfg.Enabled() {
				if res, err := mergeProjects(st); err != nil {
					log.Printf("orqestra: merging duplicate projects: %v", err)
				} else {
					if res.Changed {
						if err := a.loadOps(st); err != nil {
							log.Printf("orqestra: reloading after merge: %v", err)
						}
					}
					a.applyProjectMerges(res)
				}
			}
		}
	}
	path := settingsPath()
	a.prefs = loadSettings(path)
	// Settings writes are tiny but still I/O: keep them off the UI thread.
	// One slot, latest wins: a queued older value is replaced.
	saves := make(chan settings, 1)
	go func() {
		for s := range saves {
			if err := saveSettings(path, s); err != nil {
				log.Printf("orqestra: saving settings: %v", err)
			}
		}
	}()
	a.saveSettings = func(s settings) { // UI thread only: one producer
		select {
		case <-saves:
		default:
		}
		saves <- s
	}
	// The window chrome follows the chosen theme; "system" follows the desktop.
	a.applyTheme = func(source string) { mygo.Theme.SetSource(mygo.ThemeSource(source)) }
	mygo.Theme.SetSource(mygo.ThemeSource(a.appearance()))

	mygo.App.WhenReady(func() {
		a.systemDark = mygo.Theme.IsDark()
		d.win = mygo.NewWindow(mygo.WindowOptions{
			Title:                "Orqestra",
			TitleBarStyle:        mygo.TitleBarHidden,
			TitleBarHeight:       headerHeight,
			TrafficLightPosition: trafficLights,
			Width:                1360,
			Height:               860,
			MinWidth:             560,
			MinHeight:            380,
			StateKey:             "main",
			Content:              ui.View(a.view),
		})
		a.browseFolder = func(start string) (string, bool) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: T("Folder kerja"),
				DefaultPath: start, ButtonLabel: T("Pakai folder ini"), Directory: true, CreateDirectories: true})
			if err != nil || len(paths) == 0 {
				return "", false
			}
			return paths[0], true
		}
		a.pickFiles = func() []string {
			paths, _ := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: T("Lampirkan file"), Multiple: true})
			return paths
		}
		a.windowFocused = true
		d.win.OnFocus(func() {
			mygo.ClearNotifications() // what the owner can now see does not wait there
			d.Update(func() { a.windowFocused = true })
		})
		d.win.OnBlur(func() { d.Update(func() { a.windowFocused = false }) })
		a.notify = func(n notice) {
			go func() {
				_ = mygo.NewNotification(mygo.NotificationOptions{ID: n.ID, Title: n.Title, Subtitle: n.Sub,
					Body: n.Body, Group: n.ID}).Show()
			}()
		}
		mygo.App.OnNotificationClick(func(id string) {
			d.win.Show()
			d.win.Focus()
			d.Update(func() { a.openFromNotice(id) })
		})
		a.loadModels()    // after the window exists: answers arrive through d.Update
		a.loadManifests() // boards of the projects, for the sidebar
		a.loadProfiles()
		a.loadAccount() // nothing without a server URL and a sign-in
		mygo.Theme.OnUpdated(func() {
			dark := mygo.Theme.IsDark()
			d.Update(func() { a.systemDark = dark })
		})
		// Every close (button, Cmd+Q, window manager, Primary+W) is held here
		// and decided by requestQuit on the UI thread. Cleanup runs in
		// OnClosed, which a session ending (logout) also reaches.
		d.win.OnClose(func(e *mygo.CloseEvent) {
			if !a.allowClose {
				e.PreventDefault()
				d.Update(a.requestQuit)
			}
		})
		d.win.OnClosed(a.shutdown)
		a.fullScreen = d.win.ToggleFullScreen
		// MyGo quits on SIGTERM like Cmd+Q, which asks while an agent works;
		// the system cannot answer, so the signal also marks the quit as one
		// that stops the agents without asking.
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		go func() {
			for range term {
				a.terminating.Store(true)
				d.Update(a.terminate)
			}
		}()
		mygo.App.SetMenu(a.menu())
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
