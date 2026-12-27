package app

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"unsafe"

	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/desktop"
	"github.com/nomad-software/scout/internal/icons"
	"github.com/nomad-software/scout/internal/ops"
	"github.com/nomad-software/scout/internal/pathbar"
	"github.com/nomad-software/scout/internal/search"
	"github.com/nomad-software/scout/internal/tree"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiofilewidgets"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
)

// Options configures a new MainWindow.
type Options struct {
	StartURL   string
	ConfigPath string
}

// MainWindow owns the top-level scout window and coordinates the toolbar,
// full-path URL bar, Places sidebar, expandable tree view, inline search bar,
// status bar, Settings dialog, and JSON config persistence.
type MainWindow struct {
	win             *qtwidgets.QMainWindow
	toolbar         *qtwidgets.QToolBar
	acts            map[string]*qtgui.QAction
	shortcuts       map[string]*qtgui.QShortcut
	searchShortcuts map[string]*qtgui.QShortcut
	splitter        *qtwidgets.QSplitter
	pathBar         *pathbar.PathBar
	placesMod       *kiofilewidgets.KFilePlacesModel
	placesView      *kiofilewidgets.KFilePlacesView
	rightStack      *qtwidgets.QStackedWidget
	fileTree        *tree.FileTree
	searchView      *searchResultsView

	searchBar    *qtwidgets.QWidget
	searchInput  *qtwidgets.QLineEdit
	searchTimer  *qtcore.QTimer
	searchCancel context.CancelFunc
	searchGen    uint64
	searchActive bool
	searchProg   search.Progress

	statusLeft  *qtwidgets.QLabel
	statusRight *qtwidgets.QLabel

	cfgPath        string
	cfg            config.Settings
	cfgLoadFailed  bool
	saveTimer      *qtcore.QTimer
	undoDisconnect func()
	ready          bool
	loadedURL      string
	history        []string
	histIndex      int
	freeSpaceID    uint64
	freeSpaceAvail uint64
	hasFreeSpace   bool
}

