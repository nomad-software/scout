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

	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/gokio"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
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
	must(os.WriteFile(filepath.Join(root, "readme.md"), []byte("# scout fixture\n"), 0o644))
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
		shotPath := os.Getenv("SCOUT_TEST_SCREENSHOT")
		if shotPath == "" {
			shotPath = filepath.Join(t.TempDir(), "scout_test.png")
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

		if want := filepath.Base(root); w.QMainWindow().WindowTitle() != want {
			t.Errorf("window title = %q, want %q", w.QMainWindow().WindowTitle(), want)
		}
		if winIcon := w.QMainWindow().WindowIcon(); winIcon.IsNull() {
			t.Errorf("main window icon is null, want Scout app icon")
		} else {
			winIcon.Delete()
		}
		if appIcon := qtgui.QGuiApplicationWindowIcon(); appIcon.IsNull() {
			t.Errorf("application window icon is null, want Scout app icon")
		} else {
			appIcon.Delete()
		}

		// Navigating to a subfolder and root updates the window title accordingly.
		w.Navigate(filepath.Join(root, "alpha"))
		if got := w.QMainWindow().WindowTitle(); got != "alpha" {
			t.Errorf("subfolder window title = %q, want %q", got, "alpha")
		}
		w.Navigate("/")
		if got := w.QMainWindow().WindowTitle(); got != "/" {
			t.Errorf("root window title = %q, want %q", got, "/")
		}
		w.Navigate(root)
		if got, want := w.QMainWindow().WindowTitle(), filepath.Base(root); got != want {
			t.Errorf("restored window title = %q, want %q", got, want)
		}

		// Verify toolbar buttons use 32x32 icons with labels underneath.
		if w.toolbar.ToolButtonStyle() != qtcore.ToolButtonTextUnderIcon {
			t.Errorf("toolbar style = %v, want ToolButtonTextUnderIcon", w.toolbar.ToolButtonStyle())
		}
		for _, id := range []string{"back", "forward", "up", "new", "split", "views", "search", "settings", "quit"} {
			if w.acts[id] == nil {
				t.Errorf("missing toolbar action %q", id)
			}
		}

		if got := w.acts["quit"].IconText(); got != "Close" {
			t.Errorf("quit toolbar label = %q, want %q", got, "Close")
		}

		// Verify New button has MenuButtonPopup with a dropdown menu.
		newBtn := qtwidgets.QToolButtonCast(w.toolbar.WidgetForAction(w.acts["new"]))
		if newBtn == nil || newBtn.Menu() == nil {
			t.Errorf("New toolbar button missing popup menu")
		} else if newBtn.PopupMode() != qtwidgets.QToolButtonMenuButtonPopup {
			t.Errorf("New button popup mode = %v, want QToolButtonMenuButtonPopup", newBtn.PopupMode())
		}

		// Verify custom path bar shows full path in breadcrumbs, Edit button is always visible,
		// draws a native input border slightly taller than a bare QLineEdit, and clicking Edit
		// toggles text-only mode (never hiding the Edit button).
		if w.activePane.pathBar.IsEditing() {
			t.Errorf("path bar should start in breadcrumb mode")
		}
		if !w.activePane.pathBar.EditButton().IsVisible() {
			t.Errorf("path bar Edit button should always be visible in breadcrumb mode")
		}
		if btn := w.activePane.pathBar.EditButton(); btn.Width() != btn.Height() {
			t.Errorf("path bar Edit button size = %dx%d, want square", btn.Width(), btn.Height())
		}

		probe := qtwidgets.NewQLineEdit(nil)
		nativeH := probe.SizeHint().Height
		probe.Delete()
		pbWidget := w.activePane.pathBar.Widget()
		if gotH := pbWidget.Height(); gotH <= nativeH {
			t.Errorf("path bar height = %d, want > native QLineEdit height %d", gotH, nativeH)
		}
		// Path bar sits above the file tree, not above the Places sidebar.
		placesW := bridge.Widget(w.placesView.Ptr())
		pbPos := pbWidget.MapTo(w.QMainWindow(), qtcore.QPoint{})
		treePos := w.activePane.fileTree.Widget().MapTo(w.QMainWindow(), qtcore.QPoint{})
		if pbPos.X < placesW.Width() {
			t.Errorf("path bar X = %d, want >= places sidebar width %d", pbPos.X, placesW.Width())
		}
		if pbPos.Y >= treePos.Y {
			t.Errorf("path bar Y = %d, want above file tree Y = %d", pbPos.Y, treePos.Y)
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
		qutetest.Click(w.activePane.pathBar.EditButton())
		if !w.activePane.pathBar.IsEditing() {
			t.Errorf("clicking Edit button should switch path bar to text mode")
		}
		if shot := os.Getenv("SCOUT_EDIT_SCREENSHOT"); shot != "" {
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
		if !w.activePane.pathBar.EditButton().IsVisible() {
			t.Errorf("path bar Edit button should stay visible in text edit mode")
		}
		if got := w.activePane.pathBar.LineEdit().Text(); got != root {
			t.Errorf("path LineEdit text = %q, want %q", got, root)
		}
		w.QMainWindow().ActivateWindow()
		qutetest.Click(w.activePane.pathBar.EditButton())
		if w.activePane.pathBar.IsEditing() {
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
	cfgPath := filepath.Join(t.TempDir(), "scout", "settings.json")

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

		// Search button toggles the inline search bar and finds matching files recursively.
		w.runAction("search")
		if !w.activePane.searchBar.IsVisible() {
			t.Errorf("search bar should be visible after search action")
		}
		w.activePane.searchInput.SetText("readme")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1 }, 2*time.Second) {
			t.Errorf("expected 1 search result for 'readme', got active=%v done=%v rows=%d", w.activePane.searchActive, w.activePane.searchProg.Done, w.activePane.searchView.RowCount())
		}
		w.activePane.closeSearch()
		if !waitUntil(func() bool { return !w.activePane.searchActive && w.Tree().RowCount() == 3 }, 2*time.Second) {
			t.Errorf("expected file tree with 3 rows after closing search, got active=%v rows=%d", w.activePane.searchActive, w.Tree().RowCount())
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

		if shot := os.Getenv("SCOUT_HIDDEN_SCREENSHOT"); shot != "" {
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(w.QMainWindow(), shot)
		}

		saved, err := config.LoadFrom(cfgPath)
		if err != nil || !saved.View.ShowHidden || !saved.View.ShowFolderSizes || saved.View.DateFormat != "%d %b %Y %-I:%M:%S %p" {
			t.Errorf("saved view prefs = %+v (err=%v)", saved.View, err)
		}
	})
}

