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
			out[i] = v
			return out, i
		}
	}
	out = append(out, v)
	return out, len(out) - 1
}

func promptViewName(parent qtwidgets.QWidgetLike) (string, bool) {
	dlg := qtwidgets.NewQDialog(parent)
	defer func() {
		if dlg.Alive() {
			dlg.DeleteLater()
		}
	}()
	dlg.SetObjectName("saveViewDialog")
	dlg.SetWindowTitle("Save View")
	dlg.SetMinimumWidth(420)

	lay := qtwidgets.NewQVBoxLayout(dlg)
	lay.SetContentsMargins(qtcore.QMargins{Left: 14, Top: 14, Right: 14, Bottom: 14})
	lay.SetSpacing(10)

	lbl := qtwidgets.NewQLabelWithText("View name:", dlg)
	lay.AddWidget(lbl)

	input := qtwidgets.NewQLineEdit(dlg)
	input.SetObjectName("saveViewName")
	input.SetPlaceholderText("e.g. Downloads & Backup")
	lay.AddWidget(input)

	buttons := qtwidgets.NewQDialogButtonBoxWithStandardButton(
		qtwidgets.QDialogButtonBoxOk|qtwidgets.QDialogButtonBoxCancel,
		dlg,
	)
	okBtn := buttons.Button(qtwidgets.QDialogButtonBoxOk)
	okBtn.SetEnabled(false)
	input.OnTextChanged(func(text string) {
		okBtn.SetEnabled(strings.TrimSpace(text) != "")
	})
	buttons.OnAccepted(func() { dlg.Accept() })
	buttons.OnRejected(dlg.Reject)
	lay.AddWidget(buttons)

	dlg.Resize(420, dlg.SizeHint().Height)
	input.SetFocus()

	if dlg.Exec() != int(qtwidgets.QDialogAccepted) || !input.Alive() {
		return "", false
	}
	return strings.TrimSpace(input.Text()), true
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

	if v.Split {
		if !w.IsSplit() {
			w.SetSplit(true)
		}
		if v.LeftURL != "" {
			w.leftPane.navigate(v.LeftURL)
		}
		rightURL := v.RightURL
		if rightURL == "" {
			rightURL = v.LeftURL
		}
		if rightURL != "" && w.rightPane != nil {
			w.rightPane.navigate(rightURL)
		}
		avail := v.Width - sidebarW
		if avail <= 0 {
			avail = w.paneSplitter.Width()
		}
		if avail > 0 {
			half := avail / 2
			w.paneSplitter.SetSizes([]int{half, avail - half})
		}
		w.setActivePane(w.leftPane)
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

func (w *MainWindow) rebuildViewsMenu() {
	if w.viewsMenu == nil || !w.viewsMenu.Alive() {
		return
	}
	w.viewsMenu.Clear()
	if len(w.cfg.SavedViews) == 0 {
		empty := w.viewsMenu.AddActionText("No saved views")
		empty.SetEnabled(false)
		return
	}
	for _, view := range w.cfg.SavedViews {
		v := view
		label := strings.ReplaceAll(v.Name, "&", "&&")
		act := w.viewsMenu.AddActionText(label)
		act.OnTriggered(func(bool) { w.ApplyView(v) })
	}
}
