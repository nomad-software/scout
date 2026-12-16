package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nomad-software/fml/internal/bridge"
	"github.com/nomad-software/fml/internal/config"
	"github.com/nomad-software/gokio"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/qute/qtwidgets"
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

func waitUntil(cond func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		qutetest.Wait(20)
	}
	return cond()
}

func makeFixtureDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "alpha", "nested"), 0o755))
	must(os.MkdirAll(filepath.Join(root, "beta"), 0o755))
	must(os.WriteFile(filepath.Join(root, "alpha", "inside.txt"), []byte("hello nested"), 0o644))
	must(os.WriteFile(filepath.Join(root, "alpha", "nested", "deep.txt"), []byte("deep"), 0o644))
	must(os.WriteFile(filepath.Join(root, "readme.md"), []byte("# fml fixture\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, ".hidden"), []byte("secret"), 0o644))
	return root
}

func TestWindowListsAndExpandsFolders(t *testing.T) {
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

		// Wait for KIO KDirModel to list the 3 visible entries (alpha, beta, readme.md).
		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 top-level rows, got %d", w.Tree().RowCount())
			return
		}

		// Folders-first natural sort puts "alpha" at row 0.
		model := w.Tree().Widget().Model()
		alphaIdx := model.Index(0, 0)
		alphaName, _ := alphaIdx.Data().Value().(string)
		if alphaName != "alpha" {
			t.Errorf("row 0 = %q, want %q", alphaName, "alpha")
			return
		}

		// Expand "alpha" in place and verify its children load asynchronously.
		w.Tree().Widget().Expand(alphaIdx)
		if !waitUntil(func() bool { return model.RowCountFull(alphaIdx) == 2 }, 5*time.Second) {
			t.Errorf("expected 2 children inside expanded alpha/, got %d", model.RowCountFull(alphaIdx))
			return
		}

		// Verify index -> KFileItem resolution works for nested items inside expanded folders.
		childIdx := model.IndexFull(0, 0, alphaIdx)
		childItem := w.Tree().ItemForIndex(childIdx)
		if childItem == nil || childItem.IsNull() {
			t.Errorf("ItemForIndex(nested child) returned nil/null")
			return
		}
		if !strings.Contains(childItem.Url(), "/alpha/") {
			t.Errorf("nested child URL = %q, want path under /alpha/", childItem.Url())
		}

		// Verify folder sizes are hidden by default while file sizes are shown,
		// and dates are always full timestamps (never relative like "Just now").
		alphaSize, _ := model.Index(0, 1).Data().Value().(string)
		if alphaSize != "" {
			t.Errorf("folder size = %q with ShowFolderSizes=false, want empty", alphaSize)
		}
		fileSize, _ := model.Index(2, 1).Data().Value().(string)
		if fileSize == "" {
			t.Errorf("file size is empty for readme.md, want non-empty")
		}
		// Verify Modified column header, left alignment, and full timestamp format.
		if hdr, _ := model.HeaderData(2, qtcore.Horizontal).Value().(string); hdr != "Modified" {
			t.Errorf("column 2 header = %q, want %q", hdr, "Modified")
		}
		if hdrAlign := model.HeaderDataFull(2, qtcore.Horizontal, int(qtcore.TextAlignmentRole)).ToInt(); hdrAlign&int(qtcore.AlignLeft) == 0 {
			t.Errorf("column 2 header alignment = %d, want AlignLeft set", hdrAlign)
		}
		if align := model.Index(2, 2).DataFull(int(qtcore.TextAlignmentRole)).ToInt(); align&int(qtcore.AlignLeft) == 0 {
			t.Errorf("column 2 alignment = %d, want AlignLeft set", align)
		}
		dateStr, _ := model.Index(2, 2).Data().Value().(string)
		if _, err := time.Parse("2006-01-02 15:04:05", dateStr); err != nil {
			t.Errorf("date column = %q, want full YYYY-MM-DD HH:MM:SS timestamp (err=%v)", dateStr, err)
		}

		// Verify status bar reflects item count.
		if got := w.statusLeft.Text(); !strings.HasPrefix(got, "3 items") {
			t.Errorf("statusLeft = %q, want prefix %q", got, "3 items")
		}

		// Capture a screenshot for visual verification.
		shotPath := os.Getenv("FML_TEST_SCREENSHOT")
		if shotPath == "" {
			shotPath = filepath.Join(t.TempDir(), "fml_m1.png")
		}
		qutetest.Wait(50)
		if err := qute.SaveScreenshot(w.QMainWindow(), shotPath); err != nil {
			t.Errorf("SaveScreenshot: %v", err)
		}
		t.Logf("saved screenshot: %s", shotPath)
	})
}

