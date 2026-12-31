package app

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"unsafe"

	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiofilewidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/desktop"
	"github.com/nomad-software/scout/internal/ops"
	"github.com/nomad-software/scout/internal/pathbar"
	"github.com/nomad-software/scout/internal/tree"
)

// Options configures a new MainWindow.
type Options struct {
	StartURL   string
	ConfigPath string
}

// MainWindow owns the top-level scout window and coordinates the toolbar,
// Places sidebar, one or two split file panes (each with its own path bar,
// inline search bar, and expandable tree view), status bar, Settings dialog,
// and JSON config persistence.
type MainWindow struct {
	win          *qtwidgets.QMainWindow
	toolbar      *qtwidgets.QToolBar
	viewsMenu    *qtwidgets.QMenu
	acts          map[string]*qtgui.QAction
	shortcuts     map[string]*qtgui.QShortcut
	viewShortcuts []*qtgui.QShortcut
	splitter     *qtwidgets.QSplitter
	paneSplitter *qtwidgets.QSplitter
	placesMod    *kiofilewidgets.KFilePlacesModel
	placesView   *kiofilewidgets.KFilePlacesView
	leftPane     *filePane
	rightPane    *filePane
	activePane   *filePane

	statusLeft  *qtwidgets.QLabel
	statusRight *qtwidgets.QLabel

	cfgPath        string
	cfg            config.Settings
	cfgLoadFailed  bool
	saveTimer      *qtcore.QTimer
	undoDisconnect func()
	ready          bool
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
		win:           win,
		acts:          make(map[string]*qtgui.QAction),
		shortcuts:     make(map[string]*qtgui.QShortcut),
		cfgPath:       cfgPath,
		cfg:           cfg,
		cfgLoadFailed: cfgLoadFailed,
	}

	// Debounced timer for persisting window geometry / splitter / view prefs.
	w.saveTimer = qtcore.NewQTimer(win)
	w.saveTimer.SetSingleShot(true)
	w.saveTimer.SetInterval(350)
	w.saveTimer.OnTimeout(func() {
		_ = w.SaveSettings()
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

	// Main splitter: Places sidebar | Pane splitter (one or two file panes).
	w.splitter = qtwidgets.NewQSplitterWithOrientation(qtcore.Horizontal, central)
	w.splitter.SetObjectName("mainSplitter")
	w.splitter.SetChildrenCollapsible(false)

	w.placesView = kiofilewidgets.NewKFilePlacesView(w.splitter.Ptr())
	w.placesView.SetModel(w.placesMod.Ptr())
	w.placesView.SetAutoResizeItemsEnabled(false)
	w.placesView.SetDropOnPlaceEnabled(true)
	placesItemView := qtwidgets.QAbstractItemViewFromPtr(w.placesView.Ptr(), qtcore.Borrowed)
	placesItemView.SetIconSize(qtcore.QSize{Width: 22, Height: 22})
	if vbar := placesItemView.VerticalScrollBar(); vbar != nil {
		vbar.OnValueChanged(func(int) {
			if vp := placesItemView.Viewport(); vp != nil && vp.Alive() {
				vp.Update()
			}
		})
	}
	suppressTooltips(placesItemView, placesItemView, placesItemView.Viewport())
	placesWidget := bridge.Widget(w.placesView.Ptr())
	placesWidget.SetObjectName("placesView")
	placesWidget.SetMinimumWidth(config.MinSidebarWidth)
	w.splitter.AddWidget(placesWidget)

	w.paneSplitter = qtwidgets.NewQSplitterWithOrientation(qtcore.Horizontal, w.splitter)
	w.paneSplitter.SetObjectName("paneSplitter")
	w.paneSplitter.SetChildrenCollapsible(false)

	w.leftPane = w.newFilePane(w.paneSplitter, "leftPane")
	w.activePane = w.leftPane
	w.paneSplitter.AddWidget(w.leftPane.container)
	w.paneSplitter.SetStretchFactor(0, 1)
	w.splitter.AddWidget(w.paneSplitter)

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
	w.leftPane.history = []string{startURL}
	w.leftPane.histIndex = 0
	w.leftPane.loadLocation(startURL)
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
	w.forEachPane(func(p *filePane) {
		p.cleanup()
	})
	if w.saveTimer != nil && w.saveTimer.Alive() {
		w.saveTimer.Stop()
	}
	w.disconnectUndo()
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

func (w *MainWindow) forEachPane(fn func(*filePane)) {
	if w.leftPane != nil {
		fn(w.leftPane)
	}
	if w.rightPane != nil {
		fn(w.rightPane)
	}
}

func (w *MainWindow) refreshActiveSearches() {
	if !w.win.Alive() {
		return
	}
	w.forEachPane(func(p *filePane) {
		if p.searchActive {
			p.startRecursiveSearch()
		}
	})
}

func (w *MainWindow) focusActiveView() {
	if w.activePane != nil {
		w.activePane.focusActiveView()
	}
}

// IsSplit reports whether split view (two side-by-side panes) is active.
func (w *MainWindow) IsSplit() bool {
	return w.rightPane != nil
}

// ToggleSplit switches between single-pane mode and two-pane split mode.
func (w *MainWindow) ToggleSplit() {
	w.SetSplit(!w.IsSplit())
}

// SetSplit enters or exits split view. Opening split view opens the second pane
// to the left pane's current directory and focuses it; closing split view
// always keeps the left pane.
func (w *MainWindow) SetSplit(enabled bool) {
	if !w.win.Alive() {
		return
	}
	if enabled {
		if w.rightPane != nil {
			w.syncSplitAction(true)
			return
		}
		rp := w.openRightPane(w.leftPane.loadedURL, 0)
		w.setActivePane(rp)
		rp.focusActiveView()
		return
	}

	if w.rightPane == nil {
		w.syncSplitAction(false)
		return
	}
	rp := w.rightPane
	w.rightPane = nil
	w.activePane = w.leftPane
	rp.destroy()

	w.syncSplitAction(false)
	w.updatePaneHighlights()
	w.syncActivePaneUI()
	w.leftPane.focusActiveView()
}

// openRightPane creates and attaches the secondary split pane loaded directly
// at startURL with clean initial history. When totalWidth <= 0, the current
// paneSplitter width is used.
func (w *MainWindow) openRightPane(startURL string, totalWidth int) *filePane {
	// Copy live view preferences from the primary pane so the second pane
	// inherits hidden-file visibility, column settings, and sorting.
	w.leftPane.fileTree.CapturePrefs(&w.cfg.View)

	rp := w.newFilePane(w.paneSplitter, "rightPane")
	w.rightPane = rp
	w.paneSplitter.AddWidget(rp.container)
	w.paneSplitter.SetStretchFactor(0, 1)
	w.paneSplitter.SetStretchFactor(1, 1)
	rp.applyShortcuts(w.cfg.Keybindings)

	total := totalWidth
	if total <= 0 {
		total = w.paneSplitter.Width()
	}
	if total <= 0 {
		total = w.win.Width() - w.cfg.Window.SidebarWidth
	}
	if total > 0 {
		half := total / 2
		w.paneSplitter.SetSizes([]int{half, total - half})
	}

	normURL := bridge.NormalizeLocationURL(startURL)
	if normURL == "" || bridge.IsExcludedScheme(normURL) {
		normURL = w.leftPane.loadedURL
	}
	rp.history = []string{normURL}
	rp.histIndex = 0
	rp.loadLocation(normURL)

	w.syncSplitAction(true)
	return rp
}

func (w *MainWindow) syncSplitAction(checked bool) {
	act := w.acts["split"]
	if act == nil || !act.Alive() || act.IsChecked() == checked {
		return
	}
	prev := act.BlockSignals(true)
	act.SetChecked(checked)
	act.BlockSignals(prev)
}

// SwitchPane moves focus to the other pane when split view is active.
func (w *MainWindow) SwitchPane() {
	if !w.IsSplit() {
		return
	}
	next := w.rightPane
	if w.activePane == w.rightPane {
		next = w.leftPane
	}
	w.setActivePane(next)
	next.focusActiveView()
}

func (w *MainWindow) setActivePane(p *filePane) {
	if p == nil || !p.alive() {
		return
	}
	if p == w.activePane {
		w.updatePaneHighlights()
		return
	}
	if prev := w.activePane; prev != nil && prev.alive() && prev.pathBar != nil && prev.pathBar.IsEditing() {
		prev.pathBar.SetEditing(false)
	}
	w.activePane = p
	w.updatePaneHighlights()
	w.syncActivePaneUI()
}

func (w *MainWindow) updatePaneHighlights() {
	split := w.IsSplit()
	if w.leftPane != nil && w.leftPane.pathBar != nil {
		w.leftPane.pathBar.SetActiveHighlight(split && w.activePane == w.leftPane)
	}
	if w.rightPane != nil && w.rightPane.pathBar != nil {
		w.rightPane.pathBar.SetActiveHighlight(split && w.activePane == w.rightPane)
	}
}

func (w *MainWindow) syncActivePaneUI() {
	p := w.activePane
	if p == nil || !p.alive() || !w.win.Alive() {
		return
	}
	w.win.SetWindowTitle(windowTitle(p.loadedURL))
	placesURL := p.placesURL
	if placesURL == "" {
		placesURL = p.loadedURL
	}
	w.placesView.SetUrl(placesURL)
	w.updateNavButtons()
	if p.searchActive {
		w.updateSearchStatus(p)
	} else {
		w.updateStatus(p, p.fileTree.Status())
	}
	w.updateFreeSpaceLabel(p)
}

// Tree returns the expandable FileTree component of the currently focused pane.
func (w *MainWindow) Tree() *tree.FileTree {
	return w.activePane.fileTree
}

// CurrentURL returns the currently loaded directory URL of the focused pane.
func (w *MainWindow) CurrentURL() string {
	return w.activePane.loadedURL
}

// Navigate navigates the focused pane to rawURL (local path or KIO URL),
// pushing it onto navigation history and updating its path bar, Places
// highlight, and tree.
func (w *MainWindow) Navigate(rawURL string) {
	w.activePane.navigate(rawURL)
}

// GoBack navigates the focused pane one step backward in history.
func (w *MainWindow) GoBack() bool {
	return w.activePane.goBack()
}

// GoForward navigates the focused pane one step forward in history.
func (w *MainWindow) GoForward() bool {
	return w.activePane.goForward()
}

// GoUp navigates the focused pane to the parent directory.
func (w *MainWindow) GoUp() bool {
	return w.activePane.goUp()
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

func (w *MainWindow) updateSearchStatus(p *filePane) {
	if p != w.activePane || !w.win.Alive() || !w.statusLeft.Alive() || !p.searchActive {
		return
	}
	w.statusLeft.SetText(p.searchView.statusSummary(p.searchProg, w.cfg.View.SizeFormat))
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
	case "split":
		w.ToggleSplit()
	case "views":
		w.promptSaveView()
	case "search":
		w.activePane.toggleSearch()
	case "settings":
		w.showSettings()
	case "quit":
		w.win.Close()
	}
}

func promptTextDialog(parent qtwidgets.QWidgetLike, objectName, title, label, placeholder string, valid func(string) bool) (string, bool) {
	dlg := qtwidgets.NewQDialog(parent)
	defer func() {
		if dlg.Alive() {
			dlg.DeleteLater()
		}
	}()
	if objectName != "" {
		dlg.SetObjectName(objectName)
	}
	dlg.SetWindowTitle(title)
	dlg.SetMinimumWidth(420)

	lay := qtwidgets.NewQVBoxLayout(dlg)
	lay.SetContentsMargins(qtcore.QMargins{Left: 14, Top: 14, Right: 14, Bottom: 14})
	lay.SetSpacing(10)

	lbl := qtwidgets.NewQLabelWithText(label, dlg)
	lay.AddWidget(lbl)

	input := qtwidgets.NewQLineEdit(dlg)
	if objectName != "" {
		input.SetObjectName(objectName + "Input")
	}
	if placeholder != "" {
		input.SetPlaceholderText(placeholder)
	}
	lay.AddWidget(input)

	buttons := qtwidgets.NewQDialogButtonBoxWithStandardButton(
		qtwidgets.QDialogButtonBoxOk|qtwidgets.QDialogButtonBoxCancel,
		dlg,
	)
	okBtn := buttons.Button(qtwidgets.QDialogButtonBoxOk)
	okBtn.SetEnabled(false)
	input.OnTextChanged(func(text string) {
		okBtn.SetEnabled(valid(strings.TrimSpace(text)))
	})
	buttons.OnAccepted(func() { dlg.Accept() })
	buttons.OnRejected(dlg.Reject)
	lay.AddWidget(buttons)

	dlg.Resize(420, dlg.SizeHint().Height)
	input.SetFocus()

	if dlg.Exec() != int(qtwidgets.QDialogAccepted) || !input.Alive() {
		return "", false
	}
	return strings.TrimSpace(input.Text()), true
}

func (w *MainWindow) promptName(title, label string) (string, bool) {
	defer w.focusActiveView()
	return promptTextDialog(w.win, "", title, label, "", ops.IsValidFileName)
}

func (w *MainWindow) promptNewFolder() {
	targetDir := w.activePane.targetDirURL()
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
		} else {
			w.refreshActiveSearches()
		}
	})
}