// NewWindow creates and wires the main file manager window.
func NewWindow(opts Options) *MainWindow {
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		if p, err := config.DefaultPath(); err == nil {
			cfgPath = p
		}
	}
	cfg := config.Default()
	cfgLoadFailed := false
	if cfgPath != "" {
		loaded, err := config.LoadFrom(cfgPath)
		if err != nil {
			cfgLoadFailed = true
			fmt.Fprintln(os.Stderr, "scout: could not load settings:", err)
		} else {
			cfg = loaded
		}
	}

	rememberSystemStyle()
	if cfg.UI.Theme != config.ThemeSystem {
		applyTheme(cfg.UI.Theme)
	}

	// Query KIO protocols early so opaque device URLs passed on startup
	// (e.g. "mtp:udi=...") are recognized during startURL normalization.
	schemes := bridge.SupportedSchemes()

	startURL := bridge.NormalizeLocationURL(opts.StartURL)
	if startURL == "" || bridge.IsExcludedScheme(startURL) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			home = "/"
		}
		startURL = bridge.NormalizeLocationURL(home)
	}

	win := qtwidgets.NewQMainWindow(nil)
	win.SetObjectName("scoutMainWindow")
	win.SetWindowTitle(windowTitle(startURL))
	icon := appIcon()
	win.SetWindowIcon(icon)
	// Dialogs inherit their window icon from the application.
	qtgui.QGuiApplicationSetWindowIcon(icon)
	icon.Delete()
	win.SetMinimumSize(config.MinWindowWidth, config.MinWindowHeight)

	w := &MainWindow{
		win:             win,
		acts:            make(map[string]*qtgui.QAction),
		shortcuts:       make(map[string]*qtgui.QShortcut),
		searchShortcuts: make(map[string]*qtgui.QShortcut),
		cfgPath:         cfgPath,
		cfg:             cfg,
		cfgLoadFailed:   cfgLoadFailed,
	}

	// Debounced timer for persisting window geometry / splitter / view prefs.
	w.saveTimer = qtcore.NewQTimer(win)
	w.saveTimer.SetSingleShot(true)
	w.saveTimer.SetInterval(350)
	w.saveTimer.OnTimeout(func() {
		_ = w.SaveSettings()
	})

	// Short debounce timer for recursive search as the user types.
	w.searchTimer = qtcore.NewQTimer(win)
	w.searchTimer.SetSingleShot(true)
	w.searchTimer.SetInterval(60)
	w.searchTimer.OnTimeout(func() {
		w.startRecursiveSearch()
	})

	w.makeActions()

	central := qtwidgets.NewQWidget(win)
	central.SetObjectName("centralContainer")
	rootLayout := qtwidgets.NewQVBoxLayout(central)
	rootLayout.SetContentsMargins(qtcore.QMargins{})
	rootLayout.SetSpacing(0)

	// Main toolbar placed inside the central container.
	w.toolbar = w.makeToolbar(central)
	w.toolbar.SetVisible(cfg.UI.ShowToolbar)
	rootLayout.AddWidget(w.toolbar)

	// Places model for the Places sidebar (recent schemes excluded).
	w.placesMod = kiofilewidgets.NewKFilePlacesModel(win.Ptr())
	w.placesMod.SetSupportedSchemes(schemes)

	// Main splitter: Places sidebar | Right pane (path bar + search bar + expandable tree).
	w.splitter = qtwidgets.NewQSplitterWithOrientation(qtcore.Horizontal, central)
	w.splitter.SetObjectName("mainSplitter")
	w.splitter.SetChildrenCollapsible(false)

	w.placesView = kiofilewidgets.NewKFilePlacesView(w.splitter.Ptr())
	w.placesView.SetModel(w.placesMod.Ptr())
	w.placesView.SetAutoResizeItemsEnabled(false)
	w.placesView.SetDropOnPlaceEnabled(true)
	placesItemView := qtwidgets.QAbstractItemViewFromPtr(w.placesView.Ptr(), qtcore.Borrowed)
	placesItemView.SetIconSize(qtcore.QSize{Width: 22, Height: 22})
	suppressTooltips(placesItemView, placesItemView, placesItemView.Viewport())
	placesWidget := bridge.Widget(w.placesView.Ptr())
	placesWidget.SetObjectName("placesView")
	placesWidget.SetMinimumWidth(config.MinSidebarWidth)
	w.splitter.AddWidget(placesWidget)

	rightPane := qtwidgets.NewQWidget(w.splitter)
	rightPane.SetObjectName("rightPane")
	rightLayout := qtwidgets.NewQVBoxLayout(rightPane)
	rightLayout.SetContentsMargins(qtcore.QMargins{})
	rightLayout.SetSpacing(0)

	// Path bar sits above the file tree (not above the Places sidebar).
	pathBarRow := w.buildPathBar(rightPane)
	rightLayout.AddWidget(pathBarRow)

	w.searchBar = w.buildSearchBar(rightPane)
	w.searchBar.SetVisible(false)
	rightLayout.AddWidget(w.searchBar)

	w.rightStack = qtwidgets.NewQStackedWidget(rightPane)
	w.rightStack.SetObjectName("rightStack")
	w.fileTree = tree.New(w.rightStack, cfg.View)
	w.fileTree.SetMainWindow(win.Ptr())
	w.searchView = newSearchResultsView(w.rightStack, cfg.View)
	w.rightStack.AddWidget(w.fileTree.Widget())
	w.rightStack.AddWidget(w.searchView.Widget())
	rightLayout.AddWidgetFull(w.rightStack, 1, 0)
	w.splitter.AddWidget(rightPane)

	w.splitter.SetStretchFactor(0, 0)
	w.splitter.SetStretchFactor(1, 1)
	rootLayout.AddWidgetFull(w.splitter, 1, 0)

	win.SetCentralWidget(central)

	// Status bar: item/selection summary on left, free space on right.
	sb := win.StatusBar()
	sb.SetObjectName("statusBar")
	sb.SetContentsMargins(qtcore.QMargins{Left: 4, Top: 2, Right: 4, Bottom: 2})
	w.statusLeft = qtwidgets.NewQLabel(sb)
	w.statusLeft.SetObjectName("statusItemsLabel")
	w.statusLeft.SetTextFormat(qtcore.PlainText)
	w.statusLeft.SetSizePolicies(qtwidgets.QSizePolicyIgnored, qtwidgets.QSizePolicyPreferred)
	w.statusLeft.SetContentsMargins(qtcore.QMargins{Left: 6, Top: 2, Right: 6, Bottom: 2})
	w.statusLeft.OverridePaintEvent(func(super func(*qtgui.QPaintEvent), ev *qtgui.QPaintEvent) {
		text := w.statusLeft.Text()
		cr := w.statusLeft.ContentsRect()
		if text == "" || cr.Width <= 0 {
			super(ev)
			return
		}
		fm := w.statusLeft.FontMetrics()
		defer fm.Delete()
		if fm.HorizontalAdvance(text) <= cr.Width {
			super(ev)
			return
		}
		elided := fm.ElidedText(text, qtcore.ElideMiddle, cr.Width)
		qtgui.PaintOn(w.statusLeft, func(p *qtgui.QPainter) {
			pal := w.statusLeft.Palette()
			defer pal.Delete()
			w.statusLeft.Style().DrawItemTextFull(
				p,
				cr,
				int(w.statusLeft.Alignment()),
				pal,
				w.statusLeft.IsEnabled(),
				elided,
				w.statusLeft.ForegroundRole(),
			)
		})
	})
	sb.AddWidgetFull(w.statusLeft, 1)

	w.statusRight = qtwidgets.NewQLabel(sb)
	w.statusRight.SetObjectName("statusFreeSpaceLabel")
	w.statusRight.SetContentsMargins(qtcore.QMargins{Left: 6, Top: 2, Right: 6, Bottom: 2})
	sb.AddPermanentWidget(w.statusRight)

	// Apply saved window size and splitter width.
	win.Resize(cfg.Window.Width, cfg.Window.Height)
	rightWidth := cfg.Window.Width - cfg.Window.SidebarWidth
	if rightWidth < 200 {
		rightWidth = 200
	}
	w.splitter.SetSizes([]int{cfg.Window.SidebarWidth, rightWidth})

	w.wireSignals()
	w.wireShortcuts()
	ops.InitUndo(win.Ptr())

	w.ready = true
	w.history = []string{startURL}
	w.histIndex = 0
	w.loadLocation(startURL)
	return w
}