func TestTrailingColumnFixedAt35(t *testing.T) {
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
		hdr := tv.Header()
		trailingIdx := int(kiowidgets.KDirModelColumnCount)

		if got := w.Tree().TrailingWidth(); got != config.DefaultTrailingWidth {
			t.Errorf("initial TrailingWidth = %d, want %d", got, config.DefaultTrailingWidth)
		}
		if got := tv.ColumnWidth(trailingIdx); got != config.DefaultTrailingWidth {
			t.Errorf("initial trailing column width = %d, want %d", got, config.DefaultTrailingWidth)
		}
		if mode := hdr.SectionResizeMode(trailingIdx); mode != qtwidgets.QHeaderViewFixed {
			t.Errorf("trailing resize mode = %v, want QHeaderViewFixed", mode)
		}
		if hdr.StretchLastSection() {
			t.Errorf("header StretchLastSection = true, want false")
		}

		// Resizing Name trades width 1:1 with Size without shifting Modified or trailing.
		oldName := tv.ColumnWidth(0)
		oldSize := tv.ColumnWidth(1)
		oldMod := tv.ColumnWidth(2)
		tv.SetColumnWidth(0, oldName-80)
		qutetest.Wait(40)
		if got := tv.ColumnWidth(0); got != oldName-80 {
			t.Errorf("Name width after narrowing = %d, want %d", got, oldName-80)
		}
		if got := tv.ColumnWidth(1); got != oldSize+80 {
			t.Errorf("Size width after narrowing Name = %d, want %d", got, oldSize+80)
		}
		if got := tv.ColumnWidth(2); got != oldMod {
			t.Errorf("Modified width changed from %d to %d when resizing Name|Size", oldMod, got)
		}
		if got := tv.ColumnWidth(trailingIdx); got != config.DefaultTrailingWidth {
			t.Errorf("trailing column width after narrowing Name = %d, want %d", got, config.DefaultTrailingWidth)
		}

		// Resizing Size|Modified moves ONLY the Size|Modified divider (trading width
		// 1:1 between Size and Modified) without moving Name|Size or trailing.
		curName := tv.ColumnWidth(0)
		curSize := tv.ColumnWidth(1)
		curMod := tv.ColumnWidth(2)
		sizePosBefore := hdr.SectionViewportPosition(1)
		modPosBefore := hdr.SectionViewportPosition(2)
		trailingPosBefore := hdr.SectionViewportPosition(trailingIdx)
		tv.SetColumnWidth(1, curSize-30)
		qutetest.Wait(40)
		if got := tv.ColumnWidth(0); got != curName {
			t.Errorf("Name width shifted from %d to %d when resizing Size|Modified", curName, got)
		}
		if got := hdr.SectionViewportPosition(1); got != sizePosBefore {
			t.Errorf("Name|Size divider moved from %d to %d when dragging Size|Modified", sizePosBefore, got)
		}
		if got := hdr.SectionViewportPosition(2); got != modPosBefore-30 {
			t.Errorf("Size|Modified divider = %d, want %d", got, modPosBefore-30)
		}
		if got := hdr.SectionViewportPosition(trailingIdx); got != trailingPosBefore {
			t.Errorf("trailing divider moved from %d to %d", trailingPosBefore, got)
		}
		if got := tv.ColumnWidth(1); got != curSize-30 {
			t.Errorf("Size width after narrowing = %d, want %d", got, curSize-30)
		}
		if got := tv.ColumnWidth(2); got != curMod+30 {
			t.Errorf("Modified width after narrowing Size = %d, want %d", got, curMod+30)
		}
		if got := tv.ColumnWidth(trailingIdx); got != config.DefaultTrailingWidth {
			t.Errorf("trailing column width after resizing Size|Modified = %d, want %d", got, config.DefaultTrailingWidth)
		}
		// Rightmost data column (Permissions) is Fixed on its right edge against trailing.
		if mode := hdr.SectionResizeMode(int(kiowidgets.KDirModelPermissions)); mode != qtwidgets.QHeaderViewFixed {
			t.Errorf("rightmost data column resize mode = %v, want QHeaderViewFixed", mode)
		}

		// Attempting to resize the trailing column directly must snap back to 35px.
		tv.SetColumnWidth(trailingIdx, 120)
		qutetest.Wait(40)
		if got := tv.ColumnWidth(trailingIdx); got != config.DefaultTrailingWidth {
			t.Errorf("trailing column width after direct resize = %d, want %d", got, config.DefaultTrailingWidth)
		}

		if err := w.SaveSettings(); err != nil {
			t.Errorf("SaveSettings: %v", err)
		}
		w.Delete()

		saved, err := config.LoadFrom(cfgPath)
		if err != nil {
			t.Errorf("LoadFrom: %v", err)
			return
		}
		if got := saved.View.ColumnWidths["trailing"]; got != config.DefaultTrailingWidth {
			t.Errorf("saved trailing width = %d, want %d", got, config.DefaultTrailingWidth)
		}

		// Reopen with the saved config and resize the window; trailing width must stay 35px.
		w2 := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w2.Delete()
		w2.Show()
		qutetest.Wait(40)

		if got := w2.Tree().TrailingWidth(); got != config.DefaultTrailingWidth {
			t.Errorf("reopened TrailingWidth = %d, want %d", got, config.DefaultTrailingWidth)
		}
		w2.QMainWindow().Resize(1200, 720)
		qutetest.Wait(40)
		if got := w2.Tree().TrailingWidth(); got != config.DefaultTrailingWidth {
			t.Errorf("TrailingWidth after window resize = %d, want %d", got, config.DefaultTrailingWidth)
		}
		if got := w2.Tree().Widget().ColumnWidth(trailingIdx); got != config.DefaultTrailingWidth {
			t.Errorf("trailing column width after window resize = %d, want %d", got, config.DefaultTrailingWidth)
		}
	})
}

