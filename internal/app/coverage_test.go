package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/desktop"
	"github.com/nomad-software/scout/internal/search"
)

type searchPaintSpy struct {
	qtcore.QObjectBase
	rects []qtcore.QRect
}

func (s *searchPaintSpy) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	if ev.Type() == qtcore.QEventPaint {
		if pe := qtgui.QPaintEventFromPtr(ev.Ptr(), qtcore.Borrowed); pe != nil {
			s.rects = append(s.rects, pe.Rect())
		}
	}
	return false
}

func TestSearchViewScrollRepaintAndModelEdgeCases(t *testing.T) {
	root := t.TempDir()
	for i := 1; i <= 50; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("match_%03d.txt", i)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.QMainWindow().Resize(800, 380)
		w.Show()

		sv := w.activePane.searchView
		// Edge cases on empty search view.
		sv.FocusFirstItem()
		sv.activateIndex(nil)
		if _, ok := sv.resultAt(-1); ok {
			t.Errorf("resultAt(-1) = ok, want false")
		}

		// Populate 50 results and verify valid-parent RowCount/ColumnCount return 0.
		results := make([]search.Result, 50)
		for i := range results {
			name := fmt.Sprintf("match_%03d.txt", i+1)
			results[i] = search.Result{
				Name: name,
				URL:  bridge.NormalizeLocationURL(filepath.Join(root, name)),
				Size: uint64(i + 1),
			}
		}
		sv.SetResults(results)
		w.activePane.searchActive = true
		w.activePane.stack.SetCurrentWidget(sv.Widget())
		qutetest.Wait(30)

		idx0 := sv.model.Index(0, 0)
		if got := sv.model.RowCount(idx0); got != 0 {
			t.Errorf("RowCount(valid parent) = %d, want 0", got)
		}
		if got := sv.model.ColumnCount(idx0); got != 0 {
			t.Errorf("ColumnCount(valid parent) = %d, want 0", got)
		}
		idx0.Delete()

		// Trigger themeChangeFilter palette/theme change branches.
		palEv := qtcore.NewQEvent(qtcore.QEventApplicationPaletteChange)
		qtcore.QCoreApplicationSendEvent(sv.Widget(), palEv)
		palEv.Delete()

		// Verify searchTreeView.ScrollContentsBy repaints the full viewport.
		vp := sv.Widget().Viewport()
		vbar := sv.Widget().VerticalScrollBar()
		if vbar.Maximum() <= 0 {
			t.Fatalf("expected scrollable search results, got max=%d", vbar.Maximum())
		}
		spy := &searchPaintSpy{}
		qtcore.NewQObjectWith(spy, vp)
		vp.InstallEventFilter(spy)

		for _, target := range []int{2, vbar.Maximum(), 0} {
			spy.rects = nil
			vbar.SetValue(target)
			qutetest.Wait(20)
			want := vp.Rect()
			full := false
			for _, r := range spy.rects {
				if r == want {
					full = true
					break
				}
			}
			if !full {
				t.Errorf("search scroll to %d painted partial rects %+v, want full %+v", target, spy.rects, want)
			}
		}

		// Exercise fallback branch when viewport updates are already disabled.
		vp.SetUpdatesEnabled(false)
		vbar.SetValue(3)
		vp.SetUpdatesEnabled(true)

		// Exercise focusActiveView, selectedURLs, selectedItems, and Refresh while searchActive.
		sv.FocusFirstItem()
		w.focusActiveView()
		if urls := w.activePane.selectedURLs(); len(urls) != 1 {
			t.Errorf("selectedURLs in search mode = %v, want 1 item", urls)
		}
		if items := w.activePane.selectedItems(); len(items) != 1 {
			t.Errorf("selectedItems in search mode = %d, want 1", len(items))
		}
		w.Refresh()
		w.activePane.closeSearch()
	})
}

