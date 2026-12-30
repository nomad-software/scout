package app

import (
	"context"
	"strings"

	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/icons"
	"github.com/nomad-software/scout/internal/ops"
	"github.com/nomad-software/scout/internal/pathbar"
	"github.com/nomad-software/scout/internal/search"
	"github.com/nomad-software/scout/internal/tree"
)

// paneFocusFilter activates its owning filePane whenever any child widget
// receives keyboard focus or a mouse button press.
type paneFocusFilter struct {
	qtcore.QObjectBase
	onActivate func()
}

func (f *paneFocusFilter) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	switch ev.Type() {
	case qtcore.QEventFocusIn, qtcore.QEventMouseButtonPress:
		if f.onActivate != nil {
			f.onActivate()
		}
	}
	return false
}

// filePane encapsulates one independent file-browsing pane: a path bar,
// inline search bar, expandable file tree, recursive search results view,
// navigation history, and free-space state.
type filePane struct {
	win *MainWindow

	container   *qtwidgets.QWidget
	pathBar     *pathbar.PathBar
	searchBar   *qtwidgets.QWidget
	searchInput *qtwidgets.QLineEdit
	stack       *qtwidgets.QStackedWidget
	fileTree    *tree.FileTree
	searchView  *searchResultsView

	treeShortcuts   map[string]*qtgui.QShortcut
	searchShortcuts map[string]*qtgui.QShortcut

	searchTimer  *qtcore.QTimer
	searchCancel context.CancelFunc
	searchGen    uint64
	searchActive bool
	searchProg   search.Progress

	loadedURL      string
	placesURL      string
	history        []string
	histIndex      int
	freeSpaceID    uint64
	freeSpaceAvail uint64
	hasFreeSpace   bool
}

func (w *MainWindow) newFilePane(parent qtwidgets.QWidgetLike, objectName string) *filePane {
	container := qtwidgets.NewQWidget(parent)
	container.SetObjectName(objectName)
	layout := qtwidgets.NewQVBoxLayout(container)
	layout.SetContentsMargins(qtcore.QMargins{})
	layout.SetSpacing(0)

	p := &filePane{
		win:             w,
		container:       container,
		treeShortcuts:   make(map[string]*qtgui.QShortcut),
		searchShortcuts: make(map[string]*qtgui.QShortcut),
	}

	// Short debounce timer for recursive search as the user types.
	p.searchTimer = qtcore.NewQTimer(container)
	p.searchTimer.SetSingleShot(true)
	p.searchTimer.SetInterval(60)
	p.searchTimer.OnTimeout(func() {
		p.startRecursiveSearch()
	})

	// Path bar sits above the file tree.
	pathBarRow := p.buildPathBar(container)
	layout.AddWidget(pathBarRow)

	p.searchBar = p.buildSearchBar(container)
	p.searchBar.SetVisible(false)
	layout.AddWidget(p.searchBar)

	p.stack = qtwidgets.NewQStackedWidget(container)
	p.stack.SetObjectName(objectName + "Stack")
	p.fileTree = tree.New(p.stack, w.cfg.View)
	p.fileTree.SetMainWindow(w.win.Ptr())
	p.searchView = newSearchResultsView(p.stack, w.cfg.View)
	p.stack.AddWidget(p.fileTree.Widget())
	p.stack.AddWidget(p.searchView.Widget())
	layout.AddWidgetFull(p.stack, 1, 0)

	p.wireSignals()
	p.wireShortcuts()
	p.installFocusFilter()
	return p
}

func (p *filePane) buildPathBar(parent *qtwidgets.QWidget) *qtwidgets.QWidget {
	bar := qtwidgets.NewQWidget(parent)
	bar.SetObjectName("pathBar")
	lay := qtwidgets.NewQHBoxLayout(bar)
	lay.SetContentsMargins(qtcore.QMargins{Left: 6, Top: 4, Right: 6, Bottom: 4})
	lay.SetSpacing(0)

	editIcon := toolbarIcon(icons.Edit)
	defer editIcon.Delete()
	p.pathBar = pathbar.New(bar, editIcon)
	lay.AddWidgetFull(p.pathBar.Widget(), 1, 0)
	return bar
}