func TestSizeFormatSettingUpdatesViewAndStatus(t *testing.T) {
	root := t.TempDir()
	// 1,500,000 bytes: 1.4 MiB (IEC), 1.5 MB (SI), 1.4 MB (JEDEC), 1,500,000 B (Bytes).
	if err := os.WriteFile(filepath.Join(root, "sample.bin"), make([]byte, 1500000), 0o644); err != nil {
		t.Fatal(err)
	}
	// Empty second file so multi-selection tests formatted total size in statusLeft.
	if err := os.WriteFile(filepath.Join(root, "zero.bin"), nil, 0o644); err != nil {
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

		if !waitUntil(func() bool { return w.Tree().RowCount() == 2 }, 5*time.Second) {
			t.Errorf("expected 2 file rows, got %d", w.Tree().RowCount())
			return
		}

		model := w.Tree().Widget().Model()
		// Select both files so statusLeft includes the formatted multi-selection size.
		w.Tree().Widget().SelectAll()
		qutetest.Wait(20)

		if got, _ := model.Index(0, 1).Data().Value().(string); got != "1.4 MiB" {
			t.Errorf("default size = %q, want %q", got, "1.4 MiB")
		}
		if got := w.statusLeft.Text(); got != "2 items — 2 selected (1.4 MiB)" {
			t.Errorf("default statusLeft = %q, want %q", got, "2 items — 2 selected (1.4 MiB)")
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
		hasFree := waitUntil(func() bool { return w.activePane.hasFreeSpace }, 2*time.Second)
		for _, tc := range cases {
			s.sizeFormat.SetCurrentIndex(tc.idx)
			if !s.apply() {
				t.Errorf("apply() failed for format %q", tc.format)
				return
			}
			if got, _ := model.Index(0, 1).Data().Value().(string); got != tc.wantCol {
				t.Errorf("size column for %q = %q, want %q", tc.format, got, tc.wantCol)
			}
			if got := w.statusLeft.Text(); got != "2 items — 2 selected ("+tc.wantCol+")" {
				t.Errorf("statusLeft for %q = %q, want %q", tc.format, got, "2 items — 2 selected ("+tc.wantCol+")")
			}
			if hasFree {
				wantFree := config.FormatSize(w.activePane.freeSpaceAvail, tc.format) + " free"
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

func TestNoToolTipsOnPlacesAndFileTree(t *testing.T) {
	root := makeFixtureDir(t)
	longName := strings.Repeat("very-long-filename-", 10) + ".txt"
	if err := os.WriteFile(filepath.Join(root, longName), []byte("long"), 0o644); err != nil {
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

		if !waitUntil(func() bool { return w.Tree().RowCount() == 4 }, 5*time.Second) {
			t.Errorf("expected 4 rows, got %d", w.Tree().RowCount())
			return
		}
		qutetest.Wait(40)

		sendToolTip := func(target *qtwidgets.QWidget, pos qtcore.QPoint, label string) {
			qtwidgets.QToolTipHideText()
			globalPos := target.MapToGlobal(pos)
			ev := qtgui.NewQHelpEventWithType(qtcore.QEventToolTip, pos, globalPos)
			defer ev.Delete()
			qtcore.QCoreApplicationSendEvent(target, ev)
			if qtwidgets.QToolTipIsVisible() || qtwidgets.QToolTipText() != "" {
				t.Errorf("unexpected tooltip on %s: visible=%v text=%q", label, qtwidgets.QToolTipIsVisible(), qtwidgets.QToolTipText())
			}
		}

		// Verify Places sidebar (Places, Remote, Devices) never shows tooltips.
		placesView := qtwidgets.QAbstractItemViewFromPtr(w.placesView.Ptr(), qtcore.Borrowed)
		placesVP := placesView.Viewport()
		placesModel := placesView.Model()
		sendToolTip(placesView.AsQWidget(), qtcore.QPoint{X: 10, Y: 10}, "placesView")
		for row := 0; row < placesModel.RowCount(); row++ {
			idx := placesModel.Index(row, 0)
			rect := placesView.VisualRect(idx)
			if rect.IsEmpty() {
				continue
			}
			name, _ := idx.Data().Value().(string)
			sendToolTip(placesVP, rect.Center(), "places row "+name)
		}

		// Verify FileTree items and header never expose or show tooltips.
		tv := w.Tree().Widget()
		tvVP := tv.Viewport()
		treeModel := tv.Model()
		sendToolTip(tv.AsQWidget(), qtcore.QPoint{X: 10, Y: 10}, "fileTree")
		for row := 0; row < treeModel.RowCount(); row++ {
			for col := 0; col < 3; col++ {
				idx := treeModel.Index(row, col)
				if v := idx.DataFull(int(qtcore.ToolTipRole)); v != nil && v.IsValid() {
					t.Errorf("fileTree (%d,%d) ToolTipRole = %v, want invalid", row, col, v.Value())
				}
				rect := tv.VisualRect(idx)
				if !rect.IsEmpty() {
					sendToolTip(tvVP, rect.Center(), "fileTree cell")
				}
			}
		}
		hdr := tv.Header()
		hdrVP := hdr.Viewport()
		for col := 0; col < 3; col++ {
			if v := treeModel.HeaderDataFull(col, qtcore.Horizontal, int(qtcore.ToolTipRole)); v != nil && v.IsValid() {
				t.Errorf("fileTree header %d ToolTipRole = %v, want invalid", col, v.Value())
			}
			pos := qtcore.QPoint{X: hdr.SectionViewportPosition(col) + 10, Y: hdr.Height() / 2}
			sendToolTip(hdrVP, pos, "fileTree header")
		}
	})
}

func TestColumnsTabPermissionsAndAlignment(t *testing.T) {
	root := t.TempDir()
	dirPath := filepath.Join(root, "alpha")
	filePath := filepath.Join(root, "readme.md")
	execPath := filepath.Join(root, "run.sh")
	if err := os.Mkdir(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filePath, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(execPath, 0o755); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	shotPath := os.Getenv("SCOUT_COLUMNS_SHOT")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		w.Show()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 rows, got %d", w.Tree().RowCount())
			w.Delete()
			return
		}

		tv := w.Tree().Widget()
		model := tv.Model()
		nameCol := int(kiowidgets.KDirModelName)
		sizeCol := int(kiowidgets.KDirModelSize)
		modCol := int(kiowidgets.KDirModelModifiedTime)
		permCol := int(kiowidgets.KDirModelPermissions)

		// Name, Size, Modified, and Permissions are all visible by default.
		if tv.IsColumnHidden(nameCol) || tv.IsColumnHidden(sizeCol) || tv.IsColumnHidden(modCol) || tv.IsColumnHidden(permCol) {
			t.Errorf("initial hidden state = (name:%v size:%v mod:%v perm:%v)",
				tv.IsColumnHidden(nameCol), tv.IsColumnHidden(sizeCol), tv.IsColumnHidden(modCol), tv.IsColumnHidden(permCol))
		}

		s := w.newSettingsDialog()
		if s.tabs.TabText(1) != "Columns" {
			t.Errorf("tab 1 = %q, want %q", s.tabs.TabText(1), "Columns")
		}
		// Name must always be shown and non-toggleable.
		if !s.columns["name"].shown.IsChecked() || s.columns["name"].shown.IsEnabled() {
			t.Errorf("name column shown checkbox: checked=%v enabled=%v, want checked=true enabled=false",
				s.columns["name"].shown.IsChecked(), s.columns["name"].shown.IsEnabled())
		}
		if s.columns["size"].align.value() != config.AlignRight {
			t.Errorf("default size alignment = %q, want right", s.columns["size"].align.value())
		}
		if s.columns["modified"].align.value() != config.AlignLeft {
			t.Errorf("default modified alignment = %q, want left", s.columns["modified"].align.value())
		}
		if !s.columns["permissions"].shown.IsChecked() {
			t.Errorf("permissions should be checked by default")
		}

		// Enable Permissions, align Size left, Modified right, Permissions right.
		s.columns["permissions"].shown.SetChecked(true)
		s.columns["size"].align.box.SetCurrentIndex(0)        // Left
		s.columns["modified"].align.box.SetCurrentIndex(1)    // Right
		s.columns["permissions"].align.box.SetCurrentIndex(1) // Right
		if !s.apply() {
			t.Errorf("apply() failed")
		}
		qutetest.Wait(40)

		if tv.IsColumnHidden(permCol) {
			t.Errorf("permissions column still hidden after enabling")
		}
		if hdr, _ := model.HeaderData(permCol, qtcore.Horizontal).Value().(string); hdr != "Permissions" {
			t.Errorf("permissions header = %q, want %q", hdr, "Permissions")
		}

		// Verify chmod permission strings for dir, regular file, and executable file.
		permsByName := map[string]string{}
		for row := 0; row < model.RowCount(); row++ {
			name, _ := model.Index(row, nameCol).Data().Value().(string)
			perm, _ := model.Index(row, permCol).Data().Value().(string)
			permsByName[name] = perm
		}
		if got := permsByName["alpha"]; got != "drwxr-xr-x" {
			t.Errorf("alpha permissions = %q, want %q", got, "drwxr-xr-x")
		}
		if got := permsByName["readme.md"]; got != "-rw-r--r--" {
			t.Errorf("readme.md permissions = %q, want %q", got, "-rw-r--r--")
		}
		if got := permsByName["run.sh"]; got != "-rwxr-xr-x" {
			t.Errorf("run.sh permissions = %q, want %q", got, "-rwxr-xr-x")
		}

		// Verify permission cells use the system default monospaced font, while
		// the Permissions header keeps the normal UI font.
		if fv := model.Index(0, permCol).DataFull(int(qtcore.FontRole)); fv == nil || !fv.IsValid() {
			t.Errorf("permissions FontRole is invalid, want default monospaced font")
		} else {
			wantMono := qtgui.QFontDatabaseGetSystemFont(qtgui.QFontDatabaseFixedFont)
			defer wantMono.Delete()
			if fv.TypeName() != "QFont" || fv.ToString() != wantMono.ToString() {
				t.Errorf("permissions font = (%s) %q, want (QFont) %q", fv.TypeName(), fv.ToString(), wantMono.ToString())
			}
		}
		if hfv := model.HeaderDataFull(permCol, qtcore.Horizontal, int(qtcore.FontRole)); hfv != nil && hfv.IsValid() {
			t.Errorf("permissions header unexpectedly overrides FontRole: %v", hfv.Value())
		}

		// Verify updated alignments on both headers and cells.
		if a := model.Index(1, sizeCol).DataFull(int(qtcore.TextAlignmentRole)).ToInt(); a&int(qtcore.AlignLeft) == 0 {
			t.Errorf("size cell alignment = %d, want AlignLeft", a)
		}
		if a := model.HeaderDataFull(sizeCol, qtcore.Horizontal, int(qtcore.TextAlignmentRole)).ToInt(); a&int(qtcore.AlignLeft) == 0 {
			t.Errorf("size header alignment = %d, want AlignLeft", a)
		}
		if a := model.Index(1, modCol).DataFull(int(qtcore.TextAlignmentRole)).ToInt(); a&int(qtcore.AlignRight) == 0 {
			t.Errorf("modified cell alignment = %d, want AlignRight", a)
		}
		if a := model.HeaderDataFull(modCol, qtcore.Horizontal, int(qtcore.TextAlignmentRole)).ToInt(); a&int(qtcore.AlignRight) == 0 {
			t.Errorf("modified header alignment = %d, want AlignRight", a)
		}
		if a := model.Index(0, permCol).DataFull(int(qtcore.TextAlignmentRole)).ToInt(); a&int(qtcore.AlignRight) == 0 {
			t.Errorf("permissions cell alignment = %d, want AlignRight", a)
		}
		if a := model.HeaderDataFull(permCol, qtcore.Horizontal, int(qtcore.TextAlignmentRole)).ToInt(); a&int(qtcore.AlignRight) == 0 {
			t.Errorf("permissions header alignment = %d, want AlignRight", a)
		}

		// Verify rendered header title pixels actually move to the left/right side
		// of the Size section when its alignment toggles.
		headerTitleCenterRatio := func(col int) float64 {
			hdr := tv.Header()
			pix := hdr.Grab()
			defer pix.Delete()
			img := pix.ToImage()
			defer img.Delete()
			x0 := hdr.SectionViewportPosition(col) + 4
			x1 := hdr.SectionViewportPosition(col) + hdr.SectionSize(col) - 4
			bg := img.PixelColor((x0+x1)/2, 2)
			minX, maxX := x1, x0
			for y := 4; y < img.Height()-4; y++ {
				for x := x0; x < x1; x++ {
					c := img.PixelColor(x, y)
					if absInt(int(c.R)-int(bg.R))+absInt(int(c.G)-int(bg.G))+absInt(int(c.B)-int(bg.B)) > 45 {
						if x < minX {
							minX = x
						}
						if x > maxX {
							maxX = x
						}
					}
				}
			}
			if maxX < minX {
				return -1
			}
			return float64((minX+maxX)/2-x0) / float64(x1-x0)
		}
		if ratio := headerTitleCenterRatio(sizeCol); ratio < 0 || ratio >= 0.45 {
			t.Errorf("left-aligned Size header title center ratio = %.2f, want in [0, 0.45)", ratio)
		}
		s.columns["size"].align.box.SetCurrentIndex(1) // Right
		if !s.apply() {
			t.Errorf("apply() failed switching size to right")
		}
		qutetest.Wait(40)
		if ratio := headerTitleCenterRatio(sizeCol); ratio <= 0.55 {
			t.Errorf("right-aligned Size header title center ratio = %.2f, want > 0.55", ratio)
		}
		s.columns["size"].align.box.SetCurrentIndex(0) // Left again
		if !s.apply() {
			t.Errorf("apply() failed restoring size to left")
		}
		qutetest.Wait(40)

		if shotPath != "" {
			_ = qute.SaveScreenshot(w.QMainWindow(), shotPath)
		}

		// Hide Size column and verify it hides while Name stays visible, then check persistence.
		s.columns["size"].shown.SetChecked(false)
		if !s.apply() {
			t.Errorf("apply() failed when hiding size")
		}
		qutetest.Wait(20)
		if !tv.IsColumnHidden(sizeCol) || tv.IsColumnHidden(nameCol) {
			t.Errorf("after hiding size: nameHidden=%v sizeHidden=%v", tv.IsColumnHidden(nameCol), tv.IsColumnHidden(sizeCol))
		}
		// Reorder Permissions before Modified, verify it persists through Settings apply and reload.
		hdr := tv.Header()
		hdr.MoveSection(hdr.VisualIndex(permCol), hdr.VisualIndex(modCol))
		qutetest.Wait(20)
		if err := w.SaveSettings(); err != nil {
			t.Errorf("SaveSettings after reorder: %v", err)
		}
		s.dlg.Delete()

		// Reopen Settings and apply without changing columns: Permissions order must be preserved.
		s2 := w.newSettingsDialog()
		if !s2.columns["permissions"].shown.IsChecked() {
			t.Errorf("reopened Settings should have permissions checked")
		}
		if !s2.apply() {
			t.Errorf("s2.apply() failed")
		}
		s2.dlg.Delete()
		w.Delete()

		saved, err := config.LoadFrom(cfgPath)
		if err != nil {
			t.Errorf("LoadFrom: %v", err)
			return
		}
		if len(saved.View.Columns) != 3 || saved.View.Columns[0] != "name" || saved.View.Columns[1] != "permissions" || saved.View.Columns[2] != "modified" {
			t.Errorf("saved columns = %v, want [name permissions modified]", saved.View.Columns)
		}
		if saved.View.ColumnAlignment("size") != config.AlignLeft ||
			saved.View.ColumnAlignment("modified") != config.AlignRight ||
			saved.View.ColumnAlignment("permissions") != config.AlignRight {
			t.Errorf("saved alignments = %+v", saved.View.ColumnAlignments)
		}

		// Reopen MainWindow and verify persisted column visibility, visual order, and alignments restore.
		w2 := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w2.Delete()
		w2.Show()
		qutetest.Wait(40)
		tv2 := w2.Tree().Widget()
		if tv2.IsColumnHidden(nameCol) || !tv2.IsColumnHidden(sizeCol) || tv2.IsColumnHidden(modCol) || tv2.IsColumnHidden(permCol) {
			t.Errorf("restored hidden state = (name:%v size:%v mod:%v perm:%v)",
				tv2.IsColumnHidden(nameCol), tv2.IsColumnHidden(sizeCol), tv2.IsColumnHidden(modCol), tv2.IsColumnHidden(permCol))
		}
		hdr2 := tv2.Header()
		if hdr2.VisualIndex(permCol) >= hdr2.VisualIndex(modCol) {
			t.Errorf("restored visual order: permissions=%d modified=%d, want permissions before modified",
				hdr2.VisualIndex(permCol), hdr2.VisualIndex(modCol))
		}
	})
}

func TestScreenshot(t *testing.T) {
	shotPath := os.Getenv("SCOUT_SCREENSHOT")
	if shotPath == "" {
		t.Skip("set SCOUT_SCREENSHOT to generate docs/screenshot.png")
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", ".."))
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	cfg := config.Default()
	cfg.Window.Width = 1080
	cfg.Window.Height = 680
	cfg.Window.SidebarWidth = 210
	cfg.UI.Theme = config.ThemeSystem
	if err := config.SaveTo(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	qutetest.Run(t, func() {
		attachKIO()
		defer applyTheme(config.ThemeSystem)

		w := NewWindow(Options{
			StartURL:   repoRoot,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()
		w.QMainWindow().ActivateWindow()

		if !waitUntil(func() bool { return w.Tree().RowCount() >= 4 }, 5*time.Second) {
			t.Fatalf("directory did not load (rows=%d)", w.Tree().RowCount())
		}

		// Expand internal/ so the screenshot showcases the expandable tree list view.
		tv := w.Tree().Widget()
		model := tv.Model()
		for row := 0; row < model.RowCount(); row++ {
			idx := model.Index(row, 0)
			if name, _ := idx.Data().Value().(string); name == "internal" {
				tv.Expand(idx)
				waitUntil(func() bool { return model.RowCountFull(idx) >= 5 }, 5*time.Second)
				break
			}
		}
		waitUntil(func() bool { return w.activePane.hasFreeSpace }, 2*time.Second)
		qutetest.Wait(80)

		if err := qute.SaveScreenshot(w.QMainWindow(), shotPath); err != nil {
			t.Fatalf("SaveScreenshot: %v", err)
		}
	})
}

func TestWindowTitle(t *testing.T) {
	cases := map[string]string{
		"file:///usr/share/doc":  "doc",
		"file:///":               "/",
		"trash:/":                "trash:/",
		"trash:/old/folder":      "folder",
		"sftp://host/srv/scout":  "scout",
		"sftp://host/":           "sftp://host/",
		"":                       "Scout",
	}
	for raw, want := range cases {
		if got := windowTitle(raw); got != want {
			t.Errorf("windowTitle(%q) = %q, want %q", raw, got, want)
		}
	}
}

func findObjectByName(root *qtcore.QObject, name string) *qtcore.QObject {
	if root == nil {
		return nil
	}
	if root.ObjectName() == name {
		return root
	}
	for _, c := range root.Children() {
		if found := findObjectByName(c, name); found != nil {
			return found
		}
	}
	return nil
}

func TestSettingsActionsTabButtonsAndAtomicApply(t *testing.T) {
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

		s := w.newSettingsDialog()
		defer s.dlg.Delete()

		editBtn := qtwidgets.QPushButtonCast(findObjectByName(s.dlg.AsQObject(), "settingsActionEdit"))
		removeBtn := qtwidgets.QPushButtonCast(findObjectByName(s.dlg.AsQObject(), "settingsActionRemove"))
		upBtn := qtwidgets.QPushButtonCast(findObjectByName(s.dlg.AsQObject(), "settingsActionUp"))
		downBtn := qtwidgets.QPushButtonCast(findObjectByName(s.dlg.AsQObject(), "settingsActionDown"))
		if editBtn == nil || removeBtn == nil || upBtn == nil || downBtn == nil {
			t.Fatalf("missing Actions tab buttons")
		}

		// Initially no row selected -> row action buttons disabled.
		if editBtn.IsEnabled() || removeBtn.IsEnabled() || upBtn.IsEnabled() || downBtn.IsEnabled() {
			t.Errorf("expected all row buttons disabled with no selection")
		}

		// Add actions and refresh selecting row 1: buttons must stay enabled (CurrentRow + selection synced).
		s.customActions = []config.CustomAction{
			{Name: "First", Command: "echo 1", Target: config.CustomActionAll},
			{Name: "Second", Command: "echo 2", Target: config.CustomActionFiles},
			{Name: "Third", Command: "echo 3", Target: config.CustomActionFolders},
		}
		s.refreshActions(1)
		if !editBtn.IsEnabled() || !removeBtn.IsEnabled() || !upBtn.IsEnabled() || !downBtn.IsEnabled() {
			t.Errorf("row 1 selected: expected edit/remove/up/down all enabled (edit=%v rm=%v up=%v down=%v)",
				editBtn.IsEnabled(), removeBtn.IsEnabled(), upBtn.IsEnabled(), downBtn.IsEnabled())
		}

		// Clicking Move Up moves "Second" to row 0, disables Move Up, keeps Edit/Remove/Down enabled.
		qutetest.Click(upBtn)
		if s.customActions[0].Name != "Second" {
			t.Errorf("after Move Up: row 0 = %q, want Second", s.customActions[0].Name)
		}
		if upBtn.IsEnabled() || !downBtn.IsEnabled() || !editBtn.IsEnabled() || !removeBtn.IsEnabled() {
			t.Errorf("at row 0: up=%v down=%v edit=%v rm=%v, want false/true/true/true",
				upBtn.IsEnabled(), downBtn.IsEnabled(), editBtn.IsEnabled(), removeBtn.IsEnabled())
		}

		// Clicking Move Down moves "Second" back to row 1.
		qutetest.Click(downBtn)
		if s.customActions[1].Name != "Second" {
			t.Errorf("after Move Down: row 1 = %q, want Second", s.customActions[1].Name)
		}

		// Clicking Remove deletes row 1 ("Second") and keeps next row ("Third") selected & actionable.
		qutetest.Click(removeBtn)
		if len(s.customActions) != 2 || s.customActions[1].Name != "Third" {
			t.Errorf("after Remove: customActions = %+v", s.customActions)
		}
		if !editBtn.IsEnabled() || !removeBtn.IsEnabled() || !upBtn.IsEnabled() || downBtn.IsEnabled() {
			t.Errorf("after Remove at last row: edit=%v rm=%v up=%v down=%v",
				editBtn.IsEnabled(), removeBtn.IsEnabled(), upBtn.IsEnabled(), downBtn.IsEnabled())
		}

		// Clearing date format and applying resets both config and fmtInput to DefaultDateFormat.
		s.dateFormatInput.SetText("   ")
		if !s.apply() {
			t.Fatalf("s.apply() failed unexpectedly")
		}
		if got := s.dateFormatInput.Text(); got != config.DefaultDateFormat {
			t.Errorf("dateFormatInput after blank apply = %q, want %q", got, config.DefaultDateFormat)
		}

		// Preserving extra unmanaged columns ("type") across Settings apply.
		w.cfg.View.Columns = []string{"name", "type", "size", "modified", "permissions"}
		w.activePane.fileTree.ApplyViewPrefs(w.cfg.View)
		s2 := w.newSettingsDialog()
		defer s2.dlg.Delete()
		if !s2.apply() {
			t.Fatalf("s2.apply() failed")
		}
		foundType := false
		for _, c := range w.cfg.View.Columns {
			if c == "type" {
				foundType = true
			}
		}
		if !foundType {
			t.Errorf("Settings apply dropped unmanaged 'type' column: %v", w.cfg.View.Columns)
		}
	})
}

func TestWindowHistoryCorruptedConfigAndDoubleDelete(t *testing.T) {
	root := makeFixtureDir(t)
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")

	// Corrupted settings.json must NOT be silently overwritten on SaveSettings().
	corruptPath := filepath.Join(t.TempDir(), "corrupt.json")
	corruptBody := "{not valid json"
	if err := os.WriteFile(corruptPath, []byte(corruptBody), 0o644); err != nil {
		t.Fatal(err)
	}

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: corruptPath,
		})
		w.Show()

		if err := w.SaveSettings(); err != nil {
			t.Errorf("SaveSettings on corrupted load = %v", err)
		}
		after, _ := os.ReadFile(corruptPath)
		if string(after) != corruptBody {
			t.Errorf("corrupted settings.json was silently overwritten: %q", string(after))
		}

		// History boundary & forward truncation checks.
		if w.GoBack() {
			t.Errorf("GoBack() at start should return false")
		}
		if w.GoForward() {
			t.Errorf("GoForward() at end should return false")
		}
		w.Navigate(alpha)
		if !w.GoBack() || w.CurrentURL() != bridge.NormalizeLocationURL(root) {
			t.Errorf("GoBack() failed: current=%q", w.CurrentURL())
		}
		// Navigating to beta from root truncates alpha from forward history.
		w.Navigate(beta)
		if w.GoForward() {
			t.Errorf("GoForward() should be false after navigating to new branch")
		}

		// Navigating while search bar is open hides the search bar;
		// navigating to the same URL while in search mode closes search.
		w.Navigate(root)
		w.activePane.toggleSearch()
		w.activePane.searchInput.SetText("readme")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchView.RowCount() == 1 }, 5*time.Second) {
			t.Fatalf("search did not activate (active=%v rows=%d)", w.activePane.searchActive, w.activePane.searchView.RowCount())
		}
		w.Navigate(root)
		if w.activePane.searchActive || w.activePane.searchBar.IsVisible() {
			t.Errorf("Navigate(currentURL) while searching should close search (active=%v visible=%v)",
				w.activePane.searchActive, w.activePane.searchBar.IsVisible())
		}

		w.activePane.toggleSearch()
		w.activePane.searchInput.SetText("readme")
		qutetest.Wait(20)
		w.Navigate(alpha)
		if w.activePane.searchActive || w.activePane.searchBar.IsVisible() {
			t.Errorf("Navigate(otherURL) while searching should close & hide search bar (active=%v visible=%v)",
				w.activePane.searchActive, w.activePane.searchBar.IsVisible())
		}

		// Calling Delete() twice must be idempotent and never panic on dead timers.
		w.Delete()
		w.Delete()
	})
}