// QMainWindow returns the underlying Qt main window.
func (w *MainWindow) QMainWindow() *qtwidgets.QMainWindow {
	return w.win
}

// Show displays the main window.
func (w *MainWindow) Show() {
	w.win.Show()
}

// Delete destroys the main window and all parented child widgets/models.
func (w *MainWindow) Delete() {
	w.cancelSearch()
	if w.saveTimer != nil && w.saveTimer.Alive() {
		w.saveTimer.Stop()
	}
	w.disconnectUndo()
	if w.searchView != nil {
		w.searchView.Cleanup()
	}
	if w.win != nil && w.win.Alive() {
		w.win.Delete()
	}
}

func (w *MainWindow) disconnectUndo() {
	if w.undoDisconnect != nil {
		w.undoDisconnect()
		w.undoDisconnect = nil
	}
}

func (w *MainWindow) focusActiveView() {
	if w.searchActive && w.searchView != nil && w.searchView.Widget().Alive() {
		w.searchView.Widget().SetFocus()
		return
	}
	if w.fileTree != nil && w.fileTree.Widget().Alive() {
		w.fileTree.Widget().SetFocus()
	}
}

// Tree returns the expandable FileTree component.
func (w *MainWindow) Tree() *tree.FileTree {
	return w.fileTree
}

// CurrentURL returns the currently loaded directory URL.
func (w *MainWindow) CurrentURL() string {
	return w.loadedURL
}

// Navigate navigates to rawURL (local path or KIO URL), pushing it onto
// navigation history and updating the full-path bar, Places highlight, and tree.
func (w *MainWindow) Navigate(rawURL string) {
	u := bridge.NormalizeLocationURL(rawURL)
	if u == "" || bridge.IsExcludedScheme(u) {
		return
	}
	if u == w.loadedURL {
		if w.searchActive {
			w.closeSearch()
		}
		return
	}
	w.pushHistory(u)
	w.loadLocation(u)
}

// GoBack navigates one step backward in history.
func (w *MainWindow) GoBack() bool {
	if w.histIndex <= 0 {
		return false
	}
	w.histIndex--
	w.loadLocation(w.history[w.histIndex])
	return true
}

// GoForward navigates one step forward in history.
func (w *MainWindow) GoForward() bool {
	if w.histIndex+1 >= len(w.history) {
		return false
	}
	w.histIndex++
	w.loadLocation(w.history[w.histIndex])
	return true
}

// GoUp navigates to the parent directory.
func (w *MainWindow) GoUp() bool {
	if !hasParentURL(w.loadedURL) {
		return false
	}
	parent := bridge.NormalizeLocationURL(kiocore.UpUrl(w.loadedURL))
	if parent == "" || parent == w.loadedURL {
		return false
	}
	w.Navigate(parent)
	return true
}

func (w *MainWindow) pushHistory(u string) {
	if w.histIndex >= 0 && w.histIndex < len(w.history)-1 {
		w.history = w.history[:w.histIndex+1]
	}
	w.history = append(w.history, u)
	w.histIndex = len(w.history) - 1
}

// SaveSettings snapshots current window size, sidebar width, and view preferences
// and writes them to the JSON settings file.
func (w *MainWindow) SaveSettings() error {
	if w.cfgPath == "" || w.cfgLoadFailed {
		return nil
	}
	w.captureSettings()
	return config.SaveTo(w.cfgPath, w.cfg)
}

func (w *MainWindow) buildPathBar(parent *qtwidgets.QWidget) *qtwidgets.QWidget {
	bar := qtwidgets.NewQWidget(parent)
	bar.SetObjectName("pathBar")
	lay := qtwidgets.NewQHBoxLayout(bar)
	lay.SetContentsMargins(qtcore.QMargins{Left: 6, Top: 4, Right: 6, Bottom: 4})
	lay.SetSpacing(0)

	editIcon := toolbarIcon(icons.Edit)
	defer editIcon.Delete()
	w.pathBar = pathbar.New(bar, editIcon)
	lay.AddWidgetFull(w.pathBar.Widget(), 1, 0)
	return bar
}