func TestSplitAndPaneEdgeCases(t *testing.T) {
	root := makeFixtureDir(t)
	oneItemDir := filepath.Join(root, "single_item")
	if err := os.MkdirAll(oneItemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oneItemDir, "only.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   oneItemDir,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		// Singular "1 item" status bar text.
		if !waitUntil(func() bool { return w.Tree().RowCount() == 1 }, 5*time.Second) {
			t.Fatalf("expected 1 row in single_item, got %d", w.Tree().RowCount())
		}
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "1 item" {
			t.Errorf("single-item statusLeft = %q, want %q", got, "1 item")
		}

		// Idempotent SetSplit / no-op SwitchPane / setActivePane(nil) guards.
		w.SwitchPane()
		w.SetSplit(false)
		w.setActivePane(nil)

		// GoUp at filesystem root returns false.
		w.Navigate("/")
		if w.GoUp() {
			t.Errorf("GoUp() at / should return false")
		}

		// Non-local location falls back to in-view filtering instead of recursive search.
		w.Navigate(root)
		w.activePane.loadedURL = "trash:/"
		w.activePane.toggleSearch()
		w.activePane.searchInput.SetText("abc")
		if w.activePane.searchActive {
			t.Errorf("non-local location should use filter fallback, not recursive search")
		}
		w.activePane.closeSearch()
		w.activePane.loadLocation(bridge.NormalizeLocationURL(root))

		// Open split view, start search in right pane, switch to left and back to right
		// to cover syncActivePaneUI searchActive branch and inactive-pane handleRedirect.
		w.SetSplit(true)
		w.SetSplit(true) // idempotent
		w.rightPane.toggleSearch()
		w.rightPane.searchInput.SetText("readme")
		if !waitUntil(func() bool { return w.rightPane.searchActive && w.rightPane.searchProg.Done }, 3*time.Second) {
			t.Fatalf("right pane search did not finish")
		}
		w.SwitchPane() // -> leftPane
		if w.activePane != w.leftPane {
			t.Fatalf("expected leftPane active")
		}
		// Redirect on inactive rightPane must NOT change active window title.
		origTitle := w.QMainWindow().WindowTitle()
		w.rightPane.loadedURL = "mtp:udi=/org/kde/solid/udev/sys/devices/usb1/1-1"
		w.rightPane.handleRedirect(w.rightPane.loadedURL, "mtp:/Phone/")
		if w.QMainWindow().WindowTitle() != origTitle {
			t.Errorf("inactive pane redirect changed window title to %q, want %q", w.QMainWindow().WindowTitle(), origTitle)
		}

		// Switch back to rightPane while its searchActive == true -> syncActivePaneUI updates search status.
		w.SwitchPane()
		if !strings.Contains(w.statusLeft.Text(), "match") {
			t.Errorf("statusLeft after switching to searching rightPane = %q, want match summary", w.statusLeft.Text())
		}

		// Same-URL navigate while search bar is visible (empty query) closes the search bar.
		w.rightPane.closeSearch()
		w.rightPane.loadLocation(bridge.NormalizeLocationURL(root))
		w.rightPane.toggleSearch()
		w.rightPane.navigate(root)
		if w.rightPane.searchBar.IsVisible() {
			t.Errorf("navigating to current URL should close empty visible search bar")
		}
	})
}