func (w *MainWindow) promptNewFile() {
	targetDir := w.activePane.targetDirURL()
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
		} else {
			w.refreshActiveSearches()
		}
	})
}

func (w *MainWindow) wireSignals() {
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

	w.splitter.OnSplitterMoved(func(int, int) {
		w.scheduleSave()
	})

	w.win.OverrideResizeEvent(func(super func(*qtgui.QResizeEvent), e *qtgui.QResizeEvent) {
		super(e)
		w.scheduleSave()
	})

	w.undoDisconnect = ops.OnUndoFinished(func() {
		w.refreshActiveSearches()
	})

	w.win.OverrideCloseEvent(func(super func(*qtgui.QCloseEvent), e *qtgui.QCloseEvent) {
		w.forEachPane(func(p *filePane) {
			p.cancelSearch()
		})
		if w.saveTimer != nil && w.saveTimer.Alive() {
			w.saveTimer.Stop()
		}
		w.disconnectUndo()
		_ = w.SaveSettings()
		w.forEachPane(func(p *filePane) {
			p.cleanup()
		})
		super(e)
	})
}

func (w *MainWindow) wireShortcuts() {
	bind := func(id string, fn func()) {
		sc := qtgui.NewQShortcut(w.win)
		sc.OnActivated(fn)
		w.shortcuts[id] = sc
	}
	bind("edit_path", func() {
		w.activePane.pathBar.SetEditing(true)
	})
	bind("refresh", w.Refresh)
	bind("new_file", w.promptNewFile)
	bind("switch_pane", w.SwitchPane)
	bind("toggle_hidden", func() {
		next := !w.activePane.fileTree.ShowHidden()
		w.forEachPane(func(p *filePane) {
			p.fileTree.SetShowHidden(next)
			if p.searchActive {
				p.startRecursiveSearch()
			}
		})
		w.scheduleSave()
	})
	bind("toggle_toolbar", func() {
		w.cfg.UI.ShowToolbar = !w.cfg.UI.ShowToolbar
		w.toolbar.SetVisible(w.cfg.UI.ShowToolbar)
		w.scheduleSave()
	})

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
	w.applyViewShortcuts()
	w.forEachPane(func(p *filePane) {
		p.applyShortcuts(w.cfg.Keybindings)
	})
}

