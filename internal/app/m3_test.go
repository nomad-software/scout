package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/fml/internal/bridge"
	"github.com/nomad-software/fml/internal/config"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/qute/qtwidgets"
)

func TestRecursiveFilterBarAndKeyboardFlow(t *testing.T) {
	root := makeFixtureDir(t)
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
			t.Errorf("expected 3 top-level rows, got %d", w.Tree().RowCount())
			return
		}

		tv := w.Tree().Widget()
		model := tv.Model()

		// Expand alpha/ and alpha/nested/ so deep.txt is loaded in the tree.
		alphaIdx := model.Index(0, 0)
		tv.Expand(alphaIdx)
		if !waitUntil(func() bool { return model.RowCountFull(alphaIdx) == 2 }, 5*time.Second) {
			t.Errorf("expected 2 rows under alpha, got %d", model.RowCountFull(alphaIdx))
			return
		}
		nestedIdx := model.IndexFull(0, 0, alphaIdx)
		tv.Expand(nestedIdx)
		if !waitUntil(func() bool { return model.RowCountFull(nestedIdx) == 1 }, 5*time.Second) {
			t.Errorf("expected 1 row under alpha/nested, got %d", model.RowCountFull(nestedIdx))
			return
		}

		// Ctrl+F toggles the filter bar open and focuses the filter input.
		tv.SetFocus()
		qutetest.Key(tv, qtcore.Key_F, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.searchBar.IsVisible() }, 2*time.Second) {
			t.Errorf("Ctrl+F did not open search bar")
			return
		}

		// Filter for a file nested two levels deep ("deep") and verify recursive filtering.
		w.searchInput.SetText("deep")
		if !waitUntil(func() bool {
			if model.RowCount() != 1 {
				return false
			}
			a := model.Index(0, 0)
			if model.RowCountFull(a) != 1 {
				return false
			}
			n := model.IndexFull(0, 0, a)
			return model.RowCountFull(n) == 1
		}, 2*time.Second) {
			t.Errorf("recursive filter failed for 'deep': top=%d", model.RowCount())
			return
		}
		a := model.Index(0, 0)
		n := model.IndexFull(0, 0, a)
		d := model.IndexFull(0, 0, n)
		if got, _ := d.Data().Value().(string); got != "deep.txt" {
			t.Errorf("filtered nested item = %q, want %q", got, "deep.txt")
		}

		// Pressing Down in searchInput focuses the tree and selects row 0.
		w.searchInput.SetFocus()
		qutetest.Key(w.searchInput, qtcore.Key_Down, 0)
		if !waitUntil(func() bool { return tv.HasFocus() }, 2*time.Second) {
			t.Errorf("Down in searchInput did not move focus to file tree")
		}
		if cur := tv.CurrentIndex(); cur == nil || !cur.IsValid() || cur.Row() != 0 {
			t.Errorf("Down in searchInput did not select row 0")
		}

		// Pressing Escape in the tree closes the active filter bar and restores all rows.
		qutetest.Key(tv, qtcore.Key_Escape, 0)
		if !waitUntil(func() bool { return !w.searchBar.IsVisible() && w.Tree().RowCount() == 3 }, 2*time.Second) {
			t.Errorf("Escape in tree did not close search bar (visible=%v, rows=%d)", w.searchBar.IsVisible(), w.Tree().RowCount())
			return
		}

		// Ctrl+F toggles open and Ctrl+F again toggles closed.
		qutetest.Key(tv, qtcore.Key_F, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.searchBar.IsVisible() }, 2*time.Second) {
			t.Errorf("Ctrl+F did not reopen search bar")
			return
		}
		qutetest.Key(w.searchInput, qtcore.Key_F, qtcore.ControlModifier)
		if !waitUntil(func() bool { return !w.searchBar.IsVisible() }, 2*time.Second) {
			t.Errorf("second Ctrl+F did not toggle search bar closed")
		}
	})
}

