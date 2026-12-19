package tree

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nomad-software/gokio"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
)

var attachOnce sync.Once

func attachKIO() {
	attachOnce.Do(func() {
		qtcore.QCoreApplicationSetQuitLockEnabled(false)
		gokio.Attach()
	})
}

func TestMain(m *testing.M) {
	qutetest.TestMain(m)
}

func TestRenameSelectionLen(t *testing.T) {
	tests := []struct {
		name  string
		isDir bool
		want  int
	}{
		{"readme.md", false, 6},
		{"archive.tar.gz", false, 11},
		{".bashrc", false, 7},
		{"Makefile", false, 8},
		{"my.folder", true, 9},
		// UTF-8 multibyte characters must be counted in UTF-16 code units for Qt QLineEdit.
		{"café.txt", false, 4},
		{"日本語.txt", false, 3},
		// Non-BMP emoji is 2 UTF-16 code units (surrogate pair).
		{"🚀.png", false, 2},
	}
	for _, tc := range tests {
		if got := renameSelectionLen(tc.name, tc.isDir); got != tc.want {
			t.Errorf("renameSelectionLen(%q, dir=%v) = %d, want %d", tc.name, tc.isDir, got, tc.want)
		}
	}
}

func TestAlignmentAndColumnHelpers(t *testing.T) {
	def := cloneAlignments(nil)
	if def["size"] != config.AlignRight || def["modified"] != config.AlignLeft || def["permissions"] != config.AlignLeft {
		t.Errorf("default cloneAlignments = %+v", def)
	}
	custom := cloneAlignments(map[string]string{"size": config.AlignLeft, "modified": "invalid", "permissions": config.AlignRight})
	if custom["size"] != config.AlignLeft || custom["modified"] != config.AlignLeft || custom["permissions"] != config.AlignRight {
		t.Errorf("custom cloneAlignments = %+v", custom)
	}
	if !alignmentsEqual(def, nil) {
		t.Errorf("expected def equal to nil defaults")
	}
	if alignmentsEqual(def, custom) {
		t.Errorf("expected def != custom")
	}
	if isPaddedColumn(int(kiowidgets.KDirModelName)) {
		t.Errorf("Name column should not be padded")
	}
	for _, col := range []kiowidgets.KDirModelModelColumns{kiowidgets.KDirModelSize, kiowidgets.KDirModelModifiedTime, kiowidgets.KDirModelPermissions} {
		if !isPaddedColumn(int(col)) {
			t.Errorf("column %d should be padded", col)
		}
	}
}

func TestIsSelfOrDescendantDrop(t *testing.T) {
	qutetest.Run(t, func() {
		makeMime := func(raw string) *qtcore.QMimeData {
			md := qtcore.NewQMimeData()
			u := qtcore.NewQUrlWithUrl(raw)
			md.SetUrls([]*qtcore.QUrl{u})
			u.Delete()
			return md
		}

		md := makeMime("file:///tmp/alpha")
		defer md.Delete()

		if !isSelfOrDescendantDrop(md, "file:///tmp/alpha") {
			t.Errorf("expected self-drop to be rejected")
		}
		if !isSelfOrDescendantDrop(md, "file:///tmp/alpha/nested/deep") {
			t.Errorf("expected descendant drop to be rejected")
		}
		if isSelfOrDescendantDrop(md, "file:///tmp/alphabet") {
			t.Errorf("sibling with shared prefix must NOT be treated as descendant")
		}
		if isSelfOrDescendantDrop(md, "file:///tmp/beta") {
			t.Errorf("unrelated folder must NOT be rejected")
		}
	})
}

func TestFileTreeOpenFilterAndSelection(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".secret"), []byte("hidden"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(700, 400)
		lay := qtwidgets.NewQVBoxLayout(win)
		ft := New(win, config.Default().View)
		lay.AddWidget(ft.Widget())
		win.Show()

		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 2 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 2 {
			t.Fatalf("RowCount = %d, want 2", ft.RowCount())
		}
		if ft.TargetDirURL() != rootURL {
			t.Errorf("TargetDirURL with no selection = %q, want %q", ft.TargetDirURL(), rootURL)
		}

		// FocusFirstItem selects the first row ("sub/" since folders come first).
		ft.FocusFirstItem()
		qutetest.Wait(20)
		wantSubURL := bridge.NormalizeLocationURL(filepath.Join(root, "sub"))
		if got := ft.TargetDirURL(); got != wantSubURL {
			t.Errorf("TargetDirURL with folder selected = %q, want %q", got, wantSubURL)
		}

		// SetFilter narrows rows; clearing restores them.
		ft.SetFilter("a.txt")
		qutetest.Wait(20)
		if ft.RowCount() != 1 {
			t.Errorf("filtered RowCount = %d, want 1", ft.RowCount())
		}
		ft.SetFilter("")
		qutetest.Wait(20)
		if ft.RowCount() != 2 {
			t.Errorf("unfiltered RowCount = %d, want 2", ft.RowCount())
		}

		// SetShowHidden(true) reveals .secret.
		ft.SetShowHidden(true)
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 3 {
			qutetest.Wait(20)
		}
		if !ft.ShowHidden() || ft.RowCount() != 3 {
			t.Errorf("after SetShowHidden(true): show=%v rows=%d, want true & 3", ft.ShowHidden(), ft.RowCount())
		}
	})
}