func (p *filePane) buildSearchBar(parent *qtwidgets.QWidget) *qtwidgets.QWidget {
	bar := qtwidgets.NewQWidget(parent)
	bar.SetObjectName("searchBar")
	lay := qtwidgets.NewQHBoxLayout(bar)
	lay.SetContentsMargins(qtcore.QMargins{Left: 6, Top: 4, Right: 6, Bottom: 4})
	lay.SetSpacing(6)

	p.searchInput = qtwidgets.NewQLineEdit(bar)
	p.searchInput.SetObjectName("searchInput")
	p.searchInput.SetPlaceholderText("Search files recursively…")
	p.searchInput.SetClearButtonEnabled(true)
	p.searchInput.OnTextChanged(func(text string) {
		p.onSearchTextChanged(text)
	})
	p.searchInput.OverrideKeyPressEvent(func(super func(*qtgui.QKeyEvent), e *qtgui.QKeyEvent) {
		switch qtcore.Key(e.Key()) {
		case qtcore.Key_Escape:
			p.closeSearch()
			return
		case qtcore.Key_Down, qtcore.Key_Return, qtcore.Key_Enter:
			if p.searchActive {
				p.searchView.FocusFirstItem()
			} else {
				p.fileTree.FocusFirstItem()
			}
			return
		}
		super(e)
	})

	closeBtn := qtwidgets.NewQToolButton(bar)
	closeBtn.SetObjectName("searchCloseButton")
	closeBtn.SetText("×")
	closeBtn.SetAutoRaise(true)
	closeBtn.OnClicked(func(bool) { p.closeSearch() })

	lay.AddWidgetFull(p.searchInput, 1, 0)
	lay.AddWidget(closeBtn)
	return bar
}

func (p *filePane) installFocusFilter() {
	f := &paneFocusFilter{
		onActivate: func() {
			p.win.setActivePane(p)
		},
	}
	qtcore.NewQObjectWith(f, p.container)

	tv := p.fileTree.Widget()
	sv := p.searchView.Widget()
	targets := []qtwidgets.QWidgetLike{
		p.container,
		p.searchInput,
		tv,
		tv.Viewport(),
		tv.Header(),
		tv.Header().Viewport(),
		sv,
		sv.Viewport(),
		sv.Header(),
		sv.Header().Viewport(),
	}
	for _, target := range targets {
		if target != nil {
			target.AsQWidget().InstallEventFilter(f)
		}
	}
}

func (p *filePane) wireSignals() {
	w := p.win

	p.pathBar.OnInteract(func() {
		w.setActivePane(p)
	})
	p.pathBar.OnNavigate(func(u string) {
		w.setActivePane(p)
		p.navigate(u)
		p.focusActiveView()
	})
	p.pathBar.OnCancel(func() {
		p.focusActiveView()
	})

	p.fileTree.OnNavigateDir(func(u string) {
		w.setActivePane(p)
		p.navigate(u)
	})
	p.fileTree.OnRedirect(func(oldURL, newURL string) {
		p.handleRedirect(oldURL, newURL)
	})
	p.fileTree.OnOpenFile(func(item *kiocore.KFileItem) {
		w.setActivePane(p)
		ops.OpenURL(item.Url(), w.win.Ptr(), w.showError)
	})
	p.fileTree.OnStatus(func(st tree.Status) {
		if p == w.activePane {
			w.updateStatus(p, st)
		}
	})
	p.fileTree.OnPrefsChange(func() {
		if p == w.leftPane {
			w.scheduleSave()
		}
	})
	p.fileTree.OnRename(func(item *kiocore.KFileItem, newName string) {
		ops.Rename(item.Url(), newName, w.win.Ptr(), func(_ string, errMsg string) {
			if errMsg != "" {
				w.showError(errMsg)
			}
		})
	})
	p.fileTree.OnContextMenu(func(globalPos qtcore.QPoint, clicked *kiocore.KFileItem) {
		w.setActivePane(p)
		w.showContextMenu(p, globalPos, clicked)
	})
	p.fileTree.OnDrop(func(dest string, event *qtgui.QDropEvent) {
		w.handleDrop(dest, event.Ptr(), p.fileTree.Widget().Viewport().Ptr())
	})
	p.fileTree.OnEscape(func() {
		if p.searchBar != nil && p.searchBar.IsVisible() {
			p.closeSearch()
		}
	})

	p.searchView.onActivate = func(r search.Result) {
		w.setActivePane(p)
		if r.IsDir {
			p.closeSearch()
			p.navigate(r.URL)
			p.fileTree.Widget().SetFocus()
			return
		}
		ops.OpenURL(r.URL, w.win.Ptr(), w.showError)
	}
	p.searchView.onEscape = func() {
		p.closeSearch()
	}
	p.searchView.onSelection = func() {
		if p == w.activePane {
			w.updateSearchStatus(p)
		}
	}
	p.searchView.onContextMenu = func(globalPos qtcore.QPoint, clicked *search.Result) {
		w.setActivePane(p)
		w.showSearchContextMenu(p, globalPos, clicked)
	}
}