func TestDragAndDropFoldersAndPlaces(t *testing.T) {
	root := makeFixtureDir(t)
	placeDest := t.TempDir()
	placeDestURL := bridge.NormalizeLocationURL(placeDest)
	readmePath := filepath.Join(root, "readme.md")
	readmeURL := bridge.NormalizeLocationURL(readmePath)
	alphaPath := filepath.Join(root, "alpha")
	alphaURL := bridge.NormalizeLocationURL(alphaPath)
	betaCopied := filepath.Join(root, "beta", "readme.md")
	placeMoved := filepath.Join(placeDest, "readme.md")
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	makeURLMime := func(rawURLs ...string) *qtcore.QMimeData {
		md := qtcore.NewQMimeData()
		qurls := make([]*qtcore.QUrl, 0, len(rawURLs))
		for _, raw := range rawURLs {
			qurls = append(qurls, qtcore.NewQUrlWithUrl(raw))
		}
		md.SetUrls(qurls)
		for _, u := range qurls {
			u.Delete()
		}
		return md
	}

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		if !w.placesView.IsDropOnPlaceEnabled() {
			t.Errorf("placesView.IsDropOnPlaceEnabled() = false, want true")
		}

		mgr := kiowidgets.FileUndoManagerSelf()
		recorded := 0
		undone := 0
		c1 := mgr.OnJobRecordingFinished(func(kiowidgets.FileUndoManagerCommandType) { recorded++ })
		defer c1.Disconnect()
		c2 := mgr.OnUndoJobFinished(func() { undone++ })
		defer c2.Disconnect()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 rows, got %d", w.Tree().RowCount())
			return
		}

		tv := w.Tree().Widget()
		model := tv.Model()

		// Verify dragging a selected row yields only col 0 as draggable and clean URLs without duplicates.
		if !selectRowByName(w, "readme.md") {
			t.Errorf("readme.md not found")
			return
		}
		var draggable []*qtcore.QModelIndex
		for _, si := range tv.SelectionModel().SelectedIndexes() {
			if model.Flags(si)&qtcore.ItemIsDragEnabled != 0 {
				draggable = append(draggable, si)
			}
		}
		dragMime := model.MimeData(draggable)
		if dragMime == nil {
			t.Errorf("model.MimeData(draggable) returned nil")
		} else {
			defer dragMime.Delete()
			urls := dragMime.Urls()
			got := make([]string, len(urls))
			for i, u := range urls {
				got[i] = u.ToString()
				u.Delete()
			}
			if len(got) != 1 || got[0] != readmeURL {
				t.Errorf("drag mime urls = %v, want [%q]", got, readmeURL)
			}
		}

		// Locate beta/ row center in viewport coordinates.
		var betaCenter qtcore.QPointF
		foundBeta := false
		for row := 0; row < model.RowCount(); row++ {
			idx := model.Index(row, 0)
			if name, _ := idx.Data().Value().(string); name == "beta" {
				r := tv.VisualRect(idx)
				betaCenter = qtcore.QPointF{
					X: float64(r.X + r.Width/2),
					Y: float64(r.Y + r.Height/2),
				}
				foundBeta = true
				break
			}
		}
		if !foundBeta {
			t.Errorf("beta row not found")
			return
		}

		sendDrop := func(pos qtcore.QPointF, actions qtcore.DropActions, md *qtcore.QMimeData, mods qtcore.KeyboardModifiers) (moveAccepted, dropAccepted bool) {
			evEnter := qtgui.NewQDragEnterEventWithPointF(pos, actions, md, qtcore.LeftButton, mods)
			defer evEnter.Delete()
			qtcore.QCoreApplicationSendEvent(tv.Viewport(), evEnter)

			evMove := qtgui.NewQDragMoveEventWithPointF(pos, actions, md, qtcore.LeftButton, mods)
			defer evMove.Delete()
			qtcore.QCoreApplicationSendEvent(tv.Viewport(), evMove)
			moveAccepted = evMove.IsAccepted()

			evDrop := qtgui.NewQDropEventWithPointF(pos, actions, md, qtcore.LeftButton, mods)
			defer evDrop.Delete()
			qtcore.QCoreApplicationSendEvent(tv.Viewport(), evDrop)
			dropAccepted = evDrop.IsAccepted()
			return
		}

		// 1. Copy-drop readme.md onto beta/ (ControlModifier) -> beta/readme.md created, source kept.
		beforeRec := recorded
		mdCopy := makeURLMime(readmeURL)
		defer mdCopy.Delete()
		if _, ok := sendDrop(betaCenter, qtcore.CopyAction|qtcore.MoveAction, mdCopy, qtcore.ControlModifier); !ok {
			t.Errorf("copy drop event onto beta/ was not accepted")
			return
		}
		if !waitUntil(func() bool {
			_, err := os.Stat(betaCopied)
			return err == nil && recorded > beforeRec
		}, 5*time.Second) {
			t.Errorf("copy-drop onto beta/ did not create/record %s (recorded=%d)", betaCopied, recorded)
			return
		}
		if _, err := os.Stat(readmePath); err != nil {
			t.Errorf("source readme.md missing after copy-drop: %v", err)
		}

		// Undo copy-drop removes beta/readme.md.
		beforeUndo := undone
		w.Undo()
		if !waitUntil(func() bool {
			_, err := os.Stat(betaCopied)
			return os.IsNotExist(err) && undone > beforeUndo
		}, 5*time.Second) {
			t.Errorf("Undo did not remove copy-dropped %s (undone=%d)", betaCopied, undone)
			return
		}

		// 2. Move-drop readme.md onto beta/ (ShiftModifier) -> moved cleanly and undoable.
		beforeRec = recorded
		mdMove := makeURLMime(readmeURL)
		defer mdMove.Delete()
		if _, ok := sendDrop(betaCenter, qtcore.CopyAction|qtcore.MoveAction, mdMove, qtcore.ShiftModifier); !ok {
			t.Errorf("move drop event onto beta/ was not accepted")
			return
		}
		if !waitUntil(func() bool {
			_, dstErr := os.Stat(betaCopied)
			_, srcErr := os.Stat(readmePath)
			return dstErr == nil && os.IsNotExist(srcErr) && recorded > beforeRec
		}, 5*time.Second) {
			t.Errorf("move-drop onto beta/ did not move/record readme.md (recorded=%d)", recorded)
			return
		}
		beforeUndo = undone
		w.Undo()
		if !waitUntil(func() bool {
			_, srcErr := os.Stat(readmePath)
			_, dstErr := os.Stat(betaCopied)
			return srcErr == nil && os.IsNotExist(dstErr) && undone > beforeUndo
		}, 5*time.Second) {
			t.Errorf("Undo did not restore move-dropped readme.md (undone=%d)", undone)
			return
		}

		// 3. Self-drop guard: dropping alpha/ onto alpha/ must be rejected on both DragMove and Drop.
		alphaIdx := model.Index(0, 0)
		alphaRect := tv.VisualRect(alphaIdx)
		alphaCenter := qtcore.QPointF{
			X: float64(alphaRect.X + alphaRect.Width/2),
			Y: float64(alphaRect.Y + alphaRect.Height/2),
		}
		mdSelf := makeURLMime(alphaURL)
		defer mdSelf.Delete()
		if moveOK, dropOK := sendDrop(alphaCenter, qtcore.MoveAction, mdSelf, qtcore.ShiftModifier); moveOK || dropOK {
			t.Errorf("self-drop of alpha/ onto alpha/ was unexpectedly accepted (move=%v, drop=%v)", moveOK, dropOK)
		}

		// 4. Drop onto a Place in KFilePlacesView -> DropJob moves file and records Undo.
		beforeRec = recorded
		mdPlace := makeURLMime(readmeURL)
		defer mdPlace.Delete()
		evPlace := qtgui.NewQDropEventWithPointF(qtcore.QPointF{X: 10, Y: 10}, qtcore.CopyAction|qtcore.MoveAction, mdPlace, qtcore.LeftButton, qtcore.ShiftModifier)
		defer evPlace.Delete()
		w.placesView.EmitUrlsDropped(placeDestURL, evPlace.Ptr(), w.win.Ptr())
		if !waitUntil(func() bool {
			_, dstErr := os.Stat(placeMoved)
			_, srcErr := os.Stat(readmePath)
			return dstErr == nil && os.IsNotExist(srcErr) && recorded > beforeRec
		}, 5*time.Second) {
			t.Errorf("drop onto Places did not move/record readme.md to %s (recorded=%d)", placeMoved, recorded)
			return
		}
		beforeUndo = undone
		w.Undo()
		if !waitUntil(func() bool {
			_, srcErr := os.Stat(readmePath)
			_, dstErr := os.Stat(placeMoved)
			return srcErr == nil && os.IsNotExist(dstErr) && undone > beforeUndo
		}, 5*time.Second) {
			t.Errorf("Undo did not restore file dropped onto Places (undone=%d)", undone)
		}
	})
}

