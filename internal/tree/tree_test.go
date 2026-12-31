package tree

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nomad-software/gokio"
	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/ops"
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
		{"..env", false, 5},
		{".config.json", false, 7},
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

		if lastStatus.TotalItems != 2 || lastStatus.SelectedName != "" {
			t.Errorf("initial Status = %+v, want TotalItems=2 SelectedName=\"\"", lastStatus)
		}
		if ft.TrailingWidth() != config.DefaultTrailingWidth {
			t.Errorf("TrailingWidth = %d, want %d", ft.TrailingWidth(), config.DefaultTrailingWidth)
		}

		// Select row 0 ("sub") -> SelectedURLs, Status.SelectedName, & Enter activates directory.
		ft.FocusFirstItem()
		qutetest.Wait(20)
		if urls := ft.SelectedURLs(); len(urls) != 1 || urls[0] != subURL {
			t.Errorf("SelectedURLs = %v, want [%s]", urls, subURL)
		}
		if lastStatus.SelectedCount != 1 || lastStatus.SelectedName != "sub" {
			t.Errorf("folder Status = %+v, want SelectedCount=1 SelectedName=\"sub\"", lastStatus)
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

		// Select row 1 ("doc.txt") -> Status.SelectedName, Enter opens file, StartRename & SetData validate names.
		docIdx := ft.display.Index(1, 0, qtcore.NewQModelIndex())
		ft.Widget().SelectionModel().SetCurrentIndex(docIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if lastStatus.SelectedCount != 1 || lastStatus.SelectedFiles != 1 || lastStatus.SelectedName != "doc.txt" {
			t.Errorf("file Status = %+v, want SelectedCount=1 SelectedFiles=1 SelectedName=\"doc.txt\"", lastStatus)
		}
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

func TestInlineRenameEnterDoesNotActivate(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "doc.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootURL := bridge.NormalizeLocationURL(root)
	subURL := bridge.NormalizeLocationURL(filepath.Join(root, "sub"))
	docURL := bridge.NormalizeLocationURL(filepath.Join(root, "doc.txt"))

	findEditor := func(ft *FileTree) *qtwidgets.QLineEdit {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			for _, child := range ft.Widget().Viewport().Children() {
				if le := qtwidgets.QLineEditCast(child); le != nil && le.IsVisible() {
					return le
				}
			}
			qutetest.Wait(10)
		}
		return nil
	}

	waitEditorClosed := func(ft *FileTree) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if ft.Widget().Protected().State() != qtwidgets.QAbstractItemViewEditingState {
				return
			}
			qutetest.Wait(10)
		}
	}

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(700, 400)
		lay := qtwidgets.NewQVBoxLayout(win)
		ft := New(win, config.Default().View)
		lay.AddWidget(ft.Widget())
		win.Show()
		win.ActivateWindow()

		var openedURL string
		var navigatedURL string
		var renamedTo string
		escaped := 0

		ft.OnOpenFile(func(it *kiocore.KFileItem) { openedURL = it.Url() })
		ft.OnNavigateDir(func(u string) { navigatedURL = u })
		ft.OnRename(func(_ *kiocore.KFileItem, newName string) { renamedTo = newName })
		ft.OnEscape(func() { escaped++ })

		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 2 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 2 {
			t.Fatalf("RowCount = %d, want 2", ft.RowCount())
		}

		subIdx := ft.display.Index(0, 0, qtcore.NewQModelIndex())
		docIdx := ft.display.Index(1, 0, qtcore.NewQModelIndex())
		sel := ft.Widget().SelectionModel()

		// 1. Renaming a file and pressing Return must commit the rename without opening the old file.
		sel.SetCurrentIndex(docIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if !ft.StartRename() {
			t.Fatalf("StartRename() = false on file")
		}
		editor := findEditor(ft)
		if editor == nil {
			t.Fatalf("inline rename editor not found for file")
		}
		if !editor.HasFrame() {
			t.Errorf("inline rename editor HasFrame() = false, want true")
		}
		if sel.HasSelection() {
			t.Errorf("row selection should be cleared while inline rename editor is active")
		}
		editor.SetText("renamed.txt")
		qutetest.Key(editor, qtcore.Key_Return, qtcore.NoModifier)
		waitEditorClosed(ft)
		qutetest.Wait(30)
		if !sel.IsSelected(docIdx) {
			t.Errorf("row highlight should be restored on doc.txt after Return")
		}

		if renamedTo != "renamed.txt" {
			t.Errorf("Return in inline rename: renamedTo = %q, want %q", renamedTo, "renamed.txt")
		}
		if openedURL != "" {
			t.Errorf("Return in inline rename unexpectedly opened file %q", openedURL)
		}
		if navigatedURL != "" {
			t.Errorf("Return in inline rename unexpectedly navigated to %q", navigatedURL)
		}

		// 2. Pressing keypad Enter while renaming a file must also commit without opening.
		renamedTo = ""
		openedURL = ""
		if !ft.StartRename() {
			t.Fatalf("StartRename() = false on file (keypad enter)")
		}
		editor = findEditor(ft)
		if editor == nil {
			t.Fatalf("inline rename editor not found (keypad enter)")
		}
		editor.SetText("keypad.txt")
		qutetest.Key(editor, qtcore.Key_Enter, qtcore.KeypadModifier)
		waitEditorClosed(ft)
		qutetest.Wait(30)

		if renamedTo != "keypad.txt" {
			t.Errorf("Keypad Enter in inline rename: renamedTo = %q, want %q", renamedTo, "keypad.txt")
		}
		if openedURL != "" {
			t.Errorf("Keypad Enter in inline rename unexpectedly opened file %q", openedURL)
		}

		// 3. Pressing Return without changing the filename must not open the file.
		renamedTo = ""
		openedURL = ""
		if !ft.StartRename() {
			t.Fatalf("StartRename() = false on file (unchanged)")
		}
		editor = findEditor(ft)
		if editor == nil {
			t.Fatalf("inline rename editor not found (unchanged)")
		}
		qutetest.Key(editor, qtcore.Key_Return, qtcore.NoModifier)
		waitEditorClosed(ft)
		qutetest.Wait(30)

		if renamedTo != "" {
			t.Errorf("unchanged inline rename unexpectedly called OnRename(%q)", renamedTo)
		}
		if openedURL != "" {
			t.Errorf("unchanged inline rename unexpectedly opened file %q", openedURL)
		}

		// 4. Renaming a folder and pressing Return must commit without navigating into the old folder.
		renamedTo = ""
		navigatedURL = ""
		sel.SetCurrentIndex(subIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if !ft.StartRename() {
			t.Fatalf("StartRename() = false on folder")
		}
		editor = findEditor(ft)
		if editor == nil {
			t.Fatalf("inline rename editor not found for folder")
		}
		editor.SetText("sub2")
		qutetest.Key(editor, qtcore.Key_Return, qtcore.NoModifier)
		waitEditorClosed(ft)
		qutetest.Wait(30)

		if renamedTo != "sub2" {
			t.Errorf("Return in folder inline rename: renamedTo = %q, want %q", renamedTo, "sub2")
		}
		if navigatedURL != "" {
			t.Errorf("Return in folder inline rename unexpectedly navigated to %q", navigatedURL)
		}

		// 5. Pressing Escape during inline rename cancels the editor without triggering OnEscape.
		renamedTo = ""
		escaped = 0
		if !ft.StartRename() {
			t.Fatalf("StartRename() = false (escape)")
		}
		editor = findEditor(ft)
		if editor == nil {
			t.Fatalf("inline rename editor not found (escape)")
		}
		editor.SetText("cancelled")
		qutetest.Key(editor, qtcore.Key_Escape, qtcore.NoModifier)
		waitEditorClosed(ft)
		qutetest.Wait(30)

		if renamedTo != "" {
			t.Errorf("Escape in inline rename unexpectedly renamed to %q", renamedTo)
		}
		if escaped != 0 {
			t.Errorf("Escape in inline rename unexpectedly triggered OnEscape (%d times)", escaped)
		}
		if !sel.IsSelected(subIdx) {
			t.Errorf("row highlight should be restored on sub after Escape")
		}

		// 5b. Clicking another row while renaming ends editing and selects the clicked row.
		if !ft.StartRename() {
			t.Fatalf("StartRename() = false (click other row)")
		}
		if findEditor(ft) == nil {
			t.Fatalf("inline rename editor not found (click other row)")
		}
		docRect := ft.Widget().VisualRect(docIdx)
		qutetest.ClickAt(ft.Widget().Viewport(), qtcore.LeftButton, docRect.Center())
		waitEditorClosed(ft)
		qutetest.Wait(30)
		if !sel.IsSelected(docIdx) || sel.IsSelected(subIdx) {
			t.Errorf("clicking doc.txt during sub rename left selection doc=%v sub=%v, want doc=true sub=false",
				sel.IsSelected(docIdx), sel.IsSelected(subIdx))
		}

		// 6. After editing ends, pressing Return on the tree still activates items normally.
		sel.SetCurrentIndex(docIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		qutetest.Key(ft.Widget(), qtcore.Key_Return, qtcore.NoModifier)
		if openedURL != docURL {
			t.Errorf("Return after inline rename opened %q, want %q", openedURL, docURL)
		}
		sel.SetCurrentIndex(subIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		qutetest.Key(ft.Widget(), qtcore.Key_Return, qtcore.NoModifier)
		if navigatedURL != subURL {
			t.Errorf("Return on folder after inline rename navigated to %q, want %q", navigatedURL, subURL)
		}
	})
}

func TestTrailingColumnInteractionsAndProxyInvariants(t *testing.T) {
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
		win.Resize(720, 400)
		lay := qtwidgets.NewQVBoxLayout(win)
		ft := New(win, config.Default().View)
		lay.AddWidget(ft.Widget())
		win.Show()
		win.ActivateWindow()

		var openedURL string
		var navigatedURL string
		var ctxClickedURL string
		ft.OnOpenFile(func(it *kiocore.KFileItem) { openedURL = it.Url() })
		ft.OnNavigateDir(func(u string) { navigatedURL = u })
		ft.OnContextMenu(func(_ qtcore.QPoint, clicked *kiocore.KFileItem) {
			if clicked != nil && !clicked.IsNull() {
				ctxClickedURL = clicked.Url()
			} else {
				ctxClickedURL = "<empty>"
			}
		})

		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 2 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 2 {
			t.Fatalf("RowCount = %d, want 2", ft.RowCount())
		}

		// Trailing column proxy invariants: no children under a trailingCol parent.
		rootIdx := qtcore.NewQModelIndex()
		defer rootIdx.Delete()
		subTrailing := ft.display.Index(0, trailingCol, rootIdx)
		docTrailing := ft.display.Index(1, trailingCol, rootIdx)
		defer subTrailing.Delete()
		defer docTrailing.Delete()

		if ft.display.RowCount(subTrailing) != 0 || ft.display.HasChildren(subTrailing) {
			t.Errorf("trailingCol should report 0 children and HasChildren=false")
		}
		if badChild := ft.display.Index(0, 0, subTrailing); badChild.IsValid() {
			t.Errorf("Index(0, 0, trailingParent) must be invalid")
		}
		if ft.display.MapToSource(subTrailing).IsValid() {
			t.Errorf("MapToSource(trailingCol) should be invalid")
		}

		// ItemForIndex resolves trailingCol indices to the row's KFileItem.
		if it := ft.ItemForIndex(docTrailing); it == nil || it.IsNull() || it.Url() != docURL {
			t.Errorf("ItemForIndex(docTrailing) = %v, want %q", it, docURL)
		}

		// Pressing Return while current index is in trailingCol must still open the file / folder.
		sel := ft.Widget().SelectionModel()
		sel.SetCurrentIndex(docTrailing, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		qutetest.Key(ft.Widget(), qtcore.Key_Return, qtcore.NoModifier)
		if openedURL != docURL {
			t.Errorf("Return from trailingCol opened %q, want %q", openedURL, docURL)
		}
		sel.SetCurrentIndex(subTrailing, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		qutetest.Key(ft.Widget(), qtcore.Key_Return, qtcore.NoModifier)
		if navigatedURL != subURL {
			t.Errorf("Return from folder trailingCol navigated to %q, want %q", navigatedURL, subURL)
		}

		// Drop target over trailingCol of folder row must target that folder, not root.
		subRect := ft.Widget().VisualRect(subTrailing)
		if !subRect.IsEmpty() {
			pt := qtcore.QPoint{X: subRect.X + subRect.Width/2, Y: subRect.Y + subRect.Height/2}
			if got := ft.dropTargetURL(pt); got != subURL {
				t.Errorf("dropTargetURL(sub trailingCol) = %q, want %q", got, subURL)
			}
			// Right-clicking in trailingCol passes the row's item to OnContextMenu.
			ft.Widget().EmitCustomContextMenuRequested(pt)
			if ctxClickedURL != subURL {
				t.Errorf("context menu on trailingCol clicked = %q, want %q", ctxClickedURL, subURL)
			}
		}

		// Clicking trailingCol sort indicator reverts to lastSortCol & preserves lastSortOrder.
		ft.Widget().SortByColumn(int(kiowidgets.KDirModelSize), qtcore.DescendingOrder)
		qutetest.Wait(20)
		ft.Widget().Header().SetSortIndicator(trailingCol, qtcore.AscendingOrder)
		qutetest.Wait(20)
		var captured config.ViewSettings
		ft.CapturePrefs(&captured)
		if captured.SortColumn != "size" || captured.SortOrder != "desc" {
			t.Errorf("after trailingCol sort click: CapturePrefs = (%q, %q), want (size, desc)", captured.SortColumn, captured.SortOrder)
		}

		// Narrow resize must never collapse the adjacent Size column to 0px.
		win.Resize(140, 300)
		qutetest.Wait(20)
		ft.Widget().SetColumnWidth(int(kiowidgets.KDirModelName), 500)
		qutetest.Wait(20)
		if w := ft.Widget().ColumnWidth(int(kiowidgets.KDirModelSize)); w <= 0 {
			t.Errorf("Size column collapsed to %d px on narrow resize", w)
		}

		// StartRename returns false when 0 or >1 rows are selected.
		ft.Widget().ClearSelection()
		if ft.StartRename() {
			t.Errorf("StartRename() = true with 0 rows selected")
		}
		ft.Widget().SelectAll()
		if ft.StartRename() {
			t.Errorf("StartRename() = true with 2 rows selected")
		}

		// Display proxy data/header checks: tooltip suppressed, custom headers, fixed font.
		modHdr := ft.display.HeaderData(int(kiowidgets.KDirModelModifiedTime), qtcore.Horizontal, int(qtcore.DisplayRole))
		if s, _ := modHdr.Value().(string); s != "Modified" {
			t.Errorf("Modified header = %q", s)
		}
		tipV := ft.display.Data(ft.display.Index(1, 0, rootIdx), int(qtcore.ToolTipRole))
		if tipV.IsValid() {
			t.Errorf("ToolTipRole should return invalid QVariant")
		}
		permFont := ft.display.Data(ft.display.Index(1, int(kiowidgets.KDirModelPermissions), rootIdx), int(qtcore.FontRole))
		if !permFont.IsValid() {
			t.Errorf("Permissions FontRole should return valid fixed font QVariant")
		}
	})
}

func TestFileTreeRedirection(t *testing.T) {
	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()

		ft := New(win, config.Default().View)
		ft.SetMainWindow(win.Ptr())

		var gotOld, gotNew string
		calls := 0
		ft.OnRedirect(func(oldURL, newURL string) {
			calls++
			gotOld = oldURL
			gotNew = newURL
		})

		udi := "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1"
		ft.currentURL = udi

		// Subfolder redirection for a different URL must not change the root URL.
		ft.dirModel.DirLister().EmitRedirection("mtp:/Other/Sub", "mtp:/Other/Target")
		if calls != 0 || ft.currentURL != udi {
			t.Fatalf("subfolder redirection unexpectedly fired: calls=%d currentURL=%q", calls, ft.currentURL)
		}

		// Root redirection updates currentURL and invokes OnRedirect with normalized URLs.
		ft.dirModel.DirLister().EmitRedirection(udi, "mtp:/Pixel 8/")
		if calls != 1 || gotOld != udi || gotNew != "mtp:/Pixel%208" || ft.currentURL != "mtp:/Pixel%208" {
			t.Errorf("root redirection: calls=%d old=%q new=%q current=%q", calls, gotOld, gotNew, ft.currentURL)
		}

		// Trailing-slash-only redirection that normalizes to the same URL is a no-op.
		ft.dirModel.DirLister().EmitRedirection("mtp:/Pixel%208", "mtp:/Pixel 8/")
		if calls != 1 {
			t.Errorf("no-op trailing slash redirection incremented calls to %d", calls)
		}
	})
}