func TestToolbarAndPathBarLayout(t *testing.T) {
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

		if got := w.QMainWindow().WindowTitle(); got != "Files" {
			t.Errorf("window title = %q, want %q", got, "Files")
		}

		// Verify toolbar buttons exist in notepad style (32x32, text under icon).
		if w.toolbar.ToolButtonStyle() != qtcore.ToolButtonTextUnderIcon {
			t.Errorf("toolbar style = %v, want ToolButtonTextUnderIcon", w.toolbar.ToolButtonStyle())
		}
		for _, id := range []string{"back", "forward", "up", "new", "search", "settings", "quit"} {
			if w.acts[id] == nil {
				t.Errorf("missing toolbar action %q", id)
			}
		}

		if got := w.acts["quit"].IconText(); got != "Close" {
			t.Errorf("quit toolbar label = %q, want %q", got, "Close")
		}

		// Verify New button has MenuButtonPopup with a menu (like Open in notepad).
		newBtn := qtwidgets.QToolButtonCast(w.toolbar.WidgetForAction(w.acts["new"]))
		if newBtn == nil || newBtn.Menu() == nil {
			t.Errorf("New toolbar button missing popup menu")
		} else if newBtn.PopupMode() != qtwidgets.QToolButtonMenuButtonPopup {
			t.Errorf("New button popup mode = %v, want QToolButtonMenuButtonPopup", newBtn.PopupMode())
		}

		// Verify custom path bar shows full path in breadcrumbs, Edit button is always visible,
		// draws a native input border slightly taller than a bare QLineEdit, and clicking Edit
		// toggles text-only mode (never hiding the Edit button).
		if w.pathBar.IsEditing() {
			t.Errorf("path bar should start in breadcrumb mode")
		}
		if !w.pathBar.EditButton().IsVisible() {
			t.Errorf("path bar Edit button should always be visible in breadcrumb mode")
		}

		probe := qtwidgets.NewQLineEdit(nil)
		nativeH := probe.SizeHint().Height
		probe.Delete()
		pbWidget := w.pathBar.Widget()
		if gotH := pbWidget.Height(); gotH <= nativeH {
			t.Errorf("path bar height = %d, want > native QLineEdit height %d", gotH, nativeH)
		}

		// Render the path bar directly to verify the native border and non-dark AlternateBase fill.
		crumbPNG := filepath.Join(t.TempDir(), "pathbar_crumb.png")
		if err := qute.SaveScreenshot(pbWidget, crumbPNG); err != nil {
			t.Errorf("SaveScreenshot(pathbar crumb): %v", err)
		} else if img, err := decodePNG(crumbPNG); err != nil {
			t.Errorf("decodePNG(pathbar crumb): %v", err)
		} else {
			b := img.Bounds()
			edgeR, edgeG, edgeB, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y).RGBA()
			// Sample interior to the left of the Edit button.
			bgR, bgG, bgB, _ := img.At(b.Max.X-50, b.Min.Y+b.Dy()/2).RGBA()
			if edgeR>>8 == bgR>>8 && edgeG>>8 == bgG>>8 && edgeB>>8 == bgB>>8 {
				t.Errorf("path bar border not visible: topEdge=(%d,%d,%d) == interior=(%d,%d,%d)",
					edgeR>>8, edgeG>>8, edgeB>>8, bgR>>8, bgG>>8, bgB>>8)
			}
			alt := pbWidget.Palette().Color(qtgui.QPaletteAlternateBase)
			if !colorNear(uint8(bgR>>8), uint8(bgG>>8), uint8(bgB>>8), alt.R, alt.G, alt.B, 3) {
				t.Errorf("path bar breadcrumb interior=(%d,%d,%d), want AlternateBase=(%d,%d,%d)",
					bgR>>8, bgG>>8, bgB>>8, alt.R, alt.G, alt.B)
			}
		}

		w.QMainWindow().ActivateWindow()
		qutetest.Click(w.pathBar.EditButton())
		if !w.pathBar.IsEditing() {
			t.Errorf("clicking Edit button should switch path bar to text mode")
		}
		if shot := os.Getenv("FML_EDIT_SCREENSHOT"); shot != "" {
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(w.QMainWindow(), shot)
		}
		editPNG := filepath.Join(t.TempDir(), "pathbar_edit.png")
		if err := qute.SaveScreenshot(pbWidget, editPNG); err != nil {
			t.Errorf("SaveScreenshot(pathbar edit): %v", err)
		} else if img, err := decodePNG(editPNG); err != nil {
			t.Errorf("decodePNG(pathbar edit): %v", err)
		} else {
			b := img.Bounds()
			edgeR, edgeG, edgeB, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y).RGBA()
			bgR, bgG, bgB, _ := img.At(b.Max.X-50, b.Min.Y+b.Dy()/2).RGBA()
			if edgeR>>8 == bgR>>8 && edgeG>>8 == bgG>>8 && edgeB>>8 == bgB>>8 {
				t.Errorf("path bar focus border not visible in edit mode: edge=(%d,%d,%d) == interior=(%d,%d,%d)",
					edgeR>>8, edgeG>>8, edgeB>>8, bgR>>8, bgG>>8, bgB>>8)
			}
		}
		if !w.pathBar.EditButton().IsVisible() {
			t.Errorf("path bar Edit button should stay visible in text edit mode")
		}
		if got := w.pathBar.LineEdit().Text(); got != root {
			t.Errorf("path LineEdit text = %q, want %q", got, root)
		}
		w.QMainWindow().ActivateWindow()
		qutetest.Click(w.pathBar.EditButton())
		if w.pathBar.IsEditing() {
			t.Errorf("clicking Edit button again should return to breadcrumb mode")
		}
	})
}

func decodePNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

func colorNear(r1, g1, b1, r2, g2, b2 uint8, tol int) bool {
	diff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return diff(r1, r2) <= tol && diff(g1, g2) <= tol && diff(b1, b2) <= tol
}

func TestNavigationHistory(t *testing.T) {
	root := makeFixtureDir(t)
	alphaDir := filepath.Join(root, "alpha")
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
			t.Errorf("initial dir failed to load (rows=%d)", w.Tree().RowCount())
			return
		}
		if w.acts["back"].IsEnabled() {
			t.Errorf("back action should be disabled initially")
		}

		w.Navigate(alphaDir)
		wantAlpha := bridge.NormalizeLocationURL(alphaDir)
		if !waitUntil(func() bool { return w.CurrentURL() == wantAlpha && w.Tree().RowCount() == 2 }, 5*time.Second) {
			t.Errorf("Navigate(alpha) url=%q rows=%d", w.CurrentURL(), w.Tree().RowCount())
			return
		}
		if !w.acts["back"].IsEnabled() {
			t.Errorf("back action should be enabled after navigating into subfolder")
		}

		if !w.GoBack() {
			t.Errorf("GoBack returned false")
			return
		}
		wantRoot := bridge.NormalizeLocationURL(root)
		if !waitUntil(func() bool { return w.CurrentURL() == wantRoot && w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("GoBack url=%q rows=%d", w.CurrentURL(), w.Tree().RowCount())
			return
		}
		if !w.acts["forward"].IsEnabled() {
			t.Errorf("forward action should be enabled after GoBack")
		}

		if !w.GoForward() {
			t.Errorf("GoForward returned false")
			return
		}
		if !waitUntil(func() bool { return w.CurrentURL() == wantAlpha }, 5*time.Second) {
			t.Errorf("GoForward url=%q, want %q", w.CurrentURL(), wantAlpha)
			return
		}

		if !w.GoUp() {
			t.Errorf("GoUp returned false")
			return
		}
		if !waitUntil(func() bool { return w.CurrentURL() == wantRoot }, 5*time.Second) {
			t.Errorf("GoUp url=%q, want %q", w.CurrentURL(), wantRoot)
			return
		}
	})
}

func TestPlacesExcludesRecentSchemes(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()

		for _, s := range w.placesMod.SupportedSchemes() {
			if bridge.IsExcludedScheme(s + ":/") {
				t.Errorf("places supported schemes unexpectedly contains %q", s)
			}
		}

		// Attempting to navigate to recentlyused:/ must be ignored.
		before := w.CurrentURL()
		w.Navigate("recentlyused:/files")
		qutetest.Wait(20)
		if w.CurrentURL() != before {
			t.Errorf("Navigate(recentlyused:/files) changed URL to %q", w.CurrentURL())
		}
	})
}

