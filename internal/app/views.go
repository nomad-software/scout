package app

import (
	"slices"
	"strings"

	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/scout/internal/config"
)

// captureCurrentView snapshots the window size, split status, and open
// directory URLs of the pane(s) into a SavedView.
func (w *MainWindow) captureCurrentView(name string) config.SavedView {
	width := w.win.Width()
	if width < config.MinWindowWidth {
		width = w.cfg.Window.Width
	}
	height := w.win.Height()
	if height < config.MinWindowHeight {
		height = w.cfg.Window.Height
	}
	v := config.SavedView{
		Name:    strings.TrimSpace(name),
		Width:   width,
		Height:  height,
		Split:   w.IsSplit(),
		LeftURL: w.leftPane.loadedURL,
	}
	if w.IsSplit() && w.rightPane != nil {
		v.RightURL = w.rightPane.loadedURL
	}
	return v
}

// upsertSavedView replaces an existing saved view with the same name or
// appends v to the list, returning the updated slice and the entry's index.
func upsertSavedView(views []config.SavedView, v config.SavedView) ([]config.SavedView, int) {
	out := slices.Clone(views)
	for i := range out {
		if out[i].Name == v.Name {
			if v.Shortcut == "" {
				v.Shortcut = out[i].Shortcut
			}
			out[i] = v
			return out, i
		}
	}
	out = append(out, v)
	return out, len(out) - 1
}

func promptViewName(parent qtwidgets.QWidgetLike) (string, bool) {
	return promptTextDialog(parent, "saveViewDialog", "Save View", "View name:", "e.g. Downloads & Backup", func(s string) bool {
		return s != ""
	})
}

func (w *MainWindow) promptSaveView() {
	defer w.focusActiveView()
	name, ok := promptViewName(w.win)
	if !ok || name == "" {
		return
	}
	v := w.captureCurrentView(name)
	nextViews, _ := upsertSavedView(w.cfg.SavedViews, v)

	if w.cfgPath != "" && !w.cfgLoadFailed {
		w.captureSettings()
		nextCfg := w.cfg
		nextCfg.SavedViews = nextViews
		if err := config.SaveTo(w.cfgPath, nextCfg); err != nil {
			w.showError("Could not save view: " + err.Error())
			return
		}
	}
	w.cfg.SavedViews = nextViews
	w.applyViewShortcuts()
	w.rebuildViewsMenu()
	if w.win.Alive() {
		w.win.StatusBar().ShowMessageFull("Saved view \""+v.Name+"\"", 3000)
	}
}

// ApplyView restores a saved view's window size, split mode, and pane URLs.
func (w *MainWindow) ApplyView(v config.SavedView) {
	if !w.win.Alive() {
		return
	}
	if v.Width >= config.MinWindowWidth && v.Height >= config.MinWindowHeight {
		w.win.Resize(v.Width, v.Height)
	}

	sidebarW := w.cfg.Window.SidebarWidth
	if sizes := w.splitter.Sizes(); len(sizes) > 0 && sizes[0] >= config.MinSidebarWidth {
		sidebarW = sizes[0]
	}
	avail := v.Width - sidebarW
	if avail <= 0 {
		avail = w.paneSplitter.Width()
	}
	if avail > 0 {
		w.splitter.SetSizes([]int{sidebarW, avail})
	}

	if v.Split {
		if v.LeftURL != "" {
			w.leftPane.navigate(v.LeftURL)
		}
		rightURL := v.RightURL
		if rightURL == "" {
			rightURL = w.leftPane.loadedURL
		}
		if !w.IsSplit() {
			// Open the right pane directly at rightURL so no extra KIO listing
			// or phantom Back history entry is created for leftPane's old URL.
			w.openRightPane(rightURL, avail)
		} else {
			if rightURL != "" && w.rightPane != nil {
				w.rightPane.navigate(rightURL)
			}
			if avail > 0 {
				half := avail / 2
				w.paneSplitter.SetSizes([]int{half, avail - half})
			}
		}
		w.setActivePane(w.leftPane)
		w.updatePaneHighlights()
		w.syncActivePaneUI()
		w.leftPane.focusActiveView()
	} else {
		if w.IsSplit() {
			w.SetSplit(false)
		}
		if v.LeftURL != "" {
			w.leftPane.navigate(v.LeftURL)
		}
		w.syncActivePaneUI()
		w.leftPane.focusActiveView()
	}

	w.scheduleSave()
}

// populateSavedViewsMenu appends an action for each saved view (or a disabled
// placeholder when none exist) to menu.
func (w *MainWindow) populateSavedViewsMenu(menu *qtwidgets.QMenu) {
	if len(w.cfg.SavedViews) == 0 {
		empty := menu.AddActionText("No saved views")
		empty.SetEnabled(false)
		return
	}
	for _, view := range w.cfg.SavedViews {
		v := view
		label := strings.ReplaceAll(v.Name, "&", "&&")
		act := menu.AddActionText(label)
		if v.Shortcut != "" {
			ks := keySequence(v.Shortcut)
			act.SetShortcut(ks)
			ks.Delete()
			act.SetShortcutContext(qtcore.WidgetShortcut)
			act.SetShortcutVisibleInContextMenu(true)
		}
		act.OnTriggered(func(bool) { w.ApplyView(v) })
	}
}

func (w *MainWindow) rebuildViewsMenu() {
	if w.viewsMenu == nil || !w.viewsMenu.Alive() {
		return
	}
	w.viewsMenu.Clear()
	w.populateSavedViewsMenu(w.viewsMenu)
}