func (p *filePane) wireShortcuts() {
	w := p.win
	bindTree := func(id string, fn func()) {
		sc := qtgui.NewQShortcut(p.fileTree.Widget())
		sc.SetContext(qtcore.WidgetShortcut)
		sc.OnActivated(func() {
			w.setActivePane(p)
			fn()
		})
		p.treeShortcuts[id] = sc
	}
	bindSearch := func(id string, fn func()) {
		sc := qtgui.NewQShortcut(p.searchView.Widget())
		sc.SetContext(qtcore.WidgetShortcut)
		sc.OnActivated(func() {
			w.setActivePane(p)
			fn()
		})
		p.searchShortcuts[id] = sc
	}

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
}

func (p *filePane) applyShortcuts(bindings map[string]string) {
	for id, sc := range p.treeShortcuts {
		ks := keySequence(bindings[id])
		sc.SetKey(ks)
		ks.Delete()
	}
	for id, sc := range p.searchShortcuts {
		ks := keySequence(bindings[id])
		sc.SetKey(ks)
		ks.Delete()
	}
	if p.pathBar != nil {
		p.pathBar.SetEditShortcutHint(bindings["edit_path"])
	}
}

func (p *filePane) alive() bool {
	return p != nil && p.container != nil && p.container.Alive()
}

func (p *filePane) focusActiveView() {
	if !p.alive() {
		return
	}
	if p.searchActive && p.searchView != nil && p.searchView.Widget().Alive() {
		p.searchView.Widget().SetFocus()
		return
	}
	if p.fileTree != nil && p.fileTree.Widget().Alive() {
		p.fileTree.Widget().SetFocus()
	}
}

func (p *filePane) navigate(rawURL string) {
	u := bridge.NormalizeLocationURL(rawURL)
	if u == "" || bridge.IsExcludedScheme(u) {
		return
	}
	if u == p.loadedURL {
		if p.searchActive || (p.searchBar != nil && p.searchBar.IsVisible()) {
			p.closeSearch()
		}
		return
	}
	p.pushHistory(u)
	p.loadLocation(u)
}

func (p *filePane) goBack() bool {
	if p.histIndex <= 0 {
		return false
	}
	p.histIndex--
	p.loadLocation(p.history[p.histIndex])
	return true
}

func (p *filePane) goForward() bool {
	if p.histIndex+1 >= len(p.history) {
		return false
	}
	p.histIndex++
	p.loadLocation(p.history[p.histIndex])
	return true
}

func (p *filePane) goUp() bool {
	if !hasParentURL(p.loadedURL) {
		return false
	}
	parent := bridge.NormalizeLocationURL(kiocore.UpUrl(p.loadedURL))
	if parent == "" || parent == p.loadedURL {
		return false
	}
	p.navigate(parent)
	return true
}

func (p *filePane) pushHistory(u string) {
	if p.histIndex >= 0 && p.histIndex < len(p.history)-1 {
		p.history = p.history[:p.histIndex+1]
	}
	p.history = append(p.history, u)
	p.histIndex = len(p.history) - 1
}

