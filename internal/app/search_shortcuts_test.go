package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/ops"
	"github.com/nomad-software/scout/internal/search"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
)

func TestRecursiveFilterBarAndKeyboardFlow(t *testing.T) {
	root := makeFixtureDir(t)
	// Add a file 6 levels deep to verify the default 5-level depth limit and its setting.
	deep6Dir := filepath.Join(root, "l1", "l2", "l3", "l4", "l5")
	if err := os.MkdirAll(deep6Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep6Dir, "level6_only.txt"), []byte("deep6"), 0o644); err != nil {
		t.Fatal(err)
	}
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

		if !waitUntil(func() bool { return w.Tree().RowCount() == 4 }, 5*time.Second) {
			t.Errorf("expected 4 top-level rows, got %d", w.Tree().RowCount())
			return
		}

		tv := w.Tree().Widget()
		sv := w.activePane.searchView.Widget()

		// Ctrl+F opens the search bar and focuses the search input without expanding any folders.
		tv.SetFocus()
		qutetest.Key(tv, qtcore.Key_F, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.activePane.searchBar.IsVisible() }, 2*time.Second) {
			t.Errorf("Ctrl+F did not open search bar")
			return
		}

		// Substring search ("deep") finds unexpanded alpha/nested/deep.txt recursively.
		w.activePane.searchInput.SetText("deep")
		if !waitUntil(func() bool {
			return w.activePane.searchActive && w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1
		}, 3*time.Second) {
			t.Errorf("recursive substring search failed for 'deep': active=%v done=%v rows=%d",
				w.activePane.searchActive, w.activePane.searchProg.Done, w.activePane.searchView.RowCount())
			return
		}
		res, ok := w.activePane.searchView.ResultAt(0)
		if !ok || res.Name != "deep.txt" || res.RelDir != "alpha/nested" {
			t.Errorf("substring search result = %+v (ok=%v), want deep.txt in alpha/nested", res, ok)
		}

		// Default max depth (5) excludes level6_only.txt at depth 6.
		w.activePane.searchInput.SetText("level6_only")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchProg.Done }, 3*time.Second) {
			t.Errorf("search for level6_only did not finish")
			return
		}
		if w.activePane.searchView.RowCount() != 0 {
			t.Errorf("expected 0 results for depth-6 file with default MaxDepth=5, got %d", w.activePane.searchView.RowCount())
		}

		// Increasing Max depth to 6 in Settings immediately re-runs the active search and finds it.
		s := w.newSettingsDialog()
		defer s.dlg.Delete()
		if got := s.searchMaxDepth.Value(); got != config.DefaultSearchDepth {
			t.Errorf("settings search max depth = %d, want %d", got, config.DefaultSearchDepth)
		}
		s.searchMaxDepth.SetValue(6)
		if !s.apply() {
			t.Fatalf("settings apply() failed for search max depth")
		}
		if !waitUntil(func() bool {
			return w.activePane.searchActive && w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1
		}, 3*time.Second) {
			t.Errorf("expected depth-6 file after setting MaxDepth=6, got rows=%d", w.activePane.searchView.RowCount())
			return
		}
		if saved, err := config.LoadFrom(cfgPath); err != nil || saved.Search.MaxDepth != 6 {
			t.Errorf("saved search.max_depth = %d (err=%v), want 6", saved.Search.MaxDepth, err)
		}

		// Pressing Down in searchInput focuses the search results view and selects row 0.
		w.activePane.searchInput.SetFocus()
		qutetest.Key(w.activePane.searchInput, qtcore.Key_Down, 0)
		if !waitUntil(func() bool { return sv.HasFocus() }, 2*time.Second) {
			t.Errorf("Down in searchInput did not move focus to search results view")
		}
		if cur := sv.CurrentIndex(); cur == nil || !cur.IsValid() || cur.Row() != 0 {
			t.Errorf("Down in searchInput did not select row 0 in search results")
		}

		// Pressing Escape in the search results view closes search and returns focus to file tree.
		qutetest.Key(sv, qtcore.Key_Escape, 0)
		if !waitUntil(func() bool { return !w.activePane.searchBar.IsVisible() && !w.activePane.searchActive && tv.HasFocus() }, 2*time.Second) {
			t.Errorf("Escape in search results did not close search bar (visible=%v active=%v treeFocus=%v)",
				w.activePane.searchBar.IsVisible(), w.activePane.searchActive, tv.HasFocus())
			return
		}

		// Ctrl+F toggles open and Ctrl+F again toggles closed.
		qutetest.Key(tv, qtcore.Key_F, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.activePane.searchBar.IsVisible() }, 2*time.Second) {
			t.Errorf("Ctrl+F did not reopen search bar")
			return
		}
		qutetest.Key(w.activePane.searchInput, qtcore.Key_F, qtcore.ControlModifier)
		if !waitUntil(func() bool { return !w.activePane.searchBar.IsVisible() }, 2*time.Second) {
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

func TestDropPopupMenuTransientParentAndPosition(t *testing.T) {
	// Isolate KDE config so KIO::DropJob always uses default DndBehavior (AlwaysAsk).
	fakeHome := t.TempDir()
	xdgCfg := filepath.Join(fakeHome, ".config")
	if err := os.MkdirAll(xdgCfg, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", xdgCfg)

	root := makeFixtureDir(t)
	readmeURL := bridge.NormalizeLocationURL(filepath.Join(root, "readme.md"))
	placeDestDir := t.TempDir()
	placeDestURL := bridge.NormalizeLocationURL(placeDestDir)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Fatalf("expected 3 rows, got %d", w.Tree().RowCount())
		}

		tv := w.Tree().Widget()
		model := tv.Model()
		var betaCenter qtcore.QPointF
		for row := 0; row < model.RowCount(); row++ {
			idx := model.Index(row, 0)
			if name, _ := idx.Data().Value().(string); name == "beta" {
				r := tv.VisualRect(idx)
				betaCenter = qtcore.QPointF{
					X: float64(r.X + r.Width/2),
					Y: float64(r.Y + r.Height/2),
				}
				break
			}
		}

		makeURLMime := func(raw string) *qtcore.QMimeData {
			md := qtcore.NewQMimeData()
			u := qtcore.NewQUrlWithUrl(raw)
			md.SetUrls([]*qtcore.QUrl{u})
			u.Delete()
			return md
		}

		findVisibleDropMenu := func() *qtwidgets.QMenu {
			if pop := qtwidgets.QApplicationActivePopupWidget(); pop != nil {
				if m := qtwidgets.QMenuCast(pop.AsQObject()); m != nil && m.IsVisible() {
					return m
				}
			}
			for _, tl := range qtwidgets.QApplicationTopLevelWidgets() {
				if m := qtwidgets.QMenuCast(tl.AsQObject()); m != nil && m.IsVisible() {
					return m
				}
			}
			return nil
		}

		verifyDropMenu := func(label string, viewport *qtwidgets.QWidget, localPos qtcore.QPointF) {
			t.Helper()
			var menu *qtwidgets.QMenu
			if !waitUntil(func() bool {
				menu = findVisibleDropMenu()
				return menu != nil
			}, 5*time.Second) {
				t.Fatalf("%s: drop popup menu did not appear", label)
			}
			defer func() {
				if menu != nil && menu.Alive() {
					menu.Close()
					qutetest.Wait(20)
				}
			}()

			winHandle := w.win.WindowHandle()
			menuHandle := menu.WindowHandle()
			if winHandle == nil || menuHandle == nil {
				t.Fatalf("%s: missing window handle (win=%v menu=%v)", label, winHandle, menuHandle)
			}
			tp := menuHandle.TransientParent()
			if tp == nil || tp.Ptr() != winHandle.Ptr() {
				t.Errorf("%s: popup menu transientParent = %v, want main window handle %v", label, tp, winHandle)
			}

			wantGlobal := viewport.MapToGlobal(localPos.ToPoint())
			gotPos := menu.Pos()
			// Allow small style/screen clamping differences, but reject QMainWindow-offset
			// coordinates (which are shifted by the sidebar/toolbar/pathbar/header).
			dx := gotPos.X - wantGlobal.X
			dy := gotPos.Y - wantGlobal.Y
			if dx < -20 || dx > 20 || dy < -20 || dy > 20 {
				t.Errorf("%s: popup pos = (%d,%d), want near viewport global (%d,%d)",
					label, gotPos.X, gotPos.Y, wantGlobal.X, wantGlobal.Y)
			}
		}

		// 1. Unmodified drop onto beta/ in FileTree pops up the Move/Copy/Link menu
		//    with transientParent set to the main window and positioned at the viewport drop point.
		mdTree := makeURLMime(readmeURL)
		defer mdTree.Delete()
		evEnter := qtgui.NewQDragEnterEventWithPointF(betaCenter, qtcore.CopyAction|qtcore.MoveAction, mdTree, qtcore.LeftButton, qtcore.NoModifier)
		defer evEnter.Delete()
		qtcore.QCoreApplicationSendEvent(tv.Viewport(), evEnter)
		evMove := qtgui.NewQDragMoveEventWithPointF(betaCenter, qtcore.CopyAction|qtcore.MoveAction, mdTree, qtcore.LeftButton, qtcore.NoModifier)
		defer evMove.Delete()
		qtcore.QCoreApplicationSendEvent(tv.Viewport(), evMove)
		evDrop := qtgui.NewQDropEventWithPointF(betaCenter, qtcore.CopyAction|qtcore.MoveAction, mdTree, qtcore.LeftButton, qtcore.NoModifier)
		defer evDrop.Delete()
		qtcore.QCoreApplicationSendEvent(tv.Viewport(), evDrop)
		if !evDrop.IsAccepted() {
			t.Fatalf("unmodified drop onto beta/ was not accepted (betaCenter=%+v)", betaCenter)
		}
		verifyDropMenu("fileTree drop", tv.Viewport(), betaCenter)

		// 2. Unmodified drop onto a Place in KFilePlacesView also sets transientParent and maps viewport coords.
		placesItemView := qtwidgets.QAbstractItemViewFromPtr(w.placesView.Ptr(), qtcore.Borrowed)
		placePos := qtcore.QPointF{X: 24, Y: 24}
		mdPlace := makeURLMime(readmeURL)
		defer mdPlace.Delete()
		evPlace := qtgui.NewQDropEventWithPointF(placePos, qtcore.CopyAction|qtcore.MoveAction, mdPlace, qtcore.LeftButton, qtcore.NoModifier)
		defer evPlace.Delete()
		w.placesView.EmitUrlsDropped(placeDestURL, evPlace.Ptr(), w.win.Ptr())
		verifyDropMenu("placesView drop", placesItemView.Viewport(), placePos)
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
		if !waitUntil(func() bool { return w.activePane.pathBar.IsEditing() && w.activePane.pathBar.LineEdit().HasFocus() }, 2*time.Second) {
			t.Errorf("Ctrl+L did not activate/focus pathBar (editing=%v)", w.activePane.pathBar.IsEditing())
			return
		}
		qutetest.Key(w.activePane.pathBar.LineEdit(), qtcore.Key_Escape, 0)
		if !waitUntil(func() bool { return !w.activePane.pathBar.IsEditing() && tv.HasFocus() }, 2*time.Second) {
			t.Errorf("Escape in pathBar did not exit edit mode and refocus tree")
			return
		}

		// Ctrl+L then Return on same path exits edit mode and refocuses tree.
		qutetest.Key(tv, qtcore.Key_L, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.activePane.pathBar.IsEditing() }, 2*time.Second) {
			t.Errorf("second Ctrl+L did not enter edit mode")
			return
		}
		qutetest.Key(w.activePane.pathBar.LineEdit(), qtcore.Key_Return, 0)
		if !waitUntil(func() bool { return !w.activePane.pathBar.IsEditing() && tv.HasFocus() }, 2*time.Second) {
			t.Errorf("Return in pathBar did not refocus tree")
			return
		}

		// Ctrl+L then focusing the file tree exits path bar edit mode back to normal breadcrumb mode.
		qutetest.Key(tv, qtcore.Key_L, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.activePane.pathBar.IsEditing() && w.activePane.pathBar.LineEdit().HasFocus() }, 2*time.Second) {
			t.Errorf("third Ctrl+L did not enter edit mode")
			return
		}
		tv.SetFocus()
		if !waitUntil(func() bool { return !w.activePane.pathBar.IsEditing() && tv.HasFocus() }, 2*time.Second) {
			t.Errorf("moving focus from pathBar to file tree did not exit edit mode (editing=%v, treeFocus=%v)", w.activePane.pathBar.IsEditing(), tv.HasFocus())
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
		w.QMainWindow().ActivateWindow()
		w.Tree().Widget().SetFocus()
		qutetest.Wait(40)

		// Toggle toolbar shortcut (default Ctrl+T) hides and restores the toolbar.
		if got := w.shortcuts["toggle_toolbar"].Key().ToString(); got != "Ctrl+T" {
			t.Errorf("toggle_toolbar shortcut = %q, want %q", got, "Ctrl+T")
		}
		if !w.toolbar.IsVisible() {
			t.Errorf("toolbar should be shown by default")
		}
		qutetest.Key(w.Tree().Widget(), qtcore.Key_T, qtcore.ControlModifier)
		if !waitUntil(func() bool { return !w.toolbar.IsVisible() }, 2*time.Second) {
			t.Errorf("Ctrl+T did not hide toolbar")
		}
		qutetest.Key(w.Tree().Widget(), qtcore.Key_T, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.toolbar.IsVisible() }, 2*time.Second) {
			t.Errorf("second Ctrl+T did not restore toolbar")
		}

		s := w.newSettingsDialog()
		defer s.dlg.Delete()
		s.dlg.Show()
		qutetest.Wait(40)

		if dlgIcon := s.dlg.WindowIcon(); dlgIcon.IsNull() {
			t.Errorf("settings dialog window icon is null, want inherited Scout app icon")
		} else {
			dlgIcon.Delete()
		}

		if s.tabs.UsesScrollButtons() {
			t.Errorf("settings tabs should not use scroll buttons")
		}
		tabBarW := s.tabs.TabBar().SizeHint().Width
		if s.tabs.Width() < tabBarW {
			t.Errorf("settings tabs width %d < tab bar sizeHint width %d (tabs clipped)", s.tabs.Width(), tabBarW)
		}
		if h := s.dlg.Height(); h > 520 {
			t.Errorf("settings dialog height = %d, want compact fit (<= 520)", h)
		}
		if shot := os.Getenv("SCOUT_SETTINGS_SHOT"); shot != "" {
			_ = qute.SaveScreenshot(s.dlg, shot)
		}

		if s.tabs.Count() != 6 || s.tabs.TabText(1) != "User interface" || s.tabs.TabText(4) != "Views" || s.tabs.TabText(5) != "Keyboard Shortcuts" {
			t.Fatalf("unexpected tabs: count=%d tab1=%q tab4=%q tab5=%q", s.tabs.Count(), s.tabs.TabText(1), s.tabs.TabText(4), s.tabs.TabText(5))
		}
		if len(s.shortcutEdits) != len(shortcutSpecs) {
			t.Fatalf("shortcut edits count = %d, want %d", len(s.shortcutEdits), len(shortcutSpecs))
		}
		if !s.tabs.Widget(5).IsAncestorOf(s.shortcutEdits["search"].AsQWidget()) {
			t.Errorf("search shortcut edit is not inside the Keyboard Shortcuts tab")
		}
		if !s.tabs.Widget(1).IsAncestorOf(s.showToolbar.AsQWidget()) {
			t.Errorf("showToolbar checkbox is not inside the User interface tab")
		}
		if !s.showToolbar.IsChecked() || !w.toolbar.IsVisible() {
			t.Errorf("toolbar should be shown by default (checked=%v visible=%v)", s.showToolbar.IsChecked(), w.toolbar.IsVisible())
		}

		// Hiding the toolbar via User interface settings hides it immediately and persists.
		s.showToolbar.SetChecked(false)
		if !s.apply() {
			t.Fatalf("apply() failed when hiding toolbar")
		}
		if w.toolbar.IsVisible() {
			t.Errorf("toolbar still visible after unchecking Show the toolbar")
		}
		if savedTB, err := config.LoadFrom(cfgPath); err != nil || savedTB.UI.ShowToolbar {
			t.Errorf("saved ShowToolbar = %v (err=%v), want false", savedTB.UI.ShowToolbar, err)
		}
		// Re-show the toolbar so subsequent checks match defaults.
		s.showToolbar.SetChecked(true)
		if !s.apply() || !w.toolbar.IsVisible() {
			t.Errorf("toolbar should be visible again after re-checking Show the toolbar")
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
		if got := w.activePane.pathBar.EditButton().ToolTip(); got != "Edit path (Ctrl+G)" {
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
		if s.tabs.CurrentIndex() != 5 {
			t.Errorf("active tab after clash = %d, want 5 (Keyboard Shortcuts)", s.tabs.CurrentIndex())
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

func TestHasParentURL(t *testing.T) {
	tests := []struct {
		u    string
		want bool
	}{
		{"file:///", false},
		{"file://///", false},
		{"trash:/", false},
		{"sftp://host/", false},
		{"file:///home", true},
		{"file:///home/gary", true},
		{"sftp://host/var", true},
	}
	for _, tc := range tests {
		if got := hasParentURL(tc.u); got != tc.want {
			t.Errorf("hasParentURL(%q) = %v, want %v", tc.u, got, tc.want)
		}
	}
}

func TestSearchFolderNavigationOpenContainingAndHiddenToggle(t *testing.T) {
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
			t.Fatalf("expected 3 rows initially, got %d", w.Tree().RowCount())
		}

		// Search for ".hidden" with ShowHidden=false -> 0 matches; Ctrl+H reveals it live!
		w.runAction("search")
		w.activePane.searchInput.SetText("hidden")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchProg.Done }, 3*time.Second) {
			t.Fatalf("search for hidden did not finish")
		}
		if w.activePane.searchView.RowCount() != 0 {
			t.Errorf("expected 0 matches for hidden while ShowHidden=false, got %d", w.activePane.searchView.RowCount())
		}
		qutetest.Key(w.activePane.searchView.Widget(), qtcore.Key_H, qtcore.ControlModifier)
		if !waitUntil(func() bool { return w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1 }, 3*time.Second) {
			t.Errorf("expected 1 match for .hidden after Ctrl+H, got %d", w.activePane.searchView.RowCount())
		}

		// Search for "deep.txt" and invoke "Open Containing Folder" from its context menu.
		w.activePane.searchInput.SetText("deep.txt")
		if !waitUntil(func() bool { return w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1 }, 3*time.Second) {
			t.Fatalf("search for deep.txt did not find 1 match (rows=%d)", w.activePane.searchView.RowCount())
		}
		res, ok := w.activePane.searchView.ResultAt(0)
		if !ok {
			t.Fatalf("missing search result 0")
		}
		w.activePane.searchView.FocusFirstItem()
		ctxMenu := w.buildSearchContextMenu(w.activePane, w.activePane.searchView.SelectedKFileItems(), res)
		var openContaining *qtgui.QAction
		for _, a := range ctxMenu.Actions() {
			if strings.ReplaceAll(a.Text(), "&", "") == "Open Containing Folder" {
				openContaining = a
				break
			}
		}
		if openContaining == nil {
			ctxMenu.Delete()
			t.Fatalf("search context menu missing 'Open Containing Folder'")
		}
		openContaining.Trigger()
		ctxMenu.Delete()

		wantNested := bridge.NormalizeLocationURL(filepath.Join(root, "alpha", "nested"))
		if !waitUntil(func() bool { return !w.activePane.searchActive && w.CurrentURL() == wantNested }, 3*time.Second) {
			t.Errorf("Open Containing Folder: active=%v url=%q, want %q", w.activePane.searchActive, w.CurrentURL(), wantNested)
		}

		// Navigate back to root, search for folder "beta", activate it -> navigates into beta/.
		w.Navigate(root)
		if !waitUntil(func() bool { return w.CurrentURL() == bridge.NormalizeLocationURL(root) }, 3*time.Second) {
			t.Fatalf("Navigate(root) failed")
		}
		w.runAction("search")
		w.activePane.searchInput.SetText("beta")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1 }, 3*time.Second) {
			t.Fatalf("search for beta failed (rows=%d)", w.activePane.searchView.RowCount())
		}
		w.activePane.searchView.FocusFirstItem()
		qutetest.Key(w.activePane.searchView.Widget(), qtcore.Key_Return, 0)
		wantBeta := bridge.NormalizeLocationURL(filepath.Join(root, "beta"))
		if !waitUntil(func() bool { return !w.activePane.searchActive && w.CurrentURL() == wantBeta }, 3*time.Second) {
			t.Errorf("activating folder in search results: active=%v url=%q, want %q", w.activePane.searchActive, w.CurrentURL(), wantBeta)
		}
	})
}