func TestFileTreeAutoFitColumnsReloadAndOnDrop(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(760, 400)
		lay := qtwidgets.NewQVBoxLayout(win)

		// Empty saved column widths force fitModifiedColumn and fitPermissionsColumn.
		prefs := config.Default().View
		prefs.ColumnWidths = map[string]int{}
		ft := New(win, prefs)
		lay.AddWidget(ft.Widget())
		win.Show()

		modW := ft.Widget().ColumnWidth(int(kiowidgets.KDirModelModifiedTime))
		permW := ft.Widget().ColumnWidth(int(kiowidgets.KDirModelPermissions))
		if modW <= 40 || permW <= 40 {
			t.Errorf("auto-fitted widths too narrow: mod=%d perm=%d", modW, permW)
		}

		// Changing DateFormat triggers fitModifiedColumn again (date-only is narrower than full timestamp).
		shortPrefs := prefs
		shortPrefs.DateFormat = "%Y-%m-%d"
		ft.ApplyViewPrefs(shortPrefs)
		shortModW := ft.Widget().ColumnWidth(int(kiowidgets.KDirModelModifiedTime))
		if shortModW <= 40 || shortModW >= modW {
			t.Errorf("date-only Modified width = %d, want between 40 and full timestamp width %d", shortModW, modW)
		}

		// OpenURL + Reload keeps directory rows intact.
		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 2 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 2 {
			t.Fatalf("RowCount = %d, want 2", ft.RowCount())
		}
		ft.Reload()
		qutetest.Wait(50)
		if ft.RowCount() != 2 {
			t.Errorf("after Reload: RowCount = %d, want 2", ft.RowCount())
		}

		// OnDrop registers and invokes callback when a valid drop arrives on the viewport.
		var droppedDest string
		ft.OnDrop(func(dest string, _ *qtgui.QDropEvent) {
			droppedDest = dest
		})
		md := qtcore.NewQMimeData()
		defer md.Delete()
		u := qtcore.NewQUrlWithUrl(bridge.NormalizeLocationURL(filepath.Join(root, "note.txt")))
		md.SetUrls([]*qtcore.QUrl{u})
		u.Delete()
		dropPt := qtcore.QPointF{X: 10, Y: 360}
		evEnter := qtgui.NewQDragEnterEventWithPointF(dropPt, qtcore.CopyAction, md, qtcore.LeftButton, qtcore.NoModifier)
		defer evEnter.Delete()
		qtcore.QCoreApplicationSendEvent(ft.Widget().Viewport(), evEnter)
		evDrop := qtgui.NewQDropEventWithPointF(dropPt, qtcore.CopyAction, md, qtcore.LeftButton, qtcore.NoModifier)
		defer evDrop.Delete()
		qtcore.QCoreApplicationSendEvent(ft.Widget().Viewport(), evDrop)
		if droppedDest != rootURL {
			t.Errorf("OnDrop dest = %q, want %q", droppedDest, rootURL)
		}
	})
}