func (p *filePane) handleRedirect(oldURL, newURL string) {
	if !p.alive() || !p.win.win.Alive() {
		return
	}
	newURL = bridge.NormalizeLocationURL(newURL)
	if newURL == "" || bridge.IsExcludedScheme(newURL) || newURL == p.loadedURL {
		return
	}
	if oldURL != "" && bridge.NormalizeLocationURL(oldURL) != p.loadedURL {
		return
	}
	prevURL := p.loadedURL
	p.loadedURL = newURL
	if p.histIndex >= 0 && p.histIndex < len(p.history) {
		if p.histIndex > 0 && p.history[p.histIndex-1] == newURL {
			p.history = append(p.history[:p.histIndex], p.history[p.histIndex+1:]...)
			p.histIndex--
		} else {
			p.history[p.histIndex] = newURL
		}
	}
	p.pathBar.SetURL(newURL)
	if !isSameSchemeOpaqueRedirect(prevURL, newURL) {
		p.placesURL = newURL
	}
	if p == p.win.activePane {
		p.win.win.SetWindowTitle(windowTitle(newURL))
		if !isSameSchemeOpaqueRedirect(prevURL, newURL) {
			p.win.placesView.SetUrl(newURL)
		}
		p.win.updateNavButtons()
	}
	p.refreshFreeSpace(newURL)
}

func (p *filePane) loadLocation(u string) {
	if !p.alive() || !p.win.win.Alive() {
		return
	}
	u = bridge.NormalizeLocationURL(u)
	p.loadedURL = u
	p.placesURL = u
	p.pathBar.SetURL(u)
	p.stopRecursiveSearch()
	if p.searchBar != nil && p.searchBar.IsVisible() {
		prev := p.searchInput.BlockSignals(true)
		p.searchInput.Clear()
		p.searchInput.BlockSignals(prev)
		p.searchBar.SetVisible(false)
		p.fileTree.SetFilter("")
	}
	p.fileTree.OpenURL(u)
	if p == p.win.activePane {
		p.win.win.SetWindowTitle(windowTitle(u))
		p.win.placesView.SetUrl(u)
		p.win.updateNavButtons()
	}
	p.refreshFreeSpace(u)
}

func (p *filePane) refresh() {
	if !p.alive() {
		return
	}
	p.fileTree.Reload()
	if p.searchActive {
		p.startRecursiveSearch()
	}
	if p.loadedURL != "" {
		p.refreshFreeSpace(p.loadedURL)
	}
}

func (p *filePane) toggleSearch() {
	if p.searchBar.IsVisible() {
		p.closeSearch()
		return
	}
	p.searchBar.SetVisible(true)
	p.searchInput.SetFocus()
	p.searchInput.SelectAll()
}

func (p *filePane) closeSearch() {
	p.stopRecursiveSearch()
	if !p.searchBar.IsVisible() {
		return
	}
	p.searchInput.Clear()
	p.searchBar.SetVisible(false)
	p.fileTree.Widget().SetFocus()
}

func (p *filePane) onSearchTextChanged(text string) {
	query := strings.TrimSpace(text)
	if query == "" {
		p.stopRecursiveSearch()
		p.fileTree.SetFilter("")
		return
	}
	if _, ok := bridge.LocalPath(p.loadedURL); ok {
		p.fileTree.SetFilter("")
		p.searchActive = true
		p.stack.SetCurrentWidget(p.searchView.Widget())
		p.cancelSearch()
		p.searchView.SetResults(nil)
		p.searchProg = search.Progress{Done: false}
		if p == p.win.activePane {
			p.win.updateSearchStatus(p)
		}
		p.searchTimer.Start()
		return
	}
	// Fallback for non-local KIO locations (e.g. trash:/, sftp://).
	p.stopRecursiveSearch()
	p.fileTree.SetFilter(text)
}