func TestWindowExternalDeviceRedirectionAndPlacesErrors(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	if !isSameSchemeOpaqueRedirect("mtp:udi=/org/kde/solid/udev/sys/devices/usb1/1-1", "mtp:/Pixel%208") {
		t.Errorf("expected same-scheme opaque redirect for mtp:udi -> mtp:/Pixel%%208")
	}
	if isSameSchemeOpaqueRedirect("file:///tmp/a", "file:///tmp/b") {
		t.Errorf("hierarchical file:// redirect should not be treated as opaque redirect")
	}

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		udi := "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1"
		w.activePane.pushHistory(udi)
		w.activePane.loadedURL = udi
		w.win.SetWindowTitle(windowTitle(udi))
		w.activePane.pathBar.SetURL(udi)
		w.updateNavButtons()
		if w.acts["up"].IsEnabled() {
			t.Errorf("Up action should be disabled for opaque UDI URL before redirect")
		}

		// Simulate kio_mtp redirecting the Solid UDI URL to the device's friendly MTP path.
		w.activePane.handleRedirect(udi, "mtp:/Pixel 8/")
		if w.CurrentURL() != "mtp:/Pixel%208" {
			t.Errorf("CurrentURL after redirect = %q, want mtp:/Pixel%%208", w.CurrentURL())
		}
		if got := w.win.WindowTitle(); got != "Pixel 8" {
			t.Errorf("WindowTitle after redirect = %q, want Pixel 8", got)
		}
		if !w.acts["up"].IsEnabled() {
			t.Errorf("Up action should be enabled after redirect to mtp:/Pixel%%208")
		}
		if len(w.activePane.history) != 2 || w.activePane.history[w.activePane.histIndex] != "mtp:/Pixel%208" {
			t.Errorf("history after redirect = %v (idx=%d)", w.activePane.history, w.activePane.histIndex)
		}

		// Re-activating the same MTP UDI while already on mtp:/Pixel%208 collapses the duplicate history entry.
		w.activePane.pushHistory(udi)
		w.activePane.loadedURL = udi
		w.activePane.handleRedirect(udi, "mtp:/Pixel 8/")
		if len(w.activePane.history) != 2 || w.activePane.histIndex != 1 {
			t.Errorf("duplicate redirect history not collapsed: history=%v idx=%d", w.activePane.history, w.activePane.histIndex)
		}

		// Places model mount/unmount errors surface in the status bar.
		w.placesMod.EmitErrorMessage("Could not mount USB Drive")
		if got := w.win.StatusBar().CurrentMessage(); got != "Could not mount USB Drive" {
			t.Errorf("StatusBar message after places error = %q, want %q", got, "Could not mount USB Drive")
		}
	})
}