func TestKeyboardShortcutsPolish(t *testing.T) {
	root := makeFixtureDir(t)
	alphaDir := filepath.Join(root, "alpha")
	wantRoot := bridge.NormalizeLocationURL(root)
	wantAlpha := bridge.NormalizeLocationURL(alphaDir)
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
			t.Errorf("expected 3 rows initially, got %d", w.Tree().RowCount())
			return
		}

		tv := w.Tree().Widget()
		tv.SetFocus()

		// Navigate into alpha, then test Alt+Left (Back), Alt+Right (Forward), Alt+Up (Up).
		w.Navigate(alphaDir)
		if !waitUntil(func() bool { return w.CurrentURL() == wantAlpha && w.Tree().RowCount() == 2 }, 5*time.Second) {
			t.Errorf("Navigate(alpha) failed: url=%q rows=%d", w.CurrentURL(), w.Tree().RowCount())
			return
		}

		qutetest.Key(tv, qtcore.Key_Left, qtcore.AltModifier)
		if !waitUntil(func() bool { return w.CurrentURL() == wantRoot }, 2*time.Second) {
			t.Errorf("Alt+Left did not go back: url=%q, want %q", w.CurrentURL(), wantRoot)
			return
		}

		qutetest.Key(tv, qtcore.Key_Right, qtcore.AltModifier)
		if !waitUntil(func() bool { return w.CurrentURL() == wantAlpha }, 2*time.Second) {
			t.Errorf("Alt+Right did not go forward: url=%q, want %q", w.CurrentURL(), wantAlpha)
			return
		}

		qutetest.Key(tv, qtcore.Key_Up, qtcore.AltModifier)
		if !waitUntil(func() bool { return w.CurrentURL() == wantRoot }, 2*time.Second) {
			t.Errorf("Alt+Up did not go up: url=%q, want %q", w.CurrentURL(), wantRoot)
			return
		}

		// Ctrl+L focuses path bar edit mode; Escape cancels back to tree.
		qutetest.Key(tv, qtcore.Key_L, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.pathBar.IsEditing() && w.pathBar.LineEdit().HasFocus() }, 2*time.Second) {
			t.Errorf("Ctrl+L did not activate/focus pathBar (editing=%v)", w.pathBar.IsEditing())
			return
		}
		qutetest.Key(w.pathBar.LineEdit(), qtcore.Key_Escape, 0)
		if !waitUntil(func() bool { return !w.pathBar.IsEditing() && tv.HasFocus() }, 2*time.Second) {
			t.Errorf("Escape in pathBar did not exit edit mode and refocus tree")
			return
		}

		// Ctrl+L then Return on same path exits edit mode and refocuses tree.
		qutetest.Key(tv, qtcore.Key_L, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.pathBar.IsEditing() }, 2*time.Second) {
			t.Errorf("second Ctrl+L did not enter edit mode")
			return
		}
		qutetest.Key(w.pathBar.LineEdit(), qtcore.Key_Return, 0)
		if !waitUntil(func() bool { return !w.pathBar.IsEditing() && tv.HasFocus() }, 2*time.Second) {
			t.Errorf("Return in pathBar did not refocus tree")
			return
		}

		// Ctrl+L then focusing the file tree exits path bar edit mode back to normal breadcrumb mode.
		qutetest.Key(tv, qtcore.Key_L, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.pathBar.IsEditing() && w.pathBar.LineEdit().HasFocus() }, 2*time.Second) {
			t.Errorf("third Ctrl+L did not enter edit mode")
			return
		}
		tv.SetFocus()
		if !waitUntil(func() bool { return !w.pathBar.IsEditing() && tv.HasFocus() }, 2*time.Second) {
			t.Errorf("moving focus from pathBar to file tree did not exit edit mode (editing=%v, treeFocus=%v)", w.pathBar.IsEditing(), tv.HasFocus())
			return
		}

		// F5 refreshes the listing and picks up externally created files.
		if err := os.WriteFile(filepath.Join(root, "fresh.txt"), []byte("new"), 0o644); err != nil {
			t.Errorf("WriteFile fresh.txt: %v", err)
			return
		}
		qutetest.Key(tv, qtcore.Key_F5, 0)
		if !waitUntil(func() bool { return w.Tree().RowCount() == 4 }, 5*time.Second) {
			t.Errorf("F5 refresh did not show newly created file (rows=%d)", w.Tree().RowCount())
		}
	})
}