func TestFileTreePrefsRenameActivationAndResize(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "doc.txt"), []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootURL := bridge.NormalizeLocationURL(root)
	subURL := bridge.NormalizeLocationURL(filepath.Join(root, "sub"))
	docURL := bridge.NormalizeLocationURL(filepath.Join(root, "doc.txt"))

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(720, 420)
		lay := qtwidgets.NewQVBoxLayout(win)

		prefs := config.Default().View
		ft := New(win, prefs)
		lay.AddWidget(ft.Widget())
		win.Show()
		win.ActivateWindow()

		var navigated string
		var openedURL string
		var renamedTo string
		escaped := 0
		prefsChanged := 0
		var lastStatus Status

		ft.OnNavigateDir(func(u string) { navigated = u })
		ft.OnOpenFile(func(it *kiocore.KFileItem) { openedURL = it.Url() })
		ft.OnRename(func(_ *kiocore.KFileItem, newName string) { renamedTo = newName })
		ft.OnEscape(func() { escaped++ })
		ft.OnPrefsChange(func() { prefsChanged++ })
		ft.OnStatus(func(st Status) { lastStatus = st })

		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 2 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 2 {
			t.Fatalf("RowCount = %d, want 2", ft.RowCount())
		}

		if lastStatus.TotalItems != 2 {
			t.Errorf("Status.TotalItems = %d, want 2", lastStatus.TotalItems)
		}
		if ft.TrailingWidth() != config.DefaultTrailingWidth {
			t.Errorf("TrailingWidth = %d, want %d", ft.TrailingWidth(), config.DefaultTrailingWidth)
		}

		// Select row 0 ("sub") -> SelectedURLs & Enter activates directory.
		ft.FocusFirstItem()
		qutetest.Wait(20)
		if urls := ft.SelectedURLs(); len(urls) != 1 || urls[0] != subURL {
			t.Errorf("SelectedURLs = %v, want [%s]", urls, subURL)
		}

		// Modified Return (Ctrl+Return) must NOT activate the directory.
		qutetest.Key(ft.Widget(), qtcore.Key_Return, qtcore.ControlModifier)
		if navigated != "" {
			t.Errorf("Ctrl+Return unexpectedly navigated to %q", navigated)
		}

		// Unmodified Return navigates into the selected folder.
		qutetest.Key(ft.Widget(), qtcore.Key_Return, qtcore.NoModifier)
		if navigated != subURL {
			t.Errorf("Return navigated to %q, want %q", navigated, subURL)
		}

		// Escape invokes OnEscape callback.
		qutetest.Key(ft.Widget(), qtcore.Key_Escape, qtcore.NoModifier)
		if escaped != 1 {
			t.Errorf("escaped = %d, want 1", escaped)
		}

		// Select row 1 ("doc.txt") -> Enter opens file, StartRename & SetData validate names.
		docIdx := ft.display.Index(1, 0, qtcore.NewQModelIndex())
		ft.Widget().SelectionModel().SetCurrentIndex(docIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		qutetest.Key(ft.Widget(), qtcore.Key_Return, qtcore.NoModifier)
		if openedURL != docURL {
			t.Errorf("Return on file opened %q, want %q", openedURL, docURL)
		}

		if !ft.StartRename() {
			t.Errorf("StartRename() = false on single selected row")
		}
		// Reject invalid names (empty, same name, '.', '..', slash, NUL).
		for _, bad := range []string{"", "   ", "doc.txt", ".", "..", "a/b", "bad\x00name"} {
			v := qtcore.NewQVariantOf(bad)
			ok := ft.display.SetData(docIdx, v, int(qtcore.EditRole))
			v.Delete()
			if ok {
				t.Errorf("SetData(%q) = true, want false", bad)
			}
		}
		// Accept valid rename and forward to OnRename.
		vGood := qtcore.NewQVariantOf("renamed.txt")
		ok := ft.display.SetData(docIdx, vGood, int(qtcore.EditRole))
		vGood.Delete()
		if !ok || renamedTo != "renamed.txt" {
			t.Errorf("SetData(valid) = (%v, %q), want (true, renamed.txt)", ok, renamedTo)
		}

		// ApplyViewPrefs & CapturePrefs round-trip columns, alignments, sort, hidden, folder sizes.
		updated := config.Default().View
		updated.Columns = []string{"name", "size", "modified", "permissions"}
		updated.ColumnAlignments["permissions"] = config.AlignRight
		updated.SortColumn = "size"
		updated.SortOrder = "desc"
		updated.ShowFolderSizes = true
		updated.SizeFormat = config.SizeFormatSI
		ft.ApplyViewPrefs(updated)
		qutetest.Wait(20)

		var captured config.ViewSettings
		ft.CapturePrefs(&captured)
		if captured.SortColumn != "size" || captured.SortOrder != "desc" || !captured.ShowFolderSizes || captured.SizeFormat != config.SizeFormatSI {
			t.Errorf("CapturePrefs mismatch: %+v", captured)
		}
		if captured.ColumnAlignment("permissions") != config.AlignRight {
			t.Errorf("captured permissions align = %q, want right", captured.ColumnAlignment("permissions"))
		}

		// Narrow window section resize must keep column widths >= 0 and >= minCur when possible.
		win.Resize(180, 300)
		qutetest.Wait(20)
		ft.Widget().SetColumnWidth(int(kiowidgets.KDirModelName), 500)
		qutetest.Wait(20)
		if w := ft.Widget().ColumnWidth(int(kiowidgets.KDirModelSize)); w < 0 {
			t.Errorf("negative size column width after narrow resize: %d", w)
		}
		if prefsChanged == 0 {
			t.Errorf("expected OnPrefsChange to fire on column resize")
		}

		// Reload works without crashing.
		ft.Reload()
		qutetest.Wait(20)

		// canAcceptDrop and dropTargetURL checks.
		if canAcceptDrop(nil) {
			t.Errorf("canAcceptDrop(nil) = true")
		}
		md := qtcore.NewQMimeData()
		defer md.Delete()
		u := qtcore.NewQUrlWithUrl(docURL)
		md.SetUrls([]*qtcore.QUrl{u})
		u.Delete()
		if !canAcceptDrop(md) {
			t.Errorf("canAcceptDrop(url mime) = false")
		}
		if got := ft.dropTargetURL(qtcore.QPoint{X: 10, Y: 390}); got != rootURL {
			t.Errorf("dropTargetURL(empty space) = %q, want %q", got, rootURL)
		}
	})
}