func (w *MainWindow) buildSearchBar(parent *qtwidgets.QWidget) *qtwidgets.QWidget {
	bar := qtwidgets.NewQWidget(parent)
	bar.SetObjectName("searchBar")
	lay := qtwidgets.NewQHBoxLayout(bar)
	lay.SetContentsMargins(qtcore.QMargins{Left: 6, Top: 4, Right: 6, Bottom: 4})
	lay.SetSpacing(6)

	w.searchInput = qtwidgets.NewQLineEdit(bar)
	w.searchInput.SetObjectName("searchInput")
	w.searchInput.SetPlaceholderText("Search files recursively…")
	w.searchInput.SetClearButtonEnabled(true)
	w.searchInput.OnTextChanged(func(text string) {
		w.onSearchTextChanged(text)
	})
	w.searchInput.OverrideKeyPressEvent(func(super func(*qtgui.QKeyEvent), e *qtgui.QKeyEvent) {
		switch qtcore.Key(e.Key()) {
		case qtcore.Key_Escape:
			w.closeSearch()
			return
		case qtcore.Key_Down, qtcore.Key_Return, qtcore.Key_Enter:
			if w.searchActive {
				w.searchView.FocusFirstItem()
			} else {
				w.fileTree.FocusFirstItem()
			}
			return
		}
		super(e)
	})

	closeBtn := qtwidgets.NewQToolButton(bar)
	closeBtn.SetObjectName("searchCloseButton")
	closeBtn.SetText("×")
	closeBtn.SetAutoRaise(true)
	closeBtn.OnClicked(func(bool) { w.closeSearch() })

	lay.AddWidgetFull(w.searchInput, 1, 0)
	lay.AddWidget(closeBtn)
	return bar
}

func (w *MainWindow) toggleSearch() {
	if w.searchBar.IsVisible() {
		w.closeSearch()
		return
	}
	w.searchBar.SetVisible(true)
	w.searchInput.SetFocus()
	w.searchInput.SelectAll()
}

func (w *MainWindow) closeSearch() {
	w.stopRecursiveSearch()
	if !w.searchBar.IsVisible() {
		return
	}
	w.searchInput.Clear()
	w.searchBar.SetVisible(false)
	w.fileTree.Widget().SetFocus()
}

func (w *MainWindow) onSearchTextChanged(text string) {
	query := strings.TrimSpace(text)
	if query == "" {
		w.stopRecursiveSearch()
		w.fileTree.SetFilter("")
		return
	}
	if _, ok := bridge.LocalPath(w.loadedURL); ok {
		w.fileTree.SetFilter("")
		w.searchActive = true
		w.rightStack.SetCurrentWidget(w.searchView.Widget())
		w.cancelSearch()
		w.searchView.SetResults(nil)
		w.searchProg = search.Progress{Done: false}
		w.updateSearchStatus()
		w.searchTimer.Start()
		return
	}
	// Fallback for non-local KIO locations (e.g. trash:/, sftp://).
	w.stopRecursiveSearch()
	w.fileTree.SetFilter(text)
}

func (w *MainWindow) cancelSearch() {
	if w.searchTimer != nil && w.searchTimer.Alive() {
		w.searchTimer.Stop()
	}
	w.searchGen++
	if w.searchCancel != nil {
		w.searchCancel()
		w.searchCancel = nil
	}
}

func (w *MainWindow) stopRecursiveSearch() {
	w.cancelSearch()
	wasActive := w.searchActive
	w.searchActive = false
	w.searchProg = search.Progress{}
	if w.searchView != nil {
		w.searchView.SetResults(nil)
	}
	if w.rightStack != nil && w.fileTree != nil {
		w.rightStack.SetCurrentWidget(w.fileTree.Widget())
	}
	if wasActive && w.fileTree != nil {
		w.updateStatus(w.fileTree.Status())
	}
}

func (w *MainWindow) startRecursiveSearch() {
	if !w.searchActive || !w.win.Alive() {
		return
	}
	query := strings.TrimSpace(w.searchInput.Text())
	rootDir, ok := bridge.LocalPath(w.loadedURL)
	if !ok || query == "" {
		return
	}

	w.cancelSearch()
	gen := w.searchGen
	ctx, cancel := context.WithCancel(context.Background())
	w.searchCancel = cancel

	opts := search.Options{
		RootDir:    rootDir,
		Query:      query,
		ShowHidden: w.fileTree.ShowHidden(),
		MaxDepth:   w.cfg.Search.MaxDepth,
	}

	go func() {
		defer cancel()
		search.Walk(ctx, opts, func(p search.Progress) {
			qute.Post(func() {
				if gen != w.searchGen || !w.win.Alive() || !w.searchActive {
					return
				}
				w.searchProg = p
				w.searchView.SetResults(p.Results)
				w.updateSearchStatus()
			})
		})
	}()
}