func TestModalsSettingsCustomActionNewFolderAndTrash(t *testing.T) {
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
			t.Fatalf("expected 3 rows, got %d", w.Tree().RowCount())
		}

		// 1. showSettings via runAction("settings") opens and closes cleanly.
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			if dlg := qtwidgets.QDialogCast(m.AsQObject()); dlg != nil {
				dlg.Reject()
			}
		})
		w.runAction("settings")

		// 2. promptNewFolder cancel + create via runAction("new").
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			if dlg := qtwidgets.QDialogCast(m.AsQObject()); dlg != nil {
				dlg.Reject()
			}
		})
		w.runAction("new")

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
			ed.SetText("created_dir")
			qutetest.Click(okBtn)
		})
		w.runAction("new")
		createdDir := filepath.Join(root, "created_dir")
		if !waitUntil(func() bool {
			info, err := os.Stat(createdDir)
			return err == nil && info.IsDir()
		}, 5*time.Second) {
			t.Fatalf("promptNewFolder did not create %s", createdDir)
		}

		// 3. promptCustomAction (Add & Edit) via Settings -> Actions tab.
		s := w.newSettingsDialog()
		defer s.dlg.Delete()
		var addBtn, editBtn *qtwidgets.QPushButton
		var findActBtns func(o *qtcore.QObject)
		findActBtns = func(o *qtcore.QObject) {
			if pb := qtwidgets.QPushButtonCast(o); pb != nil {
				switch pb.ObjectName() {
				case "settingsActionAdd":
					addBtn = pb
				case "settingsActionEdit":
					editBtn = pb
				}
			}
			for _, c := range o.Children() {
				findActBtns(c)
			}
		}
		findActBtns(s.tabs.Widget(3).AsQObject())
		if addBtn == nil || editBtn == nil {
			t.Fatalf("missing Actions tab Add/Edit buttons")
		}

		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			var nameEd, cmdEd *qtwidgets.QLineEdit
			var targetBox *qtwidgets.QComboBox
			var okBtn *qtwidgets.QPushButton
			var visit func(o *qtcore.QObject)
			visit = func(o *qtcore.QObject) {
				if le := qtwidgets.QLineEditCast(o); le != nil {
					switch le.ObjectName() {
					case "customActionName":
						nameEd = le
					case "customActionCommand":
						cmdEd = le
					}
				}
				if cb := qtwidgets.QComboBoxCast(o); cb != nil && cb.ObjectName() == "customActionTarget" {
					targetBox = cb
				}
				if box := qtwidgets.QDialogButtonBoxCast(o); box != nil {
					okBtn = box.Button(qtwidgets.QDialogButtonBoxOk)
				}
				for _, c := range o.Children() {
					visit(c)
				}
			}
			visit(m.AsQObject())
			nameEd.SetText("Echo Test")
			cmdEd.SetText("echo %f")
			targetBox.SetCurrentIndex(1) // Files only
			qutetest.Click(okBtn)
		})
		qutetest.Click(addBtn)
		if got := len(s.customActions); got != 2 || s.customActions[1].Name != "Echo Test" || s.customActions[1].Target != config.CustomActionFiles {
			t.Fatalf("added custom action = %+v", s.customActions)
		}

		// Edit the newly added action and cancel.
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			if dlg := qtwidgets.QDialogCast(m.AsQObject()); dlg != nil {
				dlg.Reject()
			}
		})
		qutetest.Click(editBtn)

		// 4. Exercise Actions tab Move Up, Move Down, Remove buttons and custom action '&' escaping.
		var upActBtn, downActBtn, removeActBtn *qtwidgets.QPushButton
		var findMoreActBtns func(o *qtcore.QObject)
		findMoreActBtns = func(o *qtcore.QObject) {
			if pb := qtwidgets.QPushButtonCast(o); pb != nil {
				switch pb.ObjectName() {
				case "settingsActionUp":
					upActBtn = pb
				case "settingsActionDown":
					downActBtn = pb
				case "settingsActionRemove":
					removeActBtn = pb
				}
			}
			for _, c := range o.Children() {
				findMoreActBtns(c)
			}
		}
		findMoreActBtns(s.tabs.Widget(3).AsQObject())
		s.actionsTable.SelectRow(1)
		qutetest.Wait(20)
		qutetest.Click(upActBtn)
		if s.customActions[0].Name != "Echo Test" {
			t.Errorf("after Move Up, action 0 = %q, want Echo Test", s.customActions[0].Name)
		}
		qutetest.Click(downActBtn)
		if s.customActions[1].Name != "Echo Test" {
			t.Errorf("after Move Down, action 1 = %q, want Echo Test", s.customActions[1].Name)
		}
		qutetest.Click(removeActBtn)
		if len(s.customActions) != 1 {
			t.Errorf("after Remove, customActions len = %d, want 1", len(s.customActions))
		}

		// Custom action with '&' in name must escape to '&&' in context menus.
		w.cfg.CustomActions = append(w.cfg.CustomActions, config.CustomAction{
			Name:    "Archive & Upload",
			Command: "true",
			Target:  config.CustomActionAll,
		})
		ctxMenu := w.buildContextMenu(w.activePane, nil)
		foundEscaped := false
		for _, a := range ctxMenu.Actions() {
			if a.Text() == "Archive && Upload" {
				foundEscaped = true
				break
			}
		}
		ctxMenu.Delete()
		if !foundEscaped {
			t.Errorf("custom action '&' was not escaped as '&&' in context menu")
		}

		// 5. Exercise promptNewFile (cancel + create) and BatchRename dialog error/status states.
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			if dlg := qtwidgets.QDialogCast(m.AsQObject()); dlg != nil {
				dlg.Reject()
			}
		})
		w.promptNewFile()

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
			ed.SetText("created_empty.txt")
			qutetest.Click(okBtn)
		})
		w.promptNewFile()
		createdFile := filepath.Join(root, "created_empty.txt")
		if !waitUntil(func() bool {
			_, err := os.Stat(createdFile)
			return err == nil
		}, 5*time.Second) {
			t.Fatalf("promptNewFile did not create %s", createdFile)
		}

		// showBatchRename with <2 items returns false.
		if w.showBatchRename(nil) {
			t.Errorf("showBatchRename(nil) = true, want false")
		}

		// Exercise batchRenameDialog status labels (no match, 1 invalid, multiple invalid, 1 conflict, dark palette).
		f1 := kiocore.NewKFileItemWithUrl(bridge.NormalizeLocationURL(createdFile))
		f2 := kiocore.NewKFileItemWithUrl(bridge.NormalizeLocationURL(filepath.Join(root, "readme.md")))
		defer f1.Delete()
		defer f2.Delete()
		applyTheme(config.ThemeDark)
		br := w.newBatchRenameDialog([]*kiocore.KFileItem{nil, f1, f2})
		br.searchEdit.SetText("zzzz_no_match")
		if br.statusLabel.Text() != "No matching items." {
			t.Errorf("batchRename no-match status = %q", br.statusLabel.Text())
		}
		// 1 invalid name (contains '/').
		br.searchEdit.SetText("^readme\\.md$")
		br.replaceEdit.SetText("bad/name")
		if !strings.Contains(br.statusLabel.Text(), "1 invalid name") {
			t.Errorf("batchRename 1-invalid status = %q", br.statusLabel.Text())
		}
		// Toggle Match case and Replace all checkboxes.
		br.caseCheck.SetChecked(false)
		br.allCheck.SetChecked(false)
		br.cleanup()
		br.dlg.Delete()
		applyTheme(config.ThemeSystem)

		// 6. Exercise small helper edge cases in app package.
		if themeIndex("nonexistent") != 0 {
			t.Errorf("themeIndex(unknown) = %d, want 0", themeIndex("nonexistent"))
		}
		if hasParentURL("://bad\x7f") {
			t.Errorf("hasParentURL(bad) = true, want false")
		}
		if isSameSchemeOpaqueRedirect("://bad\x7f", "mtp:/dev") {
			t.Errorf("isSameSchemeOpaqueRedirect(bad) = true, want false")
		}
		if got := windowTitle(""); got != desktop.DisplayName {
			t.Errorf("windowTitle('') = %q, want %q", got, desktop.DisplayName)
		}
		if c, op := iconColour(qtgui.QIconSelected); c == "" || op < 0 {
			t.Errorf("iconColour(Selected) = (%q, %v)", c, op)
		}
		if c, op := iconColour(qtgui.QIconDisabled); c == "" || op < 0 {
			t.Errorf("iconColour(Disabled) = (%q, %v)", c, op)
		}
		// choice.value() out of range returns "".
		emptyChoice := choice{box: qtwidgets.NewQComboBox(nil), values: []string{"a"}}
		if got := emptyChoice.value(); got != "" {
			t.Errorf("emptyChoice.value() = %q, want empty", got)
		}
		emptyChoice.box.Delete()

		// searchResultsView helper edge cases (empty FocusFirstItem, statusSummary variants, alignments, zero ModTime).
		sv := w.activePane.searchView
		sv.SetResults(nil)
		sv.FocusFirstItem()
		if len(sv.SelectedURLs()) != 0 || len(sv.SelectedKFileItems()) != 0 {
			t.Errorf("empty searchView should have 0 selected URLs/items")
		}
		if got := sv.statusSummary(search.Progress{Done: false, TotalHits: 0}, config.SizeFormatIEC); got != "Searching…" {
			t.Errorf("statusSummary(searching 0) = %q", got)
		}
		if got := sv.statusSummary(search.Progress{Done: false, TotalHits: 3}, config.SizeFormatIEC); got != "Searching… (3 matches)" {
			t.Errorf("statusSummary(searching 3) = %q", got)
		}
		if got := sv.statusSummary(search.Progress{Done: true, TotalHits: 50, Truncated: true, Results: make([]search.Result, 10)}, config.SizeFormatIEC); got != "50+ matches (showing top 10)" {
			t.Errorf("statusSummary(truncated) = %q", got)
		}
		if got := sv.statusSummary(search.Progress{Done: true, Results: make([]search.Result, 1)}, config.SizeFormatIEC); got != "1 match" {
			t.Errorf("statusSummary(1 match) = %q", got)
		}
		sv.ApplyViewPrefs(config.ViewSettings{
			SizeFormat:       config.SizeFormatIEC,
			DateFormat:       "",
			ColumnAlignments: map[string]string{"size": config.AlignLeft, "modified": config.AlignRight},
		})
		sv.SetResults([]search.Result{
			{Name: "zero_time_dir", RelDir: "", URL: bridge.NormalizeLocationURL(createdDir), IsDir: true},
		})
		zeroModIdx := sv.model.Index(0, searchColModified)
		if v := sv.model.Data(zeroModIdx, int(qtcore.DisplayRole)); v.IsValid() {
			t.Errorf("zero ModTime DisplayRole should be invalid")
		}
		if v := sv.model.Data(zeroModIdx, int(qtcore.ToolTipRole)); v.IsValid() {
			t.Errorf("search Data ToolTipRole should be invalid")
		}
		zeroModIdx.Delete()
		sv.SetResults(nil)

		// RenameSelected in search mode with <=1 item returns false; trashURLs(nil) is a no-op.
		w.activePane.searchActive = true
		if w.RenameSelected() {
			t.Errorf("RenameSelected in searchActive with 0 items = true, want false")
		}
		w.activePane.searchActive = false
		w.trashURLs(nil)

		// 7. Exercise showContextMenu and showSearchContextMenu (closed immediately via WhenPopup),
		//    plus selection context menu actions (Cut, Copy, Paste Into Folder, Rename) and ShowProperties.
		w.activePane.fileTree.Widget().ClearSelection()
		qutetest.WhenPopup(t, func(m *qtwidgets.QWidget) {
			m.Close()
		})
		w.showContextMenu(w.activePane, w.QMainWindow().Geometry().Center(), f1)

		// showSearchContextMenu with nil clicked is a no-op; with a result opens & closes cleanly.
		w.showSearchContextMenu(w.activePane, qtcore.QPoint{}, nil)
		qutetest.WhenPopup(t, func(m *qtwidgets.QWidget) {
			m.Close()
		})
		res1 := search.Result{Name: "created_empty.txt", URL: bridge.NormalizeLocationURL(createdFile)}
		w.showSearchContextMenu(w.activePane, w.QMainWindow().Geometry().Center(), &res1)

		// Selection context menu Cut/Copy actions populate clipboard.
		selMenu := w.buildContextMenu(w.activePane, []*kiocore.KFileItem{f1})
		for _, a := range selMenu.Actions() {
			if a.Text() == "Copy" {
				a.Trigger()
			} else if a.Text() == "Cut" {
				a.Trigger()
			}
		}
		selMenu.Delete()

		// handleDrop with nil dropEvent and nil dropWidget safely falls back to w.win.Ptr() and no-ops.
		w.handleDrop(bridge.NormalizeLocationURL(root), nil, nil)

		// handleRedirect edge cases (empty, excluded, mismatched oldURL, opaque device redirect, history collapse).
		p := w.activePane
		origLoaded := p.loadedURL
		p.handleRedirect("", "")
		p.handleRedirect("", "recentlyused:/")
		p.handleRedirect("file:///definitely-not-current", "file:///tmp")
		p.loadedURL = "mtp:udi=/org/kde/solid/test"
		p.placesURL = p.loadedURL
		p.history = []string{"mtp:/Device", p.loadedURL}
		p.histIndex = 1
		p.handleRedirect("mtp:udi=/org/kde/solid/test", "mtp:/Device")
		if p.loadedURL != "mtp:/Device" || p.placesURL != "mtp:udi=/org/kde/solid/test" {
			t.Errorf("opaque redirect state = (loaded=%q places=%q)", p.loadedURL, p.placesURL)
		}
		p.loadLocation(origLoaded)

		// iconForResult caching and fallback for unknown file extension + nil mimeDB guard.
		ic1 := sv.model.iconForResult(search.Result{Name: "plain.txt"})
		ic2 := sv.model.iconForResult(search.Result{Name: "another.txt"})
		if ic1 == nil || ic2 == nil || ic1.Ptr() != ic2.Ptr() {
			t.Errorf("expected cached icon reuse for same mime type")
		}
		_ = sv.model.iconForResult(search.Result{Name: "unknown.zzznosuchext999"})
		_ = sv.model.iconForResult(search.Result{Name: "unknown2.zzznosuchext999"})
		savedMime := sv.model.mimeDB
		sv.model.mimeDB = nil
		if got := sv.model.iconForResult(search.Result{Name: "file.txt"}); got != nil {
			t.Errorf("iconForResult with nil mimeDB = %v, want nil", got)
		}
		sv.model.mimeDB = savedMime

		// Exercise searchResultsView right-click handler and Escape key.
		sv.SetResults([]search.Result{res1})
		ctxCalled := 0
		var ctxClicked *search.Result
		origCtx := sv.onContextMenu
		sv.onContextMenu = func(_ qtcore.QPoint, clicked *search.Result) {
			ctxCalled++
			ctxClicked = clicked
		}
		idx0 := sv.model.Index(0, 0)
		sv.view.EmitCustomContextMenuRequested(sv.view.VisualRect(idx0).Center())
		if ctxCalled != 1 || ctxClicked == nil || ctxClicked.Name != res1.Name {
			t.Errorf("searchView row context menu = (called=%d clicked=%+v)", ctxCalled, ctxClicked)
		}
		sv.view.EmitCustomContextMenuRequested(qtcore.QPoint{X: 10, Y: sv.view.Viewport().Height() - 5})
		if ctxCalled != 2 || ctxClicked != nil {
			t.Errorf("searchView empty context menu = (called=%d clicked=%+v)", ctxCalled, ctxClicked)
		}
		idx0.Delete()
		sv.onContextMenu = origCtx
		sv.SetResults(nil)

		// Exercise ShowProperties (non-modal KPropertiesDialog) and close the opened dialog cleanly.
		w.ShowProperties()
		qutetest.Wait(40)
		for _, top := range qtwidgets.QApplicationTopLevelWidgets() {
			if dlg := qtwidgets.QDialogCast(top); dlg != nil && dlg.Alive() && dlg.Ptr() != s.dlg.Ptr() {
				dlg.Close()
			}
		}
		qutetest.Wait(40)
	})
}
