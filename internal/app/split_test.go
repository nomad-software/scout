package app

import (
	"os"
	"path/filepath"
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

func TestSplitViewToolbarShortcutFocusAndPlaces(t *testing.T) {
	root := makeFixtureDir(t)
	alphaDir := filepath.Join(root, "alpha")
	betaDir := filepath.Join(root, "beta")
	wantRoot := bridge.NormalizeLocationURL(root)
	wantAlpha := bridge.NormalizeLocationURL(alphaDir)
	wantBeta := bridge.NormalizeLocationURL(betaDir)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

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
			t.Fatalf("expected 3 rows in initial pane, got %d", w.Tree().RowCount())
		}

		// Starts in single-pane mode with Split button placed right after New.
		if w.IsSplit() {
			t.Fatalf("window should start in single-pane mode")
		}
		if w.paneSplitter.Count() != 1 {
			t.Fatalf("paneSplitter count = %d, want 1", w.paneSplitter.Count())
		}
		if w.leftPane.pathBar.ActiveHighlight() {
			t.Errorf("single-pane pathBar should not show split active outline")
		}

		splitAct := w.acts["split"]
		if splitAct == nil || !splitAct.IsCheckable() || splitAct.IsChecked() {
			t.Fatalf("split action invalid: act=%v checkable=%v checked=%v",
				splitAct, splitAct != nil && splitAct.IsCheckable(), splitAct != nil && splitAct.IsChecked())
		}
		if got := splitAct.Shortcut().ToString(); got != "Ctrl+S" {
			t.Errorf("split shortcut = %q, want %q", got, "Ctrl+S")
		}
		if got := w.shortcuts["switch_pane"].Key().ToString(); got != "F6" {
			t.Errorf("switch_pane shortcut = %q, want %q", got, "F6")
		}

		newBtn := w.toolbar.WidgetForAction(w.acts["new"])
		splitBtn := w.toolbar.WidgetForAction(splitAct)
		searchBtn := w.toolbar.WidgetForAction(w.acts["search"])
		if newBtn.X() >= splitBtn.X() || splitBtn.X() >= searchBtn.X() {
			t.Errorf("toolbar button order wrong: new.X=%d split.X=%d search.X=%d",
				newBtn.X(), splitBtn.X(), searchBtn.X())
		}

		// Clicking Split opens a second pane to the current directory and focuses it.
		qutetest.Click(splitBtn)
		if !waitUntil(func() bool { return w.IsSplit() && w.paneSplitter.Count() == 2 }, 2*time.Second) {
			t.Fatalf("clicking Split did not open second pane (split=%v count=%d)", w.IsSplit(), w.paneSplitter.Count())
		}
		if !splitAct.IsChecked() {
			t.Errorf("split action should be checked while split view is active")
		}
		if w.activePane != w.rightPane {
			t.Errorf("newly opened right pane should be focused")
		}
		if w.rightPane.loadedURL != wantRoot {
			t.Errorf("right pane initial URL = %q, want %q", w.rightPane.loadedURL, wantRoot)
		}
		if !waitUntil(func() bool { return w.rightPane.fileTree.RowCount() == 3 }, 5*time.Second) {
			t.Fatalf("right pane expected 3 rows, got %d", w.rightPane.fileTree.RowCount())
		}
		if !w.rightPane.pathBar.ActiveHighlight() || w.leftPane.pathBar.ActiveHighlight() {
			t.Errorf("active outline state wrong: left=%v right=%v, want left=false right=true",
				w.leftPane.pathBar.ActiveHighlight(), w.rightPane.pathBar.ActiveHighlight())
		}

		// Verify rendered top edge of active pathBar uses theme Highlight colour,
		// while inactive pathBar does not.
		qutetest.Wait(40)
		pal := qtgui.QGuiApplicationPalette()
		hl := pal.Color(qtgui.QPaletteHighlight)
		pal.Delete()
		checkTopEdgeHighlight := func(pb *qtwidgets.QWidget, wantHighlight bool, label string) {
			pngPath := filepath.Join(t.TempDir(), label+".png")
			if err := qute.SaveScreenshot(pb, pngPath); err != nil {
				t.Errorf("SaveScreenshot(%s): %v", label, err)
				return
			}
			img, err := decodePNG(pngPath)
			if err != nil {
				t.Errorf("decodePNG(%s): %v", label, err)
				return
			}
			b := img.Bounds()
			r, g, bl, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+1).RGBA()
			near := colorNear(uint8(r>>8), uint8(g>>8), uint8(bl>>8), hl.R, hl.G, hl.B, 18)
			if near != wantHighlight {
				t.Errorf("%s top border RGB=(%d,%d,%d) highlight=(%d,%d,%d): near=%v, want %v",
					label, r>>8, g>>8, bl>>8, hl.R, hl.G, hl.B, near, wantHighlight)
			}
		}
		checkTopEdgeHighlight(w.rightPane.pathBar.Widget(), true, "active_right_pb")
		checkTopEdgeHighlight(w.leftPane.pathBar.Widget(), false, "inactive_left_pb")

		// Places sidebar click navigates ONLY the focused (right) pane.
		w.placesView.EmitPlaceActivated(alphaDir)
		if !waitUntil(func() bool { return w.rightPane.loadedURL == wantAlpha && w.rightPane.fileTree.RowCount() == 2 }, 5*time.Second) {
			t.Fatalf("Places click did not navigate right pane to alpha (url=%q rows=%d)",
				w.rightPane.loadedURL, w.rightPane.fileTree.RowCount())
		}
		if w.leftPane.loadedURL != wantRoot {
			t.Errorf("Places click unexpectedly changed unfocused left pane URL to %q", w.leftPane.loadedURL)
		}
		if got := w.statusLeft.Text(); got != "2 items" {
			t.Errorf("statusLeft while right pane active = %q, want %q", got, "2 items")
		}
		if got := w.QMainWindow().WindowTitle(); got != "alpha" {
			t.Errorf("window title while right pane active = %q, want %q", got, "alpha")
		}

		// Selecting an item in the inactive left pane programmatically must NOT overwrite status bar.
		leftModel := w.leftPane.fileTree.Widget().Model()
		leftSel := w.leftPane.fileTree.Widget().SelectionModel()
		for row := 0; row < leftModel.RowCount(); row++ {
			idx := leftModel.Index(row, 0)
			if name, _ := idx.Data().Value().(string); name == "readme.md" {
				leftSel.Select(idx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
				break
			}
		}
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "2 items" {
			t.Errorf("inactive pane selection changed statusLeft to %q, want %q", got, "2 items")
		}

		// Pressing F6 switches focus to the left pane and immediately updates
		// the pathBar outline, status bar, window title, and nav buttons.
		qutetest.Key(w.rightPane.fileTree.Widget(), qtcore.Key_F6, 0)
		if !waitUntil(func() bool { return w.activePane == w.leftPane }, 2*time.Second) {
			t.Fatalf("F6 did not switch active pane to left")
		}
		if !w.leftPane.pathBar.ActiveHighlight() || w.rightPane.pathBar.ActiveHighlight() {
			t.Errorf("after F6, outline state wrong: left=%v right=%v",
				w.leftPane.pathBar.ActiveHighlight(), w.rightPane.pathBar.ActiveHighlight())
		}
		if got := w.statusLeft.Text(); got != "readme.md" {
			t.Errorf("statusLeft after switching to left pane = %q, want %q", got, "readme.md")
		}
		if got := w.QMainWindow().WindowTitle(); got != filepath.Base(root) {
			t.Errorf("window title after switching to left pane = %q, want %q", got, filepath.Base(root))
		}
		if w.acts["back"].IsEnabled() {
			t.Errorf("Back should be disabled for left pane (no history)")
		}

		// Pressing F6 again returns to right pane where Back IS enabled (root -> alpha).
		qutetest.Key(w.leftPane.fileTree.Widget(), qtcore.Key_F6, 0)
		if !waitUntil(func() bool { return w.activePane == w.rightPane }, 2*time.Second) {
			t.Fatalf("second F6 did not switch active pane back to right")
		}
		if !w.acts["back"].IsEnabled() {
			t.Errorf("Back should be enabled for right pane")
		}
		if got := w.statusLeft.Text(); got != "2 items" {
			t.Errorf("statusLeft back on right pane = %q, want %q", got, "2 items")
		}

		// Clicking inside the left pane's pathBar activates the left pane and
		// navigates only the left pane when Places is clicked next.
		qutetest.Click(w.leftPane.pathBar.EditButton())
		if !waitUntil(func() bool { return w.activePane == w.leftPane && w.leftPane.pathBar.IsEditing() }, 2*time.Second) {
			t.Fatalf("clicking left pathBar Edit did not activate left pane")
		}
		// Clicking inside the right pane's tree switches focus back to right and exits left pathBar edit mode.
		qutetest.Click(w.rightPane.fileTree.Widget().Viewport())
		if !waitUntil(func() bool { return w.activePane == w.rightPane && !w.leftPane.pathBar.IsEditing() }, 2*time.Second) {
			t.Fatalf("clicking right pane did not switch active pane and exit left pathBar edit mode")
		}

		// Optional screenshot capture for visual inspection.
		if shot := os.Getenv("SCOUT_SPLIT_SHOT"); shot != "" {
			qutetest.Wait(60)
			_ = qute.SaveScreenshot(w.QMainWindow(), shot)
		}

		// While right pane is active at alpha and left pane is at root,
		// pressing Ctrl+S closes split view and ALWAYS keeps the left pane.
		w.placesView.EmitPlaceActivated(betaDir)
		if !waitUntil(func() bool { return w.rightPane.loadedURL == wantBeta }, 5*time.Second) {
			t.Fatalf("right pane did not navigate to beta")
		}
		qutetest.Key(w.rightPane.fileTree.Widget(), qtcore.Key_S, qtcore.ControlModifier)
		if !waitUntil(func() bool { return !w.IsSplit() && w.paneSplitter.Count() == 1 }, 2*time.Second) {
			t.Fatalf("Ctrl+S did not close split view (split=%v count=%d)", w.IsSplit(), w.paneSplitter.Count())
		}
		if splitAct.IsChecked() {
			t.Errorf("split action should be unchecked after Ctrl+S unsplit")
		}
		if w.CurrentURL() != wantRoot {
			t.Errorf("closing split view kept %q, want left pane %q", w.CurrentURL(), wantRoot)
		}
		if w.leftPane.pathBar.ActiveHighlight() {
			t.Errorf("left pathBar should clear active outline after closing split view")
		}
		if got := w.statusLeft.Text(); got != "readme.md" {
			t.Errorf("statusLeft after closing split = %q, want %q", got, "readme.md")
		}

		// Ctrl+S opens split view again from single-pane mode.
		qutetest.Key(w.leftPane.fileTree.Widget(), qtcore.Key_S, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.IsSplit() && w.paneSplitter.Count() == 2 }, 2*time.Second) {
			t.Fatalf("Ctrl+S did not open split view")
		}

		// Clicking Split toolbar button again returns to single-pane mode.
		qutetest.Click(splitBtn)
		if !waitUntil(func() bool { return !w.IsSplit() && w.paneSplitter.Count() == 1 }, 2*time.Second) {
			t.Fatalf("second Split click did not close split view")
		}
	})
}