func TestWindowRemembersSizeInJSON(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "fml", "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w1 := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		w1.Show()
		w1.QMainWindow().Resize(1280, 810)
		qutetest.Wait(30)
		w1.QMainWindow().Close()
		w1.Delete()

		saved, err := config.LoadFrom(cfgPath)
		if err != nil {
			t.Errorf("LoadFrom saved config: %v", err)
			return
		}
		if saved.Window.Width != 1280 || saved.Window.Height != 810 {
			t.Errorf("saved window size = %dx%d, want 1280x810", saved.Window.Width, saved.Window.Height)
			return
		}

		w2 := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w2.Delete()
		w2.Show()
		qutetest.Wait(20)

		if w2.QMainWindow().Width() != 1280 || w2.QMainWindow().Height() != 810 {
			t.Errorf("restored window size = %dx%d, want 1280x810", w2.QMainWindow().Width(), w2.QMainWindow().Height())
		}
	})
}

func TestSearchBarAndSettingsDialog(t *testing.T) {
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

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 visible items initially, got %d", w.Tree().RowCount())
			return
		}

		// Search button toggles the inline filter bar and filters rows.
		w.runAction("search")
		if !w.searchBar.IsVisible() {
			t.Errorf("search bar should be visible after search action")
		}
		w.searchInput.SetText("readme")
		if !waitUntil(func() bool { return w.Tree().RowCount() == 1 }, 2*time.Second) {
			t.Errorf("expected 1 filtered row for 'readme', got %d", w.Tree().RowCount())
		}
		w.closeSearch()
		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 2*time.Second) {
			t.Errorf("expected 3 rows after closing search, got %d", w.Tree().RowCount())
		}

		// Settings dialog toggles hidden files, folder sizes, and custom 12h date format, and persists to JSON.
		s := w.newSettingsDialog()
		defer s.dlg.Delete()
		s.showHidden.SetChecked(true)
		s.showFolderSizes.SetChecked(true)
		s.dateFormatInput.SetText("%d %b %Y %-I:%M:%S %p")
		if !s.apply() {
			t.Errorf("settings apply() returned false")
			return
		}
		if !waitUntil(func() bool { return w.Tree().RowCount() == 4 }, 5*time.Second) {
			t.Errorf("expected 4 items with hidden enabled via Settings dialog, got %d", w.Tree().RowCount())
			return
		}

		model := w.Tree().Widget().Model()
		if got, _ := model.Index(0, 1).Data().Value().(string); got == "" {
			t.Errorf("folder size still empty after enabling ShowFolderSizes")
		}
		if gotDate, _ := model.Index(0, 2).Data().Value().(string); gotDate == "" {
			t.Errorf("modified date empty after changing format")
		} else if _, err := time.Parse("02 Jan 2006 3:04:05 PM", gotDate); err != nil {
			t.Errorf("modified date = %q, want 12h format 02 Jan 2006 3:04:05 PM (err=%v)", gotDate, err)
		}

		if shot := os.Getenv("FML_HIDDEN_SCREENSHOT"); shot != "" {
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(w.QMainWindow(), shot)
		}

		saved, err := config.LoadFrom(cfgPath)
		if err != nil || !saved.View.ShowHidden || !saved.View.ShowFolderSizes || saved.View.DateFormat != "%d %b %Y %-I:%M:%S %p" {
			t.Errorf("saved view prefs = %+v (err=%v)", saved.View, err)
		}
	})
}

func TestTrailingColumnWidthPersists(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		w.Show()
		qutetest.Wait(40)

		tv := w.Tree().Widget()
		// Drag Name column narrower by 80px to widen the trailing empty column.
		oldName := tv.ColumnWidth(0)
		oldTrailing := w.Tree().TrailingWidth()
		tv.SetColumnWidth(0, oldName-80)
		qutetest.Wait(40)

		wantTrailing := oldTrailing + 80
		if got := w.Tree().TrailingWidth(); got != wantTrailing {
			t.Errorf("TrailingWidth after narrowing Name = %d, want %d", got, wantTrailing)
		}
		if err := w.SaveSettings(); err != nil {
			t.Errorf("SaveSettings: %v", err)
		}
		w.Delete()

		// Reopen with the saved config and resize the window; trailing width must be preserved.
		w2 := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w2.Delete()
		w2.Show()
		qutetest.Wait(40)

		if got := w2.Tree().TrailingWidth(); got != wantTrailing {
			t.Errorf("reopened TrailingWidth = %d, want %d", got, wantTrailing)
		}
		w2.QMainWindow().Resize(1200, 720)
		qutetest.Wait(40)
		if got := w2.Tree().TrailingWidth(); got != wantTrailing {
			t.Errorf("TrailingWidth after window resize = %d, want %d", got, wantTrailing)
		}
	})
}