func TestSearchPasteSelectionPreservationAndNewFilePrompt(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	alphaURL := bridge.NormalizeLocationURL(filepath.Join(root, "alpha"))
	nestedDir := filepath.Join(root, "alpha", "nested")
	nestedURL := bridge.NormalizeLocationURL(nestedDir)
	readmeURL := bridge.NormalizeLocationURL(filepath.Join(root, "readme.md"))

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

		// Search for "deep.txt" (inside alpha/nested) and verify targetDirURL + Paste() in search mode.
		w.runAction("search")
		w.activePane.searchInput.SetText("deep.txt")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1 }, 3*time.Second) {
			t.Fatalf("search for deep.txt failed (rows=%d)", w.activePane.searchView.RowCount())
		}
		// With no selection in search results, targetDirURL falls back to loadedURL.
		w.activePane.searchView.Widget().ClearSelection()
		if got := w.activePane.targetDirURL(); got != bridge.NormalizeLocationURL(root) {
			t.Errorf("targetDirURL(search, no sel) = %q, want %q", got, bridge.NormalizeLocationURL(root))
		}

		// With deep.txt selected, targetDirURL resolves to alpha/nested and SelectedURLs returns deep.txt.
		w.activePane.searchView.FocusFirstItem()
		qutetest.Wait(20)
		if got := w.activePane.targetDirURL(); got != nestedURL {
			t.Errorf("targetDirURL(search, file) = %q, want %q", got, nestedURL)
		}
		if urls := w.activePane.searchView.SelectedURLs(); len(urls) != 1 || !strings.HasSuffix(urls[0], "/deep.txt") {
			t.Errorf("searchView.SelectedURLs() = %v, want [deep.txt]", urls)
		}

		// Copy readme.md and invoke w.Paste() while searchActive -> pastes into alpha/nested.
		ops.CopyToClipboard([]string{readmeURL}, false)
		w.Paste()
		pastedPath := filepath.Join(nestedDir, "readme.md")
		if !waitUntil(func() bool {
			_, err := os.Stat(pastedPath)
			return err == nil
		}, 5*time.Second) {
			t.Fatalf("Paste() in search mode did not copy readme.md into %s", nestedDir)
		}

		// Verify searchView.SetResults preserves selected and current URL across streaming updates,
		// and ClearIconCache / ApplyViewPrefs refresh populated rows cleanly.
		r1 := search.Result{Name: "alpha", URL: alphaURL, IsDir: true}
		r2 := search.Result{Name: "readme.md", URL: readmeURL, IsDir: false, Size: 12}
		w.activePane.searchView.SetResults([]search.Result{r1, r2})
		w.activePane.searchView.FocusFirstItem()
		// Active target dir for a selected directory search result is that directory itself.
		if got := w.activePane.targetDirURL(); got != alphaURL {
			t.Errorf("targetDirURL(search, dir) = %q, want %q", got, alphaURL)
		}
		// Reorder results so "alpha" moves to row 1; selection must follow "alpha".
		w.activePane.searchView.SetResults([]search.Result{r2, r1})
		if sel := w.activePane.searchView.SelectedResults(); len(sel) != 1 || sel[0].URL != alphaURL {
			t.Errorf("SetResults did not preserve selection across reorder: %+v", sel)
		}
		w.activePane.searchView.ClearIconCache()
		updatedPrefs := w.cfg.View
		updatedPrefs.SizeFormat = config.SizeFormatBytes
		w.activePane.searchView.ApplyViewPrefs(updatedPrefs)

		// Close search and test promptNewFile modal flow.
		w.activePane.closeSearch()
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
				t.Errorf("New Empty File dialog missing input or OK button")
				return
			}
			ed.SetText("created_empty.txt")
			qutetest.Click(okBtn)
		})
		w.promptNewFile()
		createdPath := filepath.Join(root, "created_empty.txt")
		if !waitUntil(func() bool {
			_, err := os.Stat(createdPath)
			return err == nil
		}, 5*time.Second) {
			t.Errorf("promptNewFile did not create %s", createdPath)
		}
	})
}