func (w *MainWindow) updateSearchStatus() {
	if !w.win.Alive() || !w.statusLeft.Alive() || !w.searchActive {
		return
	}
	w.statusLeft.SetText(w.searchView.statusSummary(w.searchProg, w.cfg.View.SizeFormat))
}

func (w *MainWindow) runAction(id string) {
	switch id {
	case "back":
		w.GoBack()
	case "forward":
		w.GoForward()
	case "up":
		w.GoUp()
	case "new":
		w.promptNewFolder()
	case "search":
		w.toggleSearch()
	case "settings":
		w.showSettings()
	case "quit":
		w.win.Close()
	}
}

func (w *MainWindow) promptName(title, label string) (string, bool) {
	dlg := qtwidgets.NewQDialog(w.win)
	defer func() {
		if dlg.Alive() {
			dlg.DeleteLater()
		}
		w.focusActiveView()
	}()
	dlg.SetWindowTitle(title)
	dlg.SetMinimumWidth(420)

	lay := qtwidgets.NewQVBoxLayout(dlg)
	lay.SetContentsMargins(qtcore.QMargins{Left: 14, Top: 14, Right: 14, Bottom: 14})
	lay.SetSpacing(10)

	lbl := qtwidgets.NewQLabelWithText(label, dlg)
	lay.AddWidget(lbl)

	input := qtwidgets.NewQLineEdit(dlg)
	lay.AddWidget(input)

	buttons := qtwidgets.NewQDialogButtonBoxWithStandardButton(
		qtwidgets.QDialogButtonBoxOk|qtwidgets.QDialogButtonBoxCancel,
		dlg,
	)
	okBtn := buttons.Button(qtwidgets.QDialogButtonBoxOk)
	okBtn.SetEnabled(false)
	input.OnTextChanged(func(text string) {
		okBtn.SetEnabled(ops.IsValidFileName(strings.TrimSpace(text)))
	})
	buttons.OnAccepted(func() { dlg.Accept() })
	buttons.OnRejected(func() { dlg.Reject() })
	lay.AddWidget(buttons)

	dlg.Resize(420, dlg.SizeHint().Height)
	input.SetFocus()

	if dlg.Exec() != int(qtwidgets.QDialogAccepted) || !input.Alive() {
		return "", false
	}
	return strings.TrimSpace(input.Text()), true
}

func (w *MainWindow) activeTargetDirURL() string {
	if w.searchActive {
		sel := w.searchView.SelectedResults()
		if len(sel) == 1 {
			if sel[0].IsDir {
				return bridge.NormalizeLocationURL(sel[0].URL)
			}
			if up := bridge.NormalizeLocationURL(kiocore.UpUrl(sel[0].URL)); up != "" {
				return up
			}
		}
		return w.loadedURL
	}
	return w.fileTree.TargetDirURL()
}

func (w *MainWindow) promptNewFolder() {
	targetDir := w.activeTargetDirURL()
	if targetDir == "" {
		return
	}
	name, ok := w.promptName("New Folder", "Folder name:")
	if !ok || name == "" {
		return
	}
	ops.CreateFolder(targetDir, name, func(_ string, errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		} else if w.searchActive && w.win.Alive() {
			w.startRecursiveSearch()
		}
	})
}

func (w *MainWindow) promptNewFile() {
	targetDir := w.activeTargetDirURL()
	if targetDir == "" {
		return
	}
	name, ok := w.promptName("New Empty File", "File name:")
	if !ok || name == "" {
		return
	}
	ops.CreateEmptyFile(targetDir, name, func(_ string, errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		} else if w.searchActive && w.win.Alive() {
			w.startRecursiveSearch()
		}
	})
}