func TestInlineRenameInPlaceWithSubDelimPaths(t *testing.T) {
	// Verify that NormalizeLocationURL matches Qt's QUrl::fromLocalFile for every
	// printable ASCII character and common UTF-8 / literal percent sequences,
	// and that renaming inside directories with RFC 3986 path sub-delims
	// (! ' ( ) *) updates in-place via KDirLister::refreshItems without removing
	// and re-adding the row.
	qutetest.Run(t, func() {
		attachKIO()
		for b := byte(0x20); b <= 0x7E; b++ {
			if b == '/' {
				continue
			}
			localPath := fmt.Sprintf("/tmp/x%cy/file.txt", b)
			qtFromLocal := qtcore.QUrlFromLocalFile(localPath)
			scoutURL := bridge.NormalizeLocationURL(localPath)
			qtFromScout := qtcore.NewQUrlWithUrl(scoutURL)
			if !qtFromLocal.Matches(qtFromScout, qtcore.QUrlNone) {
				t.Errorf("URL mismatch for char %q: QUrl=%q, NormalizeLocationURL=%q (%q)",
					b, qtFromLocal.ToString(), scoutURL, qtFromScout.ToString())
			}
			qtFromLocal.Delete()
			qtFromScout.Delete()
		}

		for _, tc := range []struct {
			name    string
			dir     string
			oldName string
			newName string
		}{
			{"parens_and_space", "dir (1)", "file (a).txt", "file (b).txt"},
			{"apostrophe_bang_star", "gary's! *files*", "it's!.txt", "that's*.txt"},
			{"literal_percent", "dir%281%29", "a%281%29.txt", "b%282%29.txt"},
		} {
			root := filepath.Join(t.TempDir(), tc.dir)
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, tc.oldName), []byte("hi"), 0o644); err != nil {
				t.Fatal(err)
			}

			win := qtwidgets.NewQMainWindow(nil)
			ft := New(win, config.Default().View)
			win.SetCentralWidget(ft.Widget())
			win.Resize(800, 400)
			win.Show()
			ft.OpenURL(bridge.NormalizeLocationURL(root))

			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) && ft.RowCount() != 1 {
				qutetest.Wait(20)
			}
			if ft.RowCount() != 1 {
				win.Delete()
				t.Fatalf("%s: RowCount = %d, want 1", tc.name, ft.RowCount())
			}
			qutetest.Wait(100)

			var deleted, added, refreshed int
			var refreshedURL string
			dl := ft.dirModel.DirLister()
			dl.OnItemsDeleted(func(items []*kiocore.KFileItem) {
				deleted += len(items)
			})
			dl.OnItemsAdded(func(_ string, items []*kiocore.KFileItem) {
				added += len(items)
			})
			dl.OnRefreshItems(func(items []kcoreaddons.Pair[*kiocore.KFileItem, *kiocore.KFileItem]) {
				refreshed += len(items)
				if len(items) > 0 {
					refreshedURL = items[len(items)-1].Second.Url()
				}
			})

			rootIdx := qtcore.NewQModelIndex()
			idx := ft.display.Index(0, 0, rootIdx)
			oldURL := ft.ItemForIndex(idx).Url()
			idx.Delete()
			rootIdx.Delete()

			done := false
			var renameErr string
			ops.Rename(oldURL, tc.newName, win.Ptr(), func(_ string, errMsg string) {
				renameErr = errMsg
				done = true
			})

			waitEnd := time.Now().Add(5 * time.Second)
			for time.Now().Before(waitEnd) && (!done || refreshed == 0) {
				qutetest.Wait(20)
			}
			// Wait past KDirWatch's ~500ms coalescing window to ensure updateDirectory
			// does not delete/re-add the renamed item either.
			qutetest.Wait(700)

			if renameErr != "" {
				t.Errorf("%s: ops.Rename error = %q", tc.name, renameErr)
			}
			if deleted != 0 || added != 0 || refreshed == 0 {
				t.Errorf("%s: deleted=%d added=%d refreshed=%d, want 0/0/>=1", tc.name, deleted, added, refreshed)
			}
			wantQUrl := qtcore.QUrlFromLocalFile(filepath.Join(root, tc.newName))
			gotQUrl := qtcore.NewQUrlWithUrl(refreshedURL)
			if !wantQUrl.Matches(gotQUrl, qtcore.QUrlNone) {
				t.Errorf("%s: refreshed URL %q != QUrlFromLocalFile %q", tc.name, refreshedURL, wantQUrl.ToString())
			}
			wantQUrl.Delete()
			gotQUrl.Delete()
			win.Delete()
		}
	})
}