func (w *MainWindow) applyViewShortcuts() {
	for _, sc := range w.viewShortcuts {
		if sc.Alive() {
			sc.SetEnabled(false)
			empty := keySequence("")
			sc.SetKey(empty)
			empty.Delete()
			sc.DeleteLater()
		}
	}
	w.viewShortcuts = nil
	for _, view := range w.cfg.SavedViews {
		if view.Shortcut == "" {
			continue
		}
		v := view
		sc := qtgui.NewQShortcut(w.win)
		sc.SetContext(qtcore.WindowShortcut)
		ks := keySequence(v.Shortcut)
		sc.SetKey(ks)
		ks.Delete()
		sc.OnActivated(func() { w.ApplyView(v) })
		w.viewShortcuts = append(w.viewShortcuts, sc)
	}
}

// Refresh reloads the open pane(s) and refreshes free space.
func (w *MainWindow) Refresh() {
	w.forEachPane(func(p *filePane) {
		p.refresh()
	})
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

// CopySelected copies the selected items in the focused pane to the system clipboard.
func (w *MainWindow) CopySelected() {
	ops.CopyToClipboard(w.activePane.selectedURLs(), false)
}

// CutSelected cuts the selected items in the focused pane onto the system clipboard.
func (w *MainWindow) CutSelected() {
	ops.CopyToClipboard(w.activePane.selectedURLs(), true)
}

// Paste pastes clipboard contents into the focused pane's active target directory.
func (w *MainWindow) Paste() {
	w.PasteInto(w.activePane.targetDirURL())
}

// PasteInto pastes clipboard contents into destDirURL.
func (w *MainWindow) PasteInto(destDirURL string) {
	ops.Paste(destDirURL, w.win.Ptr(), func(errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		} else {
			w.refreshActiveSearches()
		}
	})
}