func (w *MainWindow) wireSignals() {
	w.pathBar.OnNavigate(func(u string) {
		w.Navigate(u)
		w.focusActiveView()
	})
	w.pathBar.OnCancel(func() {
		w.focusActiveView()
	})

	w.placesMod.OnErrorMessage(func(msg string) {
		w.showError(msg)
	})
	w.placesView.OnPlaceActivated(func(u string) {
		w.Navigate(u)
	})
	w.placesView.OnUrlsDropped(func(dest string, event unsafe.Pointer, _ unsafe.Pointer) {
		placesItemView := qtwidgets.QAbstractItemViewFromPtr(w.placesView.Ptr(), qtcore.Borrowed)
		w.handleDrop(dest, event, placesItemView.Viewport().Ptr())
	})

	w.fileTree.OnNavigateDir(func(u string) {
		w.Navigate(u)
	})
	w.fileTree.OnRedirect(func(oldURL, newURL string) {
		w.handleRedirect(oldURL, newURL)
	})
	w.fileTree.OnOpenFile(func(item *kiocore.KFileItem) {
		ops.OpenURL(item.Url(), w.win.Ptr(), w.showError)
	})
	w.fileTree.OnStatus(func(st tree.Status) {
		w.updateStatus(st)
	})
	w.fileTree.OnPrefsChange(func() {
		w.scheduleSave()
	})
	w.fileTree.OnRename(func(item *kiocore.KFileItem, newName string) {
		ops.Rename(item.Url(), newName, w.win.Ptr(), func(_ string, errMsg string) {
			if errMsg != "" {
				w.showError(errMsg)
			}
		})
	})
	w.fileTree.OnContextMenu(func(globalPos qtcore.QPoint, clicked *kiocore.KFileItem) {
		w.showContextMenu(globalPos, clicked)
	})
	w.fileTree.OnDrop(func(dest string, event *qtgui.QDropEvent) {
		w.handleDrop(dest, event.Ptr(), w.fileTree.Widget().Viewport().Ptr())
	})
	w.fileTree.OnEscape(func() {
		if w.searchBar != nil && w.searchBar.IsVisible() {
			w.closeSearch()
		}
	})

	w.searchView.onActivate = func(r search.Result) {
		if r.IsDir {
			w.closeSearch()
			w.Navigate(r.URL)
			w.fileTree.Widget().SetFocus()
			return
		}
		ops.OpenURL(r.URL, w.win.Ptr(), w.showError)
	}
	w.searchView.onEscape = func() {
		w.closeSearch()
	}
	w.searchView.onSelection = func() {
		w.updateSearchStatus()
	}
	w.searchView.onContextMenu = func(globalPos qtcore.QPoint, clicked *search.Result) {
		w.showSearchContextMenu(globalPos, clicked)
	}

	w.splitter.OnSplitterMoved(func(int, int) {
		w.scheduleSave()
	})

	w.win.OverrideResizeEvent(func(super func(*qtgui.QResizeEvent), e *qtgui.QResizeEvent) {
		super(e)
		w.scheduleSave()
	})

	w.undoDisconnect = ops.OnUndoFinished(func() {
		if w.searchActive && w.win.Alive() {
			w.startRecursiveSearch()
		}
	})

	w.win.OverrideCloseEvent(func(super func(*qtgui.QCloseEvent), e *qtgui.QCloseEvent) {
		w.cancelSearch()
		if w.saveTimer != nil && w.saveTimer.Alive() {
			w.saveTimer.Stop()
		}
		w.disconnectUndo()
		_ = w.SaveSettings()
		if w.searchView != nil {
			w.searchView.Cleanup()
		}
		super(e)
	})
}

func (w *MainWindow) wireShortcuts() {
	bind := func(id string, fn func()) {
		sc := qtgui.NewQShortcut(w.win)
		sc.OnActivated(fn)
		w.shortcuts[id] = sc
	}
	bindTree := func(id string, fn func()) {
		sc := qtgui.NewQShortcut(w.fileTree.Widget())
		sc.SetContext(qtcore.WidgetShortcut)
		sc.OnActivated(fn)
		w.shortcuts[id] = sc
	}
	bindSearch := func(id string, fn func()) {
		sc := qtgui.NewQShortcut(w.searchView.Widget())
		sc.SetContext(qtcore.WidgetShortcut)
		sc.OnActivated(fn)
		w.searchShortcuts[id] = sc
	}
	bind("edit_path", func() {
		w.pathBar.SetEditing(true)
	})
	bind("refresh", w.Refresh)
	bind("new_file", w.promptNewFile)
	bind("toggle_hidden", func() {
		w.fileTree.SetShowHidden(!w.fileTree.ShowHidden())
		if w.searchActive {
			w.startRecursiveSearch()
		}
	})
	bind("toggle_toolbar", func() {
		w.cfg.UI.ShowToolbar = !w.cfg.UI.ShowToolbar
		w.toolbar.SetVisible(w.cfg.UI.ShowToolbar)
		w.scheduleSave()
	})

	// File operation shortcuts scoped to the tree/search views so inline rename,
	// search input, and path edit keep standard text editing shortcuts.
	bindTree("copy", w.CopySelected)
	bindTree("cut", w.CutSelected)
	bindTree("paste", w.Paste)
	bindTree("trash", w.TrashSelected)
	bindTree("rename", func() { w.RenameSelected() })
	bindTree("undo", func() { w.Undo() })
	bindTree("properties", w.ShowProperties)

	bindSearch("copy", w.CopySelected)
	bindSearch("cut", w.CutSelected)
	bindSearch("paste", w.Paste)
	bindSearch("rename", func() { w.RenameSelected() })
	bindSearch("trash", w.TrashSelected)
	bindSearch("undo", func() { w.Undo() })
	bindSearch("properties", w.ShowProperties)

	w.applyShortcuts()
}

