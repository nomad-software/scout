package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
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
		findActBtns(s.tabs.Widget(2).AsQObject())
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
	})
}