func TestStatusBarSingleAndMultipleSelection(t *testing.T) {
	root := makeFixtureDir(t)
	longName := strings.Repeat("very-long-filename-", 10) + ".txt"
	if err := os.WriteFile(filepath.Join(root, longName), []byte("long"), 0o644); err != nil {
		t.Fatal(err)
	}
	htmlName := "<b>note.txt"
	if err := os.WriteFile(filepath.Join(root, htmlName), []byte("tag"), 0o644); err != nil {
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

		if !waitUntil(func() bool { return w.Tree().RowCount() == 5 }, 5*time.Second) {
			t.Fatalf("expected 5 rows, got %d", w.Tree().RowCount())
		}
		qutetest.Wait(20)

		if got := w.statusLeft.Text(); got != "5 items" {
			t.Errorf("initial statusLeft = %q, want %q", got, "5 items")
		}
		if got := w.statusLeft.TextFormat(); got != qtcore.PlainText {
			t.Errorf("statusLeft TextFormat = %v, want PlainText", got)
		}

		tv := w.Tree().Widget()
		model := tv.Model()
		sel := tv.SelectionModel()

		findRow := func(name string) *qtcore.QModelIndex {
			for row := 0; row < model.RowCount(); row++ {
				idx := model.Index(row, 0)
				if got, _ := idx.Data().Value().(string); got == name {
					return idx
				}
			}
			t.Fatalf("row %q not found", name)
			return nil
		}

		// Selecting a single regular file shows only its full filename (no size).
		readmeIdx := findRow("readme.md")
		sel.Select(readmeIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "readme.md" {
			t.Errorf("single file statusLeft = %q, want %q", got, "readme.md")
		}

		// Selecting a very long filename shows the full name without widening the window.
		widthBefore := w.QMainWindow().Width()
		longIdx := findRow(longName)
		sel.Select(longIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(30)
		if got := w.statusLeft.Text(); got != longName {
			t.Errorf("long filename statusLeft = %q, want %q", got, longName)
		}
		if gotW := w.QMainWindow().Width(); gotW != widthBefore {
			t.Errorf("window width changed from %d to %d after selecting long filename", widthBefore, gotW)
		}

		// Selecting a filename containing HTML-like markup keeps plain text verbatim.
		htmlIdx := findRow(htmlName)
		sel.Select(htmlIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != htmlName {
			t.Errorf("html filename statusLeft = %q, want %q", got, htmlName)
		}

		// Selecting a single folder shows its full name.
		alphaIdx := findRow("alpha")
		sel.Select(alphaIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "alpha" {
			t.Errorf("single folder statusLeft = %q, want %q", got, "alpha")
		}

		// Selecting a single nested file inside an expanded folder shows its filename.
		tv.Expand(alphaIdx)
		if !waitUntil(func() bool { return model.RowCountFull(alphaIdx) == 2 }, 5*time.Second) {
			t.Fatalf("expected 2 children in alpha, got %d", model.RowCountFull(alphaIdx))
		}
		var insideIdx *qtcore.QModelIndex
		for r := 0; r < model.RowCountFull(alphaIdx); r++ {
			idx := model.IndexFull(r, 0, alphaIdx)
			if name, _ := idx.Data().Value().(string); name == "inside.txt" {
				insideIdx = idx
				break
			}
		}
		if insideIdx == nil {
			t.Fatalf("inside.txt not found under alpha")
		}
		sel.Select(insideIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "inside.txt" {
			t.Errorf("nested file statusLeft = %q, want %q", got, "inside.txt")
		}

		// Selecting multiple files keeps the existing item/selection count + total size format.
		sel.Select(readmeIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		sel.Select(htmlIdx, qtcore.QItemSelectionModelSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "5 items — 2 selected (19 B)" {
			t.Errorf("multi-file statusLeft = %q, want %q", got, "5 items — 2 selected (19 B)")
		}

		// Selecting multiple folders keeps the existing item/selection count without size.
		betaIdx := findRow("beta")
		sel.Select(alphaIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		sel.Select(betaIdx, qtcore.QItemSelectionModelSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "5 items — 2 selected" {
			t.Errorf("multi-folder statusLeft = %q, want %q", got, "5 items — 2 selected")
		}

		// Clearing selection restores the plain item count.
		tv.ClearSelection()
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "5 items" {
			t.Errorf("cleared selection statusLeft = %q, want %q", got, "5 items")
		}

		// Search results view follows the same single vs multiple selection rule.
		w.runAction("search")
		w.activePane.searchInput.SetText(".txt")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 4 }, 3*time.Second) {
			t.Fatalf("expected 4 .txt search results, got active=%v done=%v rows=%d",
				w.activePane.searchActive, w.activePane.searchProg.Done, w.activePane.searchView.RowCount())
		}
		if got := w.statusLeft.Text(); got != "4 matches" {
			t.Errorf("search no-selection statusLeft = %q, want %q", got, "4 matches")
		}

		sv := w.activePane.searchView.Widget()
		sSel := sv.SelectionModel()
		sMod := sv.Model()

		findSearchRow := func(name string) int {
			for r := 0; r < w.activePane.searchView.RowCount(); r++ {
				if res, ok := w.activePane.searchView.ResultAt(r); ok && res.Name == name {
					return r
				}
			}
			t.Fatalf("search result %q not found", name)
			return -1
		}

		deepRow := findSearchRow("deep.txt")
		insideRow := findSearchRow("inside.txt")
		sSel.Select(sMod.Index(deepRow, 0), qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "deep.txt" {
			t.Errorf("search single-file statusLeft = %q, want %q", got, "deep.txt")
		}

		sSel.Select(sMod.Index(insideRow, 0), qtcore.QItemSelectionModelSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "4 matches — 2 selected (16 B)" {
			t.Errorf("search multi-file statusLeft = %q, want %q", got, "4 matches — 2 selected (16 B)")
		}

		// Search single-folder selection shows the folder name without a size suffix.
		w.activePane.searchInput.SetText("beta")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchProg.Done && w.activePane.searchView.RowCount() == 1 }, 3*time.Second) {
			t.Fatalf("expected 1 search result for beta, got %d", w.activePane.searchView.RowCount())
		}
		sSel.Select(sMod.Index(0, 0), qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
		qutetest.Wait(20)
		if got := w.statusLeft.Text(); got != "beta" {
			t.Errorf("search single-folder statusLeft = %q, want %q", got, "beta")
		}
	})
}