func TestSplitViewCrossPaneCopyPasteSearchAndRestart(t *testing.T) {
	root := makeFixtureDir(t)
	betaDir := filepath.Join(root, "beta")
	wantBeta := bridge.NormalizeLocationURL(betaDir)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		w.Show()
		w.QMainWindow().ActivateWindow()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			w.Delete()
			t.Fatalf("expected 3 rows initially, got %d", w.Tree().RowCount())
		}

		// Open split view, navigate right pane to beta/, keep left pane at root.
		w.SetSplit(true)
		w.Navigate(betaDir)
		if !waitUntil(func() bool { return w.rightPane.loadedURL == wantBeta }, 5*time.Second) {
			w.Delete()
			t.Fatalf("right pane did not navigate to beta")
		}

		// Independent search: Ctrl+F in right pane only opens right pane's search bar.
		w.runAction("search")
		if !w.rightPane.searchBar.IsVisible() || w.leftPane.searchBar.IsVisible() {
			w.Delete()
			t.Fatalf("search visibility wrong: left=%v right=%v", w.leftPane.searchBar.IsVisible(), w.rightPane.searchBar.IsVisible())
		}
		w.rightPane.closeSearch()

		// Switch to left pane, select readme.md, Ctrl+C, F6 to right pane, Ctrl+V -> copies readme.md into beta/.
		w.SwitchPane()
		if w.activePane != w.leftPane {
			w.Delete()
			t.Fatalf("expected left pane active")
		}
		if !selectRowByName(w, "readme.md") {
			w.Delete()
			t.Fatalf("readme.md not found in left pane")
		}
		qutetest.Key(w.leftPane.fileTree.Widget(), qtcore.Key_C, qtcore.ControlModifier)
		qutetest.Wait(20)
		qutetest.Key(w.leftPane.fileTree.Widget(), qtcore.Key_F6, 0)
		if !waitUntil(func() bool { return w.activePane == w.rightPane }, 2*time.Second) {
			w.Delete()
			t.Fatalf("F6 did not switch to right pane")
		}
		qutetest.Key(w.rightPane.fileTree.Widget(), qtcore.Key_V, qtcore.ControlModifier)
		copied := filepath.Join(betaDir, "readme.md")
		if !waitUntil(func() bool {
			_, err := os.Stat(copied)
			return err == nil
		}, 5*time.Second) {
			w.Delete()
			t.Fatalf("cross-pane Ctrl+C -> F6 -> Ctrl+V did not copy readme.md into beta/")
		}

		// Settings changes (ShowHidden) apply to BOTH panes.
		s := w.newSettingsDialog()
		s.showHidden.SetChecked(true)
		if !s.apply() {
			s.dlg.Delete()
			w.Delete()
			t.Fatalf("settings apply failed")
		}
		s.dlg.Delete()
		if !waitUntil(func() bool { return w.leftPane.fileTree.ShowHidden() && w.rightPane.fileTree.ShowHidden() }, 3*time.Second) {
			w.Delete()
			t.Fatalf("ShowHidden did not apply to both panes: left=%v right=%v",
				w.leftPane.fileTree.ShowHidden(), w.rightPane.fileTree.ShowHidden())
		}

		// Closing while split and launching a new window always starts in single-pane mode.
		w.QMainWindow().Close()
		w.Delete()

		saved, err := config.LoadFrom(cfgPath)
		if err != nil {
			t.Fatalf("LoadFrom: %v", err)
		}
		if saved.Keybindings["split"] != "Ctrl+S" || saved.Keybindings["switch_pane"] != "F6" {
			t.Errorf("saved split keybindings = (%q, %q), want (Ctrl+S, F6)",
				saved.Keybindings["split"], saved.Keybindings["switch_pane"])
		}

		w2 := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w2.Delete()
		w2.Show()
		if w2.IsSplit() {
			t.Errorf("new window should start in single-pane mode on launch")
		}
	})
}