// TrashSelected moves the focused pane's selected items to the desktop trash
// via DeleteOrTrashJob.
func (w *MainWindow) TrashSelected() {
	w.trashURLs(w.activePane.selectedURLs())
}

func (w *MainWindow) trashURLs(urls []string) {
	if len(urls) == 0 {
		return
	}
	ops.Trash(urls, w.win.Ptr(), kiocore.AskUserActionInterfaceDefaultConfirmation, func(errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		} else {
			w.refreshActiveSearches()
		}
	})
}

// RenameSelected opens inline rename when a single item is selected in the
// focused pane's file tree, or opens the Batch Rename dialog when multiple
// items are selected.
func (w *MainWindow) RenameSelected() bool {
	p := w.activePane
	items := p.selectedItems()
	if len(items) > 1 {
		return w.showBatchRename(items)
	}
	if p.searchActive {
		return false
	}
	return p.fileTree.StartRename()
}

// Undo undoes the most recent recorded KIO file operation via FileUndoManager.
func (w *MainWindow) Undo() bool {
	return ops.Undo()
}

// ShowProperties opens KPropertiesDialog for the focused pane's selected items
// (or its current directory).
func (w *MainWindow) ShowProperties() {
	p := w.activePane
	ops.ShowProperties(p.selectedItems(), p.loadedURL, w.win.Ptr())
}