func (p *filePane) cancelSearch() {
	if p.searchTimer != nil && p.searchTimer.Alive() {
		p.searchTimer.Stop()
	}
	p.searchGen++
	if p.searchCancel != nil {
		p.searchCancel()
		p.searchCancel = nil
	}
}

func (p *filePane) stopRecursiveSearch() {
	p.cancelSearch()
	wasActive := p.searchActive
	p.searchActive = false
	p.searchProg = search.Progress{}
	if p.searchView != nil && p.searchView.Widget().Alive() {
		p.searchView.SetResults(nil)
	}
	if p.stack != nil && p.stack.Alive() && p.fileTree != nil && p.fileTree.Widget().Alive() {
		p.stack.SetCurrentWidget(p.fileTree.Widget())
	}
	if wasActive && p.fileTree != nil && p.fileTree.Widget().Alive() && p == p.win.activePane {
		p.win.updateStatus(p, p.fileTree.Status())
	}
}

func (p *filePane) startRecursiveSearch() {
	if !p.searchActive || !p.alive() || !p.win.win.Alive() {
		return
	}
	query := strings.TrimSpace(p.searchInput.Text())
	rootDir, ok := bridge.LocalPath(p.loadedURL)
	if !ok || query == "" {
		return
	}

	p.cancelSearch()
	gen := p.searchGen
	ctx, cancel := context.WithCancel(context.Background())
	p.searchCancel = cancel

	opts := search.Options{
		RootDir:    rootDir,
		Query:      query,
		ShowHidden: p.fileTree.ShowHidden(),
		MaxDepth:   p.win.cfg.Search.MaxDepth,
	}

	go func() {
		defer cancel()
		search.Walk(ctx, opts, func(prog search.Progress) {
			qute.Post(func() {
				if gen != p.searchGen || !p.alive() || !p.win.win.Alive() || !p.searchActive {
					return
				}
				p.searchProg = prog
				p.searchView.SetResults(prog.Results)
				if p == p.win.activePane {
					p.win.updateSearchStatus(p)
				}
			})
		})
	}()
}

func (p *filePane) refreshFreeSpace(u string) {
	p.freeSpaceID++
	gen := p.freeSpaceID
	p.hasFreeSpace = false
	if p == p.win.activePane && p.win.statusRight.Alive() {
		p.win.statusRight.SetText("")
	}
	ops.QueryFreeSpace(u, func(avail, _ uint64, ok bool) {
		if gen != p.freeSpaceID || !p.alive() || !p.win.win.Alive() {
			return
		}
		if !ok {
			p.hasFreeSpace = false
			if p == p.win.activePane && p.win.statusRight.Alive() {
				p.win.statusRight.SetText("")
			}
			return
		}
		p.freeSpaceAvail = avail
		p.hasFreeSpace = true
		if p == p.win.activePane {
			p.win.updateFreeSpaceLabel(p)
		}
	})
}

func (p *filePane) targetDirURL() string {
	if p.searchActive {
		sel := p.searchView.SelectedResults()
		if len(sel) == 1 {
			if sel[0].IsDir {
				return bridge.NormalizeLocationURL(sel[0].URL)
			}
			if up := bridge.NormalizeLocationURL(kiocore.UpUrl(sel[0].URL)); up != "" {
				return up
			}
		}
		return p.loadedURL
	}
	return p.fileTree.TargetDirURL()
}

func (p *filePane) selectedURLs() []string {
	if p.searchActive {
		return p.searchView.SelectedURLs()
	}
	return p.fileTree.SelectedURLs()
}

func (p *filePane) selectedItems() []*kiocore.KFileItem {
	if p.searchActive {
		return p.searchView.SelectedKFileItems()
	}
	return p.fileTree.SelectedItems()
}

func (p *filePane) cleanup() {
	if p == nil {
		return
	}
	p.cancelSearch()
	if p.searchView != nil {
		p.searchView.Cleanup()
	}
}

func (p *filePane) destroy() {
	if p == nil {
		return
	}
	p.cleanup()
	if p.container != nil && p.container.Alive() {
		p.container.Hide()
		p.container.SetParent(nil)
		p.container.DeleteLater()
	}
}