type paintRectSpy struct {
	qtcore.QObjectBase
	rects []qtcore.QRect
}

func (s *paintRectSpy) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	if ev.Type() == qtcore.QEventPaint {
		if pe := qtgui.QPaintEventFromPtr(ev.Ptr(), qtcore.Borrowed); pe != nil {
			s.rects = append(s.rects, pe.Rect())
		}
	}
	return false
}

func TestFileTreeScrollFullViewportRepaint(t *testing.T) {
	root := t.TempDir()
	for i := 1; i <= 60; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("item_%03d.txt", i)), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(700, 360)
		lay := qtwidgets.NewQVBoxLayout(win)
		ft := New(win, config.Default().View)
		lay.AddWidget(ft.Widget())
		win.Show()

		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 60 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 60 {
			t.Fatalf("RowCount = %d, want 60", ft.RowCount())
		}
		qutetest.Wait(30)

		vp := ft.Widget().Viewport()
		vbar := ft.Widget().VerticalScrollBar()
		if vbar.Maximum() <= 0 {
			t.Fatalf("expected scrollable list, got vbar.Maximum()=%d", vbar.Maximum())
		}

		spy := &paintRectSpy{}
		qtcore.NewQObjectWith(spy, vp)
		vp.InstallEventFilter(spy)

		for _, target := range []int{1, 4, vbar.Maximum(), vbar.Maximum() - 3, 0} {
			spy.rects = nil
			vbar.SetValue(target)
			qutetest.Wait(20)
			if len(spy.rects) == 0 {
				t.Errorf("scroll to %d did not trigger viewport repaint", target)
				continue
			}
			want := vp.Rect()
			full := false
			for _, r := range spy.rects {
				if r == want {
					full = true
					break
				}
			}
			if !full {
				t.Errorf("scroll to %d painted partial rects %+v, want full viewport %+v", target, spy.rects, want)
			}
		}

		// Exercise ScrollContentsBy fallback when viewport updates are disabled,
		// SetShowHidden idempotency, TargetDirURL for file/dir/empty, multi-select StartRename,
		// and ColumnCount on a valid parent index.
		vp.SetUpdatesEnabled(false)
		vbar.SetValue(5)
		vp.SetUpdatesEnabled(true)

		ft.SetShowHidden(false) // already false -> no-op
		ft.SetShowHidden(true)
		if !ft.ShowHidden() {
			t.Errorf("SetShowHidden(true) did not enable hidden files")
		}

		rootIdx := qtcore.NewQModelIndex()
		firstIdx := ft.display.Index(0, 0, rootIdx)
		secondIdx := ft.display.Index(1, 0, rootIdx)
		if got := ft.display.ColumnCount(firstIdx); got <= 0 {
			t.Errorf("ColumnCount(valid) = %d, want > 0", got)
		}
		sel := ft.Widget().SelectionModel()
		sel.Select(firstIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		if got := ft.TargetDirURL(); got != rootURL {
			t.Errorf("TargetDirURL(single file) = %q, want %q", got, rootURL)
		}
		sel.Select(secondIdx, qtcore.QItemSelectionModelSelect|qtcore.QItemSelectionModelRows)
		if ft.StartRename() {
			t.Errorf("StartRename() on multi-selection should return false")
		}
		firstIdx.Delete()
		secondIdx.Delete()
		rootIdx.Delete()

		// Reload on an unloaded tree is a safe no-op; FocusFirstItem on empty dir is safe.
		emptyTree := New(win, config.Default().View)
		emptyTree.Reload()
		emptyTree.FocusFirstItem()
		emptyTree.Cleanup()

		// Exercise displayProxy/delegate edge cases: ToolTipRole, FontRole on Permissions,
		// invalid SetData, TargetDirURL with folder vs empty selection, dropTargetURL,
		// isSelfOrDescendantDrop, isOnBranchDisclosure, and Cleanup while renaming.
		dirRoot := t.TempDir()
		subDir := filepath.Join(dirRoot, "folder")
		_ = os.Mkdir(subDir, 0o755)
		zeroFile := filepath.Join(dirRoot, "zero.txt")
		_ = os.WriteFile(zeroFile, nil, 0o644)
		dirRootURL := bridge.NormalizeLocationURL(dirRoot)
		subDirURL := bridge.NormalizeLocationURL(subDir)

		ft2 := New(win, config.Default().View)
		ft2.Widget().Resize(640, 300)
		ft2.Widget().Show()
		ft2.OpenURL(dirRootURL)
		deadline2 := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline2) && ft2.RowCount() != 2 {
			qutetest.Wait(20)
		}
		if ft2.RowCount() != 2 {
			t.Fatalf("ft2 RowCount = %d, want 2", ft2.RowCount())
		}

		rIdx := qtcore.NewQModelIndex()
		defer rIdx.Delete()
		folderIdx := ft2.display.Index(0, 0, rIdx)
		fileIdx := ft2.display.Index(1, 0, rIdx)
		permIdx := ft2.display.Index(1, int(kiowidgets.KDirModelPermissions), rIdx)
		defer folderIdx.Delete()
		defer fileIdx.Delete()
		defer permIdx.Delete()

		// ToolTipRole suppressed on both Data and HeaderData; FontRole returns fixed font on Permissions.
		if tt := ft2.display.Data(fileIdx, int(qtcore.ToolTipRole)); tt.IsValid() {
			t.Errorf("Data(ToolTipRole) should be invalid")
		}
		if htt := ft2.display.HeaderData(0, qtcore.Horizontal, int(qtcore.ToolTipRole)); htt.IsValid() {
			t.Errorf("HeaderData(ToolTipRole) should be invalid")
		}
		if fnt := ft2.display.Data(permIdx, int(qtcore.FontRole)); !fnt.IsValid() {
			t.Errorf("Data(Permissions, FontRole) should return valid fixed font")
		}
		// SetData with non-EditRole delegates to Super and returns false.
		nonEditV := qtcore.NewQVariantOf("x")
		if ft2.display.SetData(fileIdx, nonEditV, int(qtcore.DisplayRole)) {
			t.Errorf("SetData(DisplayRole) = true, want false")
		}
		nonEditV.Delete()

		// TargetDirURL for empty selection, single folder, and single file.
		ft2.Widget().ClearSelection()
		if got := ft2.TargetDirURL(); got != dirRootURL {
			t.Errorf("TargetDirURL(empty) = %q, want %q", got, dirRootURL)
		}
		sel2 := ft2.Widget().SelectionModel()
		sel2.SetCurrentIndex(folderIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		if got := ft2.TargetDirURL(); got != subDirURL {
			t.Errorf("TargetDirURL(folder) = %q, want %q", got, subDirURL)
		}

		// dropTargetURL on folder, file, and empty space.
		if got := ft2.dropTargetURL(ft2.Widget().VisualRect(folderIdx).Center()); got != subDirURL {
			t.Errorf("dropTargetURL(folder) = %q, want %q", got, subDirURL)
		}
		if got := bridge.NormalizeLocationURL(ft2.dropTargetURL(ft2.Widget().VisualRect(fileIdx).Center())); got != dirRootURL {
			t.Errorf("dropTargetURL(file) = %q, want %q", got, dirRootURL)
		}
		if got := ft2.dropTargetURL(qtcore.QPoint{X: 10, Y: ft2.Widget().Viewport().Height() - 5}); got != dirRootURL {
			t.Errorf("dropTargetURL(empty) = %q, want %q", got, dirRootURL)
		}

		// isSelfOrDescendantDrop edge cases.
		if isSelfOrDescendantDrop(nil, dirRootURL) {
			t.Errorf("isSelfOrDescendantDrop(nil) = true, want false")
		}
		md := qtcore.NewQMimeData()
		uSub := qtcore.NewQUrlWithUrl(subDirURL)
		md.SetUrls([]*qtcore.QUrl{uSub})
		uSub.Delete()
		if isSelfOrDescendantDrop(md, "") {
			t.Errorf("isSelfOrDescendantDrop(empty dest) = true, want false")
		}
		if !isSelfOrDescendantDrop(md, subDirURL) || !isSelfOrDescendantDrop(md, subDirURL+"/child") {
			t.Errorf("isSelfOrDescendantDrop missed self or descendant")
		}
		if isSelfOrDescendantDrop(md, dirRootURL) {
			t.Errorf("isSelfOrDescendantDrop falsely rejected parent dir")
		}
		md.Delete()

		// isOnBranchDisclosure edge cases (outside Name column, empty space, leaf, RTL).
		if ft2.isOnBranchDisclosure(qtcore.QPoint{X: ft2.Widget().Width() - 5, Y: 5}) {
			t.Errorf("isOnBranchDisclosure on far right column = true")
		}
		if ft2.isOnBranchDisclosure(qtcore.QPoint{X: 5, Y: ft2.Widget().Viewport().Height() - 5}) {
			t.Errorf("isOnBranchDisclosure on empty space = true")
		}
		if ft2.isOnBranchDisclosure(ft2.Widget().VisualRect(fileIdx).Center()) {
			t.Errorf("isOnBranchDisclosure on leaf file = true")
		}

		// StartRename on row 0 (top-edge clamping in UpdateEditorGeometry) then Cleanup.
		sel2.SetCurrentIndex(folderIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		if !ft2.StartRename() {
			t.Errorf("StartRename on folder failed")
		}
		qutetest.Wait(20)
		ft2.Cleanup()

		// Exercise header signals: trailingCol sort revert, trailingCol width revert,
		// moving trailingCol back to last, and resizing last visible data column.
		hdr2 := ft2.Widget().Header()
		hdr2.SetSortIndicator(trailingCol, qtcore.DescendingOrder)
		if hdr2.SortIndicatorSection() == trailingCol {
			t.Errorf("trailingCol should not stay as active sort indicator")
		}
		ft2.Widget().SetColumnWidth(trailingCol, 99)
		if got := ft2.Widget().ColumnWidth(trailingCol); got != ft2.TrailingWidth() {
			t.Errorf("trailingCol width after resize = %d, want %d", got, ft2.TrailingWidth())
		}
		hdr2.MoveSection(hdr2.VisualIndex(trailingCol), 1)
		if got := hdr2.VisualIndex(trailingCol); got != hdr2.Count()-1 {
			t.Errorf("trailingCol visual index after move = %d, want %d", got, hdr2.Count()-1)
		}
		// Resize last visible data column (Permissions -> nextVisibleColumn == -1 -> fitNameColumn).
		ft2.Widget().SetColumnWidth(int(kiowidgets.KDirModelPermissions), 140)

		// Exercise context menu signal on item and empty space.
		ctxCount := 0
		var ctxItem *kiocore.KFileItem
		ft2.OnContextMenu(func(_ qtcore.QPoint, clicked *kiocore.KFileItem) {
			ctxCount++
			ctxItem = clicked
		})
		ft2.Widget().ClearSelection()
		ft2.Widget().EmitCustomContextMenuRequested(ft2.Widget().VisualRect(fileIdx).Center())
		if ctxCount != 1 || ctxItem == nil || ctxItem.Name() != "zero.txt" {
			t.Errorf("context menu on item = (count=%d item=%v)", ctxCount, ctxItem)
		}
		ft2.Widget().EmitCustomContextMenuRequested(qtcore.QPoint{X: 10, Y: ft2.Widget().Viewport().Height() - 5})
		if ctxCount != 2 || ctxItem != nil {
			t.Errorf("context menu on empty space = (count=%d item=%v)", ctxCount, ctxItem)
		}

		// Exercise RTL branch disclosure check on an expandable folder.
		_ = os.WriteFile(filepath.Join(subDir, "nested.txt"), []byte("x"), 0o644)
		ft2.Widget().SetLayoutDirection(qtcore.RightToLeft)
		_ = ft2.isOnBranchDisclosure(ft2.Widget().VisualRect(folderIdx).Center())
		ft2.Widget().SetLayoutDirection(qtcore.LeftToRight)

		// displayProxy with nil source model returns ColumnCount 0.
		orphan := &displayProxy{}
		qtcore.NewQIdentityProxyModelWith(orphan, win)
		if got := orphan.ColumnCount(rIdx); got != 0 {
			t.Errorf("orphan ColumnCount = %d, want 0", got)
		}
	})
}