func (w *MainWindow) updateNavButtons() {
	p := w.activePane
	if p == nil {
		return
	}
	w.acts["back"].SetEnabled(p.histIndex > 0)
	w.acts["forward"].SetEnabled(p.histIndex+1 < len(p.history))
	w.acts["up"].SetEnabled(hasParentURL(p.loadedURL))
}

func (w *MainWindow) updateStatus(p *filePane, st tree.Status) {
	if p != w.activePane || !w.win.Alive() || !w.statusLeft.Alive() || p.searchActive {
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

func (w *MainWindow) updateFreeSpaceLabel(p *filePane) {
	if p != w.activePane || !w.win.Alive() || !w.statusRight.Alive() {
		return
	}
	if !p.hasFreeSpace {
		w.statusRight.SetText("")
		return
	}
	w.statusRight.SetText(config.FormatSize(p.freeSpaceAvail, w.cfg.View.SizeFormat) + " free")
}

func (w *MainWindow) applyTheme() {
	applyTheme(w.cfg.UI.Theme)
	w.forEachPane(func(p *filePane) {
		if p.pathBar != nil {
			p.pathBar.RefreshPalette()
		}
		if p.searchView != nil {
			p.searchView.ClearIconCache()
		}
	})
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
	w.leftPane.fileTree.CapturePrefs(&w.cfg.View)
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
