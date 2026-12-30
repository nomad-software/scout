package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
)

func TestSavedViewsToolbarSubmenuAndSettingsTab(t *testing.T) {
	root := makeFixtureDir(t)
	alphaDir := filepath.Join(root, "alpha")
	betaDir := filepath.Join(root, "beta")
	wantRoot := bridge.NormalizeLocationURL(root)
	wantAlpha := bridge.NormalizeLocationURL(alphaDir)
	wantBeta := bridge.NormalizeLocationURL(betaDir)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	shotDir := os.Getenv("SCOUT_VIEWS_SHOT_DIR")

	fillSaveViewModal := func(name string) {
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			var ed *qtwidgets.QLineEdit
			var okBtn *qtwidgets.QPushButton
			var visit func(o *qtcore.QObject)
			visit = func(o *qtcore.QObject) {
				if le := qtwidgets.QLineEditCast(o); le != nil {
					ed = le
				}
				if box := qtwidgets.QDialogButtonBoxCast(o); box != nil {
					okBtn = box.Button(qtwidgets.QDialogButtonBoxOk)
				}
				for _, c := range o.Children() {
					visit(c)
				}
			}
			visit(m.AsQObject())
			if ed == nil || okBtn == nil {
				t.Errorf("Save View dialog missing input or OK button")
				return
			}
			if okBtn.IsEnabled() {
				t.Errorf("Save View OK button should start disabled for empty name")
			}
			ed.SetText(name)
			if !okBtn.IsEnabled() {
				t.Errorf("Save View OK button should be enabled after typing name")
			}
			qutetest.Click(okBtn)
		})
	}

	findMenuAction := func(menu *qtwidgets.QMenu, label string) *qtgui.QAction {
		for _, a := range menu.Actions() {
			clean := strings.ReplaceAll(a.Text(), "&&", "&")
			if clean == label {
				return a
			}
		}
		return nil
	}

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()
		w.QMainWindow().ActivateWindow()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Fatalf("expected 3 rows initially, got %d", w.Tree().RowCount())
		}

		// Verify Views button sits right after Split in the same toolbar section
		// (no separator between split and views) and has a split popup menu.
		actions := w.toolbar.Actions()
		splitIdx, viewsIdx := -1, -1
		for i, a := range actions {
			if a.Ptr() == w.acts["split"].Ptr() {
				splitIdx = i
			}
			if a.Ptr() == w.acts["views"].Ptr() {
				viewsIdx = i
			}
		}
		if splitIdx < 0 || viewsIdx != splitIdx+1 {
			t.Fatalf("expected views immediately after split with no separator: splitIdx=%d viewsIdx=%d", splitIdx, viewsIdx)
		}
		if viewsIdx+1 >= len(actions) || !actions[viewsIdx+1].IsSeparator() {
			t.Errorf("expected separator after views toolbar button")
		}

		viewsBtn := qtwidgets.QToolButtonCast(w.toolbar.WidgetForAction(w.acts["views"]))
		if viewsBtn == nil || viewsBtn.Menu() == nil {
			t.Fatalf("Views toolbar button missing popup menu")
		}
		if viewsBtn.PopupMode() != qtwidgets.QToolButtonMenuButtonPopup {
			t.Errorf("Views button popup mode = %v, want QToolButtonMenuButtonPopup", viewsBtn.PopupMode())
		}
		if acts := w.viewsMenu.Actions(); len(acts) != 1 || acts[0].IsEnabled() || acts[0].Text() != "No saved views" {
			t.Errorf("empty viewsMenu actions = %d, want 1 disabled 'No saved views'", len(acts))
		}

		// 1. Save a single-pane view via the toolbar Views button.
		w.QMainWindow().Resize(960, 600)
		qutetest.Wait(30)
		fillSaveViewModal("Root Single")
		w.runAction("views")

		saved, err := config.LoadFrom(cfgPath)
		if err != nil {
			t.Fatalf("LoadFrom after saving single view: %v", err)
		}
		if len(saved.SavedViews) != 1 {
			t.Fatalf("saved views len = %d, want 1", len(saved.SavedViews))
		}
		v0 := saved.SavedViews[0]
		if v0.Name != "Root Single" || v0.Width != 960 || v0.Height != 600 || v0.Split || v0.LeftURL != wantRoot || v0.RightURL != "" {
			t.Errorf("saved single view = %+v", v0)
		}

		// 2. Open split view, resize window, navigate both panes, and save a split view with '&' in name.
		w.QMainWindow().Resize(1240, 740)
		qutetest.Wait(30)
		w.SetSplit(true)
		w.leftPane.navigate(alphaDir)
		w.rightPane.navigate(betaDir)
		if !waitUntil(func() bool { return w.leftPane.loadedURL == wantAlpha && w.rightPane.loadedURL == wantBeta }, 5*time.Second) {
			t.Fatalf("split panes failed to navigate (left=%q right=%q)", w.leftPane.loadedURL, w.rightPane.loadedURL)
		}
		fillSaveViewModal("Alpha & Beta")
		w.runAction("views")

		if len(w.viewsMenu.Actions()) != 2 {
			t.Fatalf("viewsMenu actions = %d, want 2", len(w.viewsMenu.Actions()))
		}
		singleAct := findMenuAction(w.viewsMenu, "Root Single")
		splitAct := findMenuAction(w.viewsMenu, "Alpha & Beta")
		if singleAct == nil || splitAct == nil {
			t.Fatalf("missing saved view menu items (single=%v split=%v)", singleAct != nil, splitAct != nil)
		}

		if shotDir != "" {
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(w.QMainWindow(), filepath.Join(shotDir, "window_views_toolbar.png"))
		}

		// 3. Selecting "Root Single" from the submenu restores single-pane mode, size, and URL.
		singleAct.Trigger()
		if !waitUntil(func() bool {
			return !w.IsSplit() && w.CurrentURL() == wantRoot && w.QMainWindow().Width() == 960 && w.QMainWindow().Height() == 600
		}, 3*time.Second) {
			t.Fatalf("restoring Root Single failed: split=%v url=%q size=%dx%d",
				w.IsSplit(), w.CurrentURL(), w.QMainWindow().Width(), w.QMainWindow().Height())
		}

		// 4. Selecting "Alpha & Beta" from the submenu restores split mode, size, and both pane URLs.
		splitAct.Trigger()
		if !waitUntil(func() bool {
			return w.IsSplit() && w.leftPane.loadedURL == wantAlpha && w.rightPane != nil && w.rightPane.loadedURL == wantBeta &&
				w.QMainWindow().Width() == 1240 && w.QMainWindow().Height() == 740
		}, 3*time.Second) {
			t.Fatalf("restoring Alpha & Beta failed: split=%v left=%q right=%v size=%dx%d",
				w.IsSplit(), w.leftPane.loadedURL, w.rightPane, w.QMainWindow().Width(), w.QMainWindow().Height())
		}

		// 5. Settings -> Views tab lists saved views, can save current view, and can delete a view.
		s := w.newSettingsDialog()
		defer s.dlg.Delete()
		s.tabs.SetCurrentIndex(3)
		s.dlg.Show()
		qutetest.Wait(40)

		if s.viewsTable.RowCount() != 2 {
			t.Fatalf("settingsViewsTable rows = %d, want 2", s.viewsTable.RowCount())
		}
		if got := s.viewsTable.Item(1, 0).Text(); got != "Alpha & Beta" {
			t.Errorf("row 1 name = %q, want Alpha & Beta", got)
		}
		if got := s.viewsTable.Item(1, 1).Text(); got != "Split" {
			t.Errorf("row 1 layout = %q, want Split", got)
		}
		if got := s.viewsTable.Item(1, 2).Text(); got != "1240×740" {
			t.Errorf("row 1 size = %q, want 1240×740", got)
		}
		if got := s.viewsTable.Item(1, 3).Text(); !strings.Contains(got, alphaDir) || !strings.Contains(got, betaDir) {
			t.Errorf("row 1 locations = %q, want both %q and %q", got, alphaDir, betaDir)
		}

		if shotDir != "" {
			_ = qute.SaveScreenshot(s.dlg, filepath.Join(shotDir, "settings_views_tab.png"))
		}

		// Save a new view from the Settings -> Views tab.
		var saveBtn, deleteBtn *qtwidgets.QPushButton
		var findBtns func(o *qtcore.QObject)
		findBtns = func(o *qtcore.QObject) {
			if pb := qtwidgets.QPushButtonCast(o); pb != nil {
				switch pb.ObjectName() {
				case "settingsViewSave":
					saveBtn = pb
				case "settingsViewDelete":
					deleteBtn = pb
				}
			}
			for _, c := range o.Children() {
				findBtns(c)
			}
		}
		findBtns(s.tabs.Widget(3).AsQObject())
		if saveBtn == nil || deleteBtn == nil {
			t.Fatalf("missing Views tab buttons (save=%v delete=%v)", saveBtn != nil, deleteBtn != nil)
		}
		if deleteBtn.IsEnabled() {
			t.Errorf("Delete button should be disabled with no row selected")
		}

		fillSaveViewModal("From Settings")
		qutetest.Click(saveBtn)
		if s.viewsTable.RowCount() != 3 {
			t.Fatalf("rows after Save Current = %d, want 3", s.viewsTable.RowCount())
		}

		// Select row 0 ("Root Single") and delete it, then Apply.
		s.viewsTable.SelectRow(0)
		qutetest.Wait(20)
		if !deleteBtn.IsEnabled() {
			t.Errorf("Delete button should be enabled when row 0 is selected")
		}
		qutetest.Click(deleteBtn)
		if s.viewsTable.RowCount() != 2 {
			t.Fatalf("rows after Delete = %d, want 2", s.viewsTable.RowCount())
		}
		if !s.apply() {
			t.Fatalf("settings apply() failed")
		}

		// Verify persistence and live toolbar submenu update.
		reloaded, err := config.LoadFrom(cfgPath)
		if err != nil {
			t.Fatalf("LoadFrom after settings apply: %v", err)
		}
		if len(reloaded.SavedViews) != 2 || reloaded.SavedViews[0].Name != "Alpha & Beta" || reloaded.SavedViews[1].Name != "From Settings" {
			t.Errorf("reloaded SavedViews = %+v", reloaded.SavedViews)
		}
		if findMenuAction(w.viewsMenu, "Root Single") != nil {
			t.Errorf("deleted view 'Root Single' still present in viewsMenu")
		}
		if findMenuAction(w.viewsMenu, "From Settings") == nil {
			t.Errorf("new view 'From Settings' missing from viewsMenu")
		}

		// 6. Right-click context menu (both empty-space and selection) exposes
		//    a "Views" submenu with "Save View…" and every saved view.
		findViewsSub := func(m *qtwidgets.QMenu) *qtwidgets.QMenu {
			for _, child := range m.Children() {
				if sub := qtwidgets.QMenuCast(child); sub != nil && sub.ObjectName() == "viewsContextSubmenu" {
					return sub
				}
			}
			return nil
		}

		// Empty-space context menu: save a new view via "Save View…".
		emptyMenu := w.buildContextMenu(w.activePane, nil)
		emptySub := findViewsSub(emptyMenu)
		if emptySub == nil {
			emptyMenu.Delete()
			t.Fatalf("empty-space context menu missing Views submenu")
		}
		saveCtxAct := findMenuAction(emptySub, "Save View…")
		if saveCtxAct == nil {
			emptyMenu.Delete()
			t.Fatalf("Views submenu missing 'Save View…'")
		}
		if findMenuAction(emptySub, "Alpha & Beta") == nil || findMenuAction(emptySub, "From Settings") == nil {
			t.Errorf("Views submenu missing saved views")
		}
		w.SetSplit(false)
		w.Navigate(root)
		w.QMainWindow().Resize(900, 560)
		qutetest.Wait(20)
		fillSaveViewModal("From Context Menu")
		saveCtxAct.Trigger()
		emptyMenu.Delete()

		if findMenuAction(w.viewsMenu, "From Context Menu") == nil {
			t.Errorf("view saved from context menu missing in viewsMenu")
		}

		// Selection context menu: select "Alpha & Beta" from the Views submenu and verify restore.
		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Fatalf("expected 3 rows in root, got %d", w.Tree().RowCount())
		}
		if !selectRowByName(w, "readme.md") {
			t.Fatalf("readme.md not found")
		}
		selMenu := w.buildContextMenu(w.activePane, w.activePane.fileTree.SelectedItems())
		selSub := findViewsSub(selMenu)
		if selSub == nil {
			selMenu.Delete()
			t.Fatalf("selection context menu missing Views submenu")
		}
		restoreAct := findMenuAction(selSub, "Alpha & Beta")
		if restoreAct == nil {
			selMenu.Delete()
			t.Fatalf("selection Views submenu missing 'Alpha & Beta'")
		}
		restoreAct.Trigger()
		selMenu.Delete()

		if !waitUntil(func() bool {
			return w.IsSplit() && w.leftPane.loadedURL == wantAlpha && w.rightPane != nil && w.rightPane.loadedURL == wantBeta &&
				w.QMainWindow().Width() == 1240 && w.QMainWindow().Height() == 740
		}, 3*time.Second) {
			t.Errorf("selecting 'Alpha & Beta' from context menu did not restore view: split=%v left=%q size=%dx%d",
				w.IsSplit(), w.leftPane.loadedURL, w.QMainWindow().Width(), w.QMainWindow().Height())
		}
		// Opening a split view from single-pane mode must not leave a phantom Back history entry on rightPane.
		if len(w.rightPane.history) != 1 || w.rightPane.goBack() {
			t.Errorf("restored rightPane had unexpected phantom history: %v", w.rightPane.history)
		}

		// 7. Upsert replaces an existing saved view in place, Move Up/Down reorder in Settings,
		//    cancel Save View is a no-op, and ApplyView handles split->split & empty RightURL.
		w.ApplyView(config.SavedView{
			Name:    "SplitSame",
			Width:   1100,
			Height:  680,
			Split:   true,
			LeftURL: wantRoot,
		})
		if w.leftPane.loadedURL != wantRoot || w.rightPane.loadedURL != wantRoot {
			t.Errorf("ApplyView split with empty RightURL = (%q, %q), want (%q, %q)",
				w.leftPane.loadedURL, w.rightPane.loadedURL, wantRoot, wantRoot)
		}
		if got := formatViewLocations(config.SavedView{Split: true, LeftURL: wantRoot}); !strings.Contains(got, root+"  |  "+root) {
			t.Errorf("formatViewLocations(split empty right) = %q", got)
		}

		// Upsert existing name ("From Context Menu") updates instead of duplicating.
		beforeCount := len(w.cfg.SavedViews)
		fillSaveViewModal("From Context Menu")
		w.runAction("views")
		if len(w.cfg.SavedViews) != beforeCount {
			t.Errorf("saving existing view name changed count from %d to %d", beforeCount, len(w.cfg.SavedViews))
		}

		// Cancelling Save View dialog leaves saved views unchanged.
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			if dlg := qtwidgets.QDialogCast(m.AsQObject()); dlg != nil {
				dlg.Reject()
			}
		})
		w.runAction("views")
		if len(w.cfg.SavedViews) != beforeCount {
			t.Errorf("cancelling Save View changed count from %d to %d", beforeCount, len(w.cfg.SavedViews))
		}

		// Settings -> Views Move Up and Move Down buttons reorder rows cleanly.
		s2 := w.newSettingsDialog()
		defer s2.dlg.Delete()
		s2.tabs.SetCurrentIndex(3)
		var upBtn, downBtn *qtwidgets.QPushButton
		var findReorder func(o *qtcore.QObject)
		findReorder = func(o *qtcore.QObject) {
			if pb := qtwidgets.QPushButtonCast(o); pb != nil {
				switch pb.ObjectName() {
				case "settingsViewUp":
					upBtn = pb
				case "settingsViewDown":
					downBtn = pb
				}
			}
			for _, c := range o.Children() {
				findReorder(c)
			}
		}
		findReorder(s2.tabs.Widget(3).AsQObject())
		if upBtn == nil || downBtn == nil {
			t.Fatalf("missing Move Up/Down buttons in Views tab")
		}
		firstBefore := s2.viewsTable.Item(0, 0).Text()
		secondBefore := s2.viewsTable.Item(1, 0).Text()
		s2.viewsTable.SelectRow(0)
		qutetest.Wait(20)
		qutetest.Click(downBtn)
		if got := s2.viewsTable.Item(1, 0).Text(); got != firstBefore {
			t.Errorf("after Move Down, row 1 = %q, want %q", got, firstBefore)
		}
		qutetest.Click(upBtn)
		if got := s2.viewsTable.Item(0, 0).Text(); got != firstBefore || s2.viewsTable.Item(1, 0).Text() != secondBefore {
			t.Errorf("after Move Up, rows = (%q, %q), want (%q, %q)",
				s2.viewsTable.Item(0, 0).Text(), s2.viewsTable.Item(1, 0).Text(), firstBefore, secondBefore)
		}
		if !s2.apply() {
			t.Fatalf("s2.apply() failed")
		}

		// Save error surfaces in the status bar without mutating SavedViews.
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		origCfgPath := w.cfgPath
		w.cfgPath = filepath.Join(blocker, "settings.json")
		fillSaveViewModal("Should Fail")
		w.runAction("views")
		w.cfgPath = origCfgPath
		if !strings.Contains(w.QMainWindow().StatusBar().CurrentMessage(), "Could not save view") {
			t.Errorf("expected save error in status bar, got %q", w.QMainWindow().StatusBar().CurrentMessage())
		}
	})
}