func TestSizeFormatSettingUpdatesViewAndStatus(t *testing.T) {
	root := t.TempDir()
	// 1,500,000 bytes: 1.4 MiB (IEC), 1.5 MB (SI), 1.4 MB (JEDEC), 1,500,000 B (Bytes).
	if err := os.WriteFile(filepath.Join(root, "sample.bin"), make([]byte, 1500000), 0o644); err != nil {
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

		if !waitUntil(func() bool { return w.Tree().RowCount() == 1 }, 5*time.Second) {
			t.Errorf("expected 1 file row, got %d", w.Tree().RowCount())
			return
		}

		model := w.Tree().Widget().Model()
		// Select the file so statusLeft includes its formatted size.
		w.Tree().Widget().SelectionModel().Select(model.Index(0, 0), qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)

		if got, _ := model.Index(0, 1).Data().Value().(string); got != "1.4 MiB" {
			t.Errorf("default size = %q, want %q", got, "1.4 MiB")
		}
		if got := w.statusLeft.Text(); !strings.Contains(got, "(1.4 MiB)") {
			t.Errorf("default statusLeft = %q, want (1.4 MiB)", got)
		}

		cases := []struct {
			idx     int
			format  string
			wantCol string
		}{
			{1, config.SizeFormatSI, "1.5 MB"},
			{2, config.SizeFormatJEDEC, "1.4 MB"},
			{3, config.SizeFormatBytes, "1,500,000 B"},
			{0, config.SizeFormatIEC, "1.4 MiB"},
		}

		s := w.newSettingsDialog()
		defer s.dlg.Delete()
		hasFree := waitUntil(func() bool { return w.hasFreeSpace }, 2*time.Second)
		for _, tc := range cases {
			s.sizeFormat.SetCurrentIndex(tc.idx)
			if !s.apply() {
				t.Errorf("apply() failed for format %q", tc.format)
				return
			}
			if got, _ := model.Index(0, 1).Data().Value().(string); got != tc.wantCol {
				t.Errorf("size column for %q = %q, want %q", tc.format, got, tc.wantCol)
			}
			if got := w.statusLeft.Text(); !strings.Contains(got, "("+tc.wantCol+")") {
				t.Errorf("statusLeft for %q = %q, want (%s)", tc.format, got, tc.wantCol)
			}
			if hasFree {
				wantFree := config.FormatSize(w.freeSpaceAvail, tc.format) + " free"
				if got := w.statusRight.Text(); got != wantFree {
					t.Errorf("statusRight for %q = %q, want %q", tc.format, got, wantFree)
				}
			}
			saved, err := config.LoadFrom(cfgPath)
			if err != nil || saved.View.SizeFormat != tc.format {
				t.Errorf("saved size_format = %q (err=%v), want %q", saved.View.SizeFormat, err, tc.format)
			}
		}
	})
}

func TestCancelNewFolderDialogKeepsWindowOpen(t *testing.T) {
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

		// Click Cancel once the modal New Folder dialog opens from the toolbar action signal.
		timer := qtcore.NewQTimer(w.win)
		timer.SetSingleShot(true)
		timer.SetInterval(30)
		timer.OnTimeout(func() {
			top := qtwidgets.QApplicationActiveModalWidget()
			if top == nil {
				t.Errorf("no active modal widget found")
				return
			}
			for _, obj := range top.Children() {
				if box := qtwidgets.QDialogButtonBoxCast(obj); box != nil {
					if cancelBtn := box.Button(qtwidgets.QDialogButtonBoxCancel); cancelBtn != nil {
						qutetest.Click(cancelBtn)
						return
					}
				}
			}
			t.Errorf("cancel button not found in modal dialog")
		})
		timer.Start()

		w.acts["new"].Trigger()
		qutetest.Wait(60)

		if !w.win.Alive() || !w.win.IsVisible() {
			t.Errorf("main window closed after cancelling New Folder dialog (alive=%v visible=%v)", w.win.Alive(), w.win.IsVisible())
		}
	})
}