func TestFileTreeExpandArrowMoveDoesNotSelect(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 6; i++ {
		dir := filepath.Join(root, fmt.Sprintf("dir_%02d", i))
		nested := filepath.Join(dir, "nested_sub")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(nested, "deep.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rootURL := bridge.NormalizeLocationURL(root)
	dir1URL := bridge.NormalizeLocationURL(filepath.Join(root, "dir_01"))
	dir2URL := bridge.NormalizeLocationURL(filepath.Join(root, "dir_02"))

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(700, 420)
		lay := qtwidgets.NewQVBoxLayout(win)
		ft := New(win, config.Default().View)
		lay.AddWidget(ft.Widget())
		win.Show()

		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 6 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 6 {
			t.Fatalf("RowCount = %d, want 6", ft.RowCount())
		}

		view := ft.Widget()
		vp := view.Viewport()
		indent := view.Indentation()

		// 1. Fresh view (stale pressedPosition at 0,0): pressing row 5's expand
		// arrow and drifting the mouse off the arrow before release must expand
		// row 5 without selecting rows above it.
		idx5 := ft.display.Index(5, 0, qtcore.NewQModelIndex())
		rect5 := view.VisualRect(idx5)
		arrow5 := qtcore.QPoint{X: rect5.X - indent/2, Y: rect5.Y + rect5.Height/2}
		qutetest.Press(vp, qtcore.LeftButton, qtcore.NoModifier, arrow5)
		qutetest.Move(vp, qtcore.QPoint{X: arrow5.X + 25, Y: arrow5.Y})
		qutetest.Release(vp, qtcore.LeftButton, qtcore.NoModifier, qtcore.QPoint{X: arrow5.X + 25, Y: arrow5.Y})
		qutetest.Wait(50)

		if !view.IsExpanded(idx5) {
			t.Fatalf("expected dir_05 to be expanded")
		}
		if sel := ft.SelectedURLs(); len(sel) != 0 {
			t.Fatalf("expanding fresh dir_05 with pointer drift selected %v, want none", sel)
		}

		// Wait for dir_05's child ("nested_sub") to populate.
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.display.RowCount(idx5) == 0 {
			qutetest.Wait(20)
		}
		if ft.display.RowCount(idx5) == 0 {
			t.Fatalf("dir_05 children did not load")
		}

		// 2. Click row 1 first, then expand nested_sub inside dir_05 with pointer
		// drift: selection must remain solely on dir_01.
		idx1 := ft.display.Index(1, 0, qtcore.NewQModelIndex())
		rect1 := view.VisualRect(idx1)
		qutetest.ClickAt(vp, qtcore.LeftButton, qtcore.QPoint{X: rect1.X + 20, Y: rect1.Y + rect1.Height/2})
		qutetest.Wait(20)

		nestedIdx := ft.display.Index(0, 0, idx5)
		nestedRect := view.VisualRect(nestedIdx)
		nestedArrow := qtcore.QPoint{X: nestedRect.X - indent/2, Y: nestedRect.Y + nestedRect.Height/2}
		qutetest.Press(vp, qtcore.LeftButton, qtcore.NoModifier, nestedArrow)
		qutetest.Move(vp, qtcore.QPoint{X: nestedArrow.X + 25, Y: nestedArrow.Y})
		qutetest.Release(vp, qtcore.LeftButton, qtcore.NoModifier, qtcore.QPoint{X: nestedArrow.X + 25, Y: nestedArrow.Y})
		qutetest.Wait(50)

		if !view.IsExpanded(nestedIdx) {
			t.Fatalf("expected nested_sub to be expanded")
		}
		if sel := ft.SelectedURLs(); len(sel) != 1 || sel[0] != dir1URL {
			t.Fatalf("after nested expand with drift: selected = %v, want [%s]", sel, dir1URL)
		}

		// 3. Collapsing dir_05 via its arrow with pointer drift must preserve selection.
		rect5 = view.VisualRect(idx5)
		arrow5 = qtcore.QPoint{X: rect5.X - indent/2, Y: rect5.Y + rect5.Height/2}
		qutetest.Press(vp, qtcore.LeftButton, qtcore.NoModifier, arrow5)
		qutetest.Move(vp, qtcore.QPoint{X: arrow5.X + 25, Y: arrow5.Y})
		qutetest.Release(vp, qtcore.LeftButton, qtcore.NoModifier, qtcore.QPoint{X: arrow5.X + 25, Y: arrow5.Y})
		qutetest.Wait(50)

		if view.IsExpanded(idx5) {
			t.Fatalf("expected dir_05 to be collapsed")
		}
		if sel := ft.SelectedURLs(); len(sel) != 1 || sel[0] != dir1URL {
			t.Fatalf("after collapse with drift: selected = %v, want [%s]", sel, dir1URL)
		}

		// 4. Rapid double-click on expand arrow with drift on second press must not select rows.
		qutetest.ClickAt(vp, qtcore.LeftButton, arrow5)
		qutetest.Press(vp, qtcore.LeftButton, qtcore.NoModifier, arrow5)
		qutetest.Move(vp, qtcore.QPoint{X: arrow5.X + 25, Y: arrow5.Y})
		qutetest.Release(vp, qtcore.LeftButton, qtcore.NoModifier, qtcore.QPoint{X: arrow5.X + 25, Y: arrow5.Y})
		qutetest.Wait(50)

		if sel := ft.SelectedURLs(); len(sel) != 1 || sel[0] != dir1URL {
			t.Fatalf("after double-click on arrow with drift: selected = %v, want [%s]", sel, dir1URL)
		}

		// 5. Normal row clicking still works afterwards.
		idx2 := ft.display.Index(2, 0, qtcore.NewQModelIndex())
		rect2 := view.VisualRect(idx2)
		qutetest.ClickAt(vp, qtcore.LeftButton, qtcore.QPoint{X: rect2.X + 20, Y: rect2.Y + rect2.Height/2})
		qutetest.Wait(20)
		if sel := ft.SelectedURLs(); len(sel) != 1 || sel[0] != dir2URL {
			t.Fatalf("normal row click after arrow interaction: selected = %v, want [%s]", sel, dir2URL)
		}
	})
}