func (w *MainWindow) applyShortcuts() {
	for id, act := range w.acts {
		ks := keySequence(w.cfg.Keybindings[id])
		act.SetShortcut(ks)
		ks.Delete()
	}
	for id, sc := range w.shortcuts {
		ks := keySequence(w.cfg.Keybindings[id])
		sc.SetKey(ks)
		ks.Delete()
	}
	for id, sc := range w.searchShortcuts {
		ks := keySequence(w.cfg.Keybindings[id])
		sc.SetKey(ks)
		ks.Delete()
	}
	if w.pathBar != nil {
		w.pathBar.SetEditShortcutHint(w.cfg.Keybindings["edit_path"])
	}
}

// Refresh reloads the current directory and refreshes free space.
func (w *MainWindow) Refresh() {
	w.fileTree.Reload()
	if w.searchActive {
		w.startRecursiveSearch()
	}
	if w.loadedURL != "" {
		w.refreshFreeSpace(w.loadedURL)
	}
}

func (w *MainWindow) handleDrop(destDirURL string, dropEvent unsafe.Pointer, dropWidget unsafe.Pointer) {
	if dropWidget == nil && w.win != nil && w.win.Alive() {
		dropWidget = w.win.Ptr()
	}
	ops.Drop(dropEvent, destDirURL, dropWidget, func(errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		}
	})
}

func (w *MainWindow) showError(msg string) {
	if msg != "" && w.win.Alive() {
		w.win.StatusBar().ShowMessageFull(msg, 5000)
	}
}

func (w *MainWindow) activeSelectedURLs() []string {
	if w.searchActive {
		return w.searchView.SelectedURLs()
	}
	return w.fileTree.SelectedURLs()
}

func (w *MainWindow) activeSelectedItems() []*kiocore.KFileItem {
	if w.searchActive {
		return w.searchView.SelectedKFileItems()
	}
	return w.fileTree.SelectedItems()
}

// CopySelected copies the selected items to the system clipboard.
func (w *MainWindow) CopySelected() {
	ops.CopyToClipboard(w.activeSelectedURLs(), false)
}

// CutSelected cuts the selected items onto the system clipboard.
func (w *MainWindow) CutSelected() {
	ops.CopyToClipboard(w.activeSelectedURLs(), true)
}

// Paste pastes clipboard contents into the active target directory.
func (w *MainWindow) Paste() {
	w.PasteInto(w.activeTargetDirURL())
}

// PasteInto pastes clipboard contents into destDirURL.
func (w *MainWindow) PasteInto(destDirURL string) {
	ops.Paste(destDirURL, w.win.Ptr(), func(errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		} else if w.searchActive && w.win.Alive() {
			w.startRecursiveSearch()
		}
	})
}

// TrashSelected moves the selected items to the desktop trash via DeleteOrTrashJob.
func (w *MainWindow) TrashSelected() {
	w.trashURLs(w.activeSelectedURLs())
}

func (w *MainWindow) trashURLs(urls []string) {
	if len(urls) == 0 {
		return
	}
	ops.Trash(urls, w.win.Ptr(), kiocore.AskUserActionInterfaceDefaultConfirmation, func(errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		} else if w.searchActive && w.win.Alive() {
			w.startRecursiveSearch()
		}
	})
}

// RenameSelected opens inline rename when a single item is selected in the file
// tree, or opens the Batch Rename dialog when multiple items are selected.
func (w *MainWindow) RenameSelected() bool {
	items := w.activeSelectedItems()
	if len(items) > 1 {
		return w.showBatchRename(items)
	}
	if w.searchActive {
		return false
	}
	return w.fileTree.StartRename()
}

// Undo undoes the most recent recorded KIO file operation via FileUndoManager.
func (w *MainWindow) Undo() bool {
	return ops.Undo()
}

// ShowProperties opens KPropertiesDialog for the selected items (or current directory).
func (w *MainWindow) ShowProperties() {
	ops.ShowProperties(w.activeSelectedItems(), w.loadedURL, w.win.Ptr())
}

func (w *MainWindow) handleRedirect(oldURL, newURL string) {
	if !w.win.Alive() {
		return
	}
	newURL = bridge.NormalizeLocationURL(newURL)
	if newURL == "" || bridge.IsExcludedScheme(newURL) || newURL == w.loadedURL {
		return
	}
	if oldURL != "" && bridge.NormalizeLocationURL(oldURL) != w.loadedURL {
		return
	}
	prevURL := w.loadedURL
	w.loadedURL = newURL
	if w.histIndex >= 0 && w.histIndex < len(w.history) {
		if w.histIndex > 0 && w.history[w.histIndex-1] == newURL {
			w.history = append(w.history[:w.histIndex], w.history[w.histIndex+1:]...)
			w.histIndex--
		} else {
			w.history[w.histIndex] = newURL
		}
	}
	w.win.SetWindowTitle(windowTitle(newURL))
	w.pathBar.SetURL(newURL)
	if !isSameSchemeOpaqueRedirect(prevURL, newURL) {
		w.placesView.SetUrl(newURL)
	}
	w.updateNavButtons()
	w.refreshFreeSpace(newURL)
}