func TestKeyboardShortcutsSettingsTab(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()
		qutetest.Wait(40)

		s := w.newSettingsDialog()
		defer s.dlg.Delete()

		if s.tabs.Count() != 5 || s.tabs.TabText(3) != "User interface" || s.tabs.TabText(4) != "Keyboard Shortcuts" {
			t.Fatalf("unexpected tabs: count=%d tab3=%q tab4=%q", s.tabs.Count(), s.tabs.TabText(3), s.tabs.TabText(4))
		}
		if len(s.shortcutEdits) != len(shortcutSpecs) {
			t.Fatalf("shortcut edits count = %d, want %d", len(s.shortcutEdits), len(shortcutSpecs))
		}
		if !s.tabs.Widget(4).IsAncestorOf(s.shortcutEdits["search"].AsQWidget()) {
			t.Errorf("search shortcut edit is not inside the Keyboard Shortcuts tab")
		}

		// Change both a toolbar action shortcut (search) and a QShortcut (refresh), then apply.
		ksSearch := keySequence("Ctrl+Shift+F")
		s.shortcutEdits["search"].SetKeySequence(ksSearch)
		ksSearch.Delete()
		ksRefresh := keySequence("Ctrl+R")
		s.shortcutEdits["refresh"].SetKeySequence(ksRefresh)
		ksRefresh.Delete()
		ksEditPath := keySequence("Ctrl+G")
		s.shortcutEdits["edit_path"].SetKeySequence(ksEditPath)
		ksEditPath.Delete()

		if !s.apply() {
			t.Fatalf("apply() failed for valid custom shortcuts")
		}
		if got := w.acts["search"].Shortcut().ToString(); got != "Ctrl+Shift+F" {
			t.Errorf("search QAction shortcut = %q, want %q", got, "Ctrl+Shift+F")
		}
		if got := w.shortcuts["refresh"].Key().ToString(); got != "Ctrl+R" {
			t.Errorf("refresh QShortcut key = %q, want %q", got, "Ctrl+R")
		}
		if got := w.pathBar.EditButton().ToolTip(); got != "Edit path (Ctrl+G)" {
			t.Errorf("pathBar edit button tooltip = %q, want %q", got, "Edit path (Ctrl+G)")
		}

		saved, err := config.LoadFrom(cfgPath)
		if err != nil {
			t.Fatalf("LoadFrom saved config: %v", err)
		}
		if saved.Keybindings["search"] != "Ctrl+Shift+F" || saved.Keybindings["refresh"] != "Ctrl+R" || saved.Keybindings["edit_path"] != "Ctrl+G" {
			t.Errorf("saved keybindings = %+v", saved.Keybindings)
		}

		// Clashing shortcuts must be refused, switch to the Keyboard Shortcuts tab, and report action labels.
		s.tabs.SetCurrentIndex(0)
		ksClash := keySequence("Ctrl+R")
		s.shortcutEdits["search"].SetKeySequence(ksClash)
		ksClash.Delete()

		var warningText string
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			box := qtwidgets.QMessageBoxCast(m)
			warningText = box.Text()
			qutetest.Click(box.Button(qtwidgets.QMessageBoxOk))
		})
		if s.apply() {
			t.Errorf("clashing shortcuts should not be applied")
		}
		if s.tabs.CurrentIndex() != 4 {
			t.Errorf("active tab after clash = %d, want 4 (Keyboard Shortcuts)", s.tabs.CurrentIndex())
		}
		if !strings.Contains(warningText, "Ctrl+R: Refresh, Search") {
			t.Errorf("clash warning = %q, want %q", warningText, "Ctrl+R: Refresh, Search")
		}

		// Restore Defaults resets all editors back to DefaultKeybindings.
		qutetest.Click(s.restoreShortcuts)
		qutetest.Wait(20)
		if got := s.shortcutEdits["search"].KeySequence().ToString(); got != config.DefaultKeybindings["search"] {
			t.Errorf("after Restore Defaults, search = %q, want %q", got, config.DefaultKeybindings["search"])
		}
		if got := s.shortcutEdits["refresh"].KeySequence().ToString(); got != config.DefaultKeybindings["refresh"] {
			t.Errorf("after Restore Defaults, refresh = %q, want %q", got, config.DefaultKeybindings["refresh"])
		}
		if !s.apply() {
			t.Fatalf("apply() after Restore Defaults failed")
		}
		if got := w.acts["search"].Shortcut().ToString(); got != config.DefaultKeybindings["search"] {
			t.Errorf("restored search QAction shortcut = %q, want %q", got, config.DefaultKeybindings["search"])
		}
	})
}