func (w *MainWindow) loadLocation(u string) {
	if !w.win.Alive() {
		return
	}
	u = bridge.NormalizeLocationURL(u)
	w.loadedURL = u
	w.win.SetWindowTitle(windowTitle(u))
	w.pathBar.SetURL(u)
	w.stopRecursiveSearch()
	if w.searchBar != nil && w.searchBar.IsVisible() {
		prev := w.searchInput.BlockSignals(true)
		w.searchInput.Clear()
		w.searchInput.BlockSignals(prev)
		w.searchBar.SetVisible(false)
		w.fileTree.SetFilter("")
	}
	w.fileTree.OpenURL(u)
	w.placesView.SetUrl(u)
	w.updateNavButtons()
	w.refreshFreeSpace(u)
}

func (w *MainWindow) updateNavButtons() {
	w.acts["back"].SetEnabled(w.histIndex > 0)
	w.acts["forward"].SetEnabled(w.histIndex+1 < len(w.history))
	w.acts["up"].SetEnabled(hasParentURL(w.loadedURL))
}

func (w *MainWindow) updateStatus(st tree.Status) {
	if !w.win.Alive() || !w.statusLeft.Alive() || w.searchActive {
		return
	}
	if st.SelectedCount == 1 && st.SelectedName != "" {
		w.statusLeft.SetText(st.SelectedName)
		return
	}
	var b strings.Builder
	if st.TotalItems == 1 {
		b.WriteString("1 item")
	} else {
		fmt.Fprintf(&b, "%d items", st.TotalItems)
	}
	b.WriteString(formatSelectionSuffix(st.SelectedCount, st.SelectedFiles, st.SelectedBytes, w.cfg.View.SizeFormat))
	w.statusLeft.SetText(b.String())
}

func (w *MainWindow) refreshFreeSpace(u string) {
	w.freeSpaceID++
	gen := w.freeSpaceID
	w.hasFreeSpace = false
	if w.statusRight.Alive() {
		w.statusRight.SetText("")
	}
	ops.QueryFreeSpace(u, func(avail, _ uint64, ok bool) {
		if gen != w.freeSpaceID || !w.win.Alive() {
			return
		}
		if !ok {
			w.hasFreeSpace = false
			if w.statusRight.Alive() {
				w.statusRight.SetText("")
			}
			return
		}
		w.freeSpaceAvail = avail
		w.hasFreeSpace = true
		w.updateFreeSpaceLabel()
	})
}

func (w *MainWindow) updateFreeSpaceLabel() {
	if !w.win.Alive() || !w.statusRight.Alive() {
		return
	}
	if !w.hasFreeSpace {
		w.statusRight.SetText("")
		return
	}
	w.statusRight.SetText(config.FormatSize(w.freeSpaceAvail, w.cfg.View.SizeFormat) + " free")
}

func (w *MainWindow) applyTheme() {
	applyTheme(w.cfg.UI.Theme)
	if w.pathBar != nil {
		w.pathBar.RefreshPalette()
	}
	if w.searchView != nil {
		w.searchView.ClearIconCache()
	}
	if w.win.Alive() {
		w.win.Update()
	}
}

func (w *MainWindow) scheduleSave() {
	if !w.ready || w.cfgPath == "" {
		return
	}
	w.saveTimer.Start()
}

func (w *MainWindow) captureSettings() {
	if width := w.win.Width(); width >= config.MinWindowWidth {
		w.cfg.Window.Width = width
	}
	if height := w.win.Height(); height >= config.MinWindowHeight {
		w.cfg.Window.Height = height
	}
	if sizes := w.splitter.Sizes(); len(sizes) > 0 && sizes[0] >= config.MinSidebarWidth {
		w.cfg.Window.SidebarWidth = sizes[0]
	}
	w.fileTree.CapturePrefs(&w.cfg.View)
}

// windowTitle returns the title for the main window at rawURL: the current
// folder name (the last segment of the path bar), or "/" at the filesystem
// root.
func windowTitle(rawURL string) string {
	if segs := pathbar.Segments(rawURL); len(segs) > 0 {
		return segs[len(segs)-1].Label
	}
	return desktop.DisplayName
}

func hasParentURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	return strings.Trim(u.Path, "/") != ""
}

// isSameSchemeOpaqueRedirect reports whether prevURL was an opaque KIO device
// URL (such as "mtp:udi=/org/kde/solid/...") redirecting to a hierarchical URL
// on the same scheme (such as "mtp:/Pixel%208"). Keeping the Places sidebar URL
// on prevURL preserves the device highlight because the Places item stores the UDI.
func isSameSchemeOpaqueRedirect(prevURL, newURL string) bool {
	p, err1 := url.Parse(prevURL)
	n, err2 := url.Parse(newURL)
	if err1 != nil || err2 != nil {
		return false
	}
	return p.Opaque != "" && p.Scheme != "" && strings.EqualFold(p.Scheme, n.Scheme)
}
