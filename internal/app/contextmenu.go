package app

import (
	"strings"

	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/ops"
	"github.com/nomad-software/scout/internal/search"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
)

func (w *MainWindow) showContextMenu(p *filePane, globalPos qtcore.QPoint, clicked *kiocore.KFileItem) {
	items := p.fileTree.SelectedItems()
	if len(items) == 0 && clicked != nil && !clicked.IsNull() {
		items = []*kiocore.KFileItem{clicked}
	}
	menu := w.buildContextMenu(p, items)
	defer func() {
		if menu.Alive() {
			menu.DeleteLater()
		}
	}()
	menu.ExecAt(globalPos)
}

func (w *MainWindow) showSearchContextMenu(p *filePane, globalPos qtcore.QPoint, clicked *search.Result) {
	if clicked == nil {
		return
	}
	items := p.searchView.SelectedKFileItems()
	if len(items) == 0 {
		if it := kiocore.NewKFileItemWithUrl(clicked.URL); it != nil && !it.IsNull() {
			items = []*kiocore.KFileItem{it}
		}
	}
	if len(items) == 0 {
		return
	}
	menu := w.buildSearchContextMenu(p, items, *clicked)
	defer func() {
		if menu.Alive() {
			menu.DeleteLater()
		}
	}()
	menu.ExecAt(globalPos)
}

func (w *MainWindow) buildSearchContextMenu(p *filePane, items []*kiocore.KFileItem, clicked search.Result) *qtwidgets.QMenu {
	menu := qtwidgets.NewQMenu(w.win)
	menu.SetObjectName("searchResultsContextMenu")

	parentURL := kiocore.UpUrl(clicked.URL)
	defaultDir := parentURL
	if defaultDir == "" {
		defaultDir = p.loadedURL
	}

	// Populate selection items first so addOpenWithMenu operates on an empty menu,
	// then prepend "Open Containing Folder" at the top. Inline rename only operates
	// on the tree view, so disable single-item Rename inside flat search results.
	w.populateSelectionContextMenu(p, menu, items, defaultDir, false)

	if parentURL != "" {
		openFolder := qtgui.NewQActionWithText("Open Containing Folder", menu)
		openFolder.OnTriggered(func(bool) {
			p.closeSearch()
			p.navigate(parentURL)
			p.fileTree.Widget().SetFocus()
		})
		if existing := menu.Actions(); len(existing) > 0 {
			first := existing[0]
			menu.InsertAction(first, openFolder)
			menu.InsertSeparator(first)
		} else {
			menu.AddAction(openFolder)
		}
	}

	ensureSubmenuSpacing(menu)
	return menu
}

func (w *MainWindow) buildContextMenu(p *filePane, items []*kiocore.KFileItem) *qtwidgets.QMenu {
	menu := qtwidgets.NewQMenu(w.win)
	menu.SetObjectName("fileTreeContextMenu")

	if len(items) == 0 {
		w.populateEmptyContextMenu(p, menu)
		ensureSubmenuSpacing(menu)
		return menu
	}

	w.populateSelectionContextMenu(p, menu, items, p.fileTree.TargetDirURL(), true)
	ensureSubmenuSpacing(menu)
	return menu
}

func (w *MainWindow) populateEmptyContextMenu(p *filePane, menu *qtwidgets.QMenu) {
	newFolder := menu.AddActionText("New Folder…")
	newFolder.OnTriggered(func(bool) { w.promptNewFolder() })

	newFile := menu.AddActionText("New Empty File…")
	newFile.OnTriggered(func(bool) { w.promptNewFile() })

	menu.AddSeparator()

	pasteText, canPaste := ops.PasteLabel(p.loadedURL)
	pasteAct := menu.AddActionText(pasteText)
	pasteAct.SetEnabled(canPaste)
	pasteAct.OnTriggered(func(bool) { w.PasteInto(p.loadedURL) })

	undoText := "Undo"
	canUndo := ops.CanUndo()
	if canUndo {
		if t := ops.UndoText(); t != "" {
			undoText = t
		}
	}
	undoAct := menu.AddActionText(undoText)
	undoAct.SetEnabled(canUndo)
	undoAct.OnTriggered(func(bool) { w.Undo() })

	w.appendCustomActions(menu, nil, p.loadedURL)
	w.appendViewsSubmenu(menu)

	menu.AddSeparator()

	props := menu.AddActionText("Properties")
	props.OnTriggered(func(bool) {
		ops.ShowProperties(nil, p.loadedURL, w.win.Ptr())
	})
}

func (w *MainWindow) populateSelectionContextMenu(p *filePane, menu *qtwidgets.QMenu, items []*kiocore.KFileItem, defaultDirURL string, allowSingleRename bool) {
	w.addOpenWithMenu(menu, items)
	menu.AddSeparator()

	urls := urlsFromKFileItems(items)

	cutAct := menu.AddActionText("Cut")
	cutAct.OnTriggered(func(bool) { ops.CopyToClipboard(urls, true) })

	copyAct := menu.AddActionText("Copy")
	copyAct.OnTriggered(func(bool) { ops.CopyToClipboard(urls, false) })

	pasteTarget := defaultDirURL
	isSingleFolder := len(items) == 1 && items[0].IsDir()
	if isSingleFolder {
		pasteTarget = items[0].Url()
	}
	pasteLabel, canPaste := ops.PasteLabel(pasteTarget)
	if isSingleFolder && pasteLabel == "Paste" {
		pasteLabel = "Paste Into Folder"
	}
	pasteAct := menu.AddActionText(pasteLabel)
	pasteAct.SetEnabled(canPaste)
	pasteAct.OnTriggered(func(bool) { w.PasteInto(pasteTarget) })

	menu.AddSeparator()

	renameLabel := "Rename"
	canRename := len(items) >= 1 && allowSingleRename
	if len(items) > 1 {
		renameLabel = "Batch Rename…"
		canRename = true
	}
	renameAct := menu.AddActionText(renameLabel)
	renameAct.SetEnabled(canRename)
	renameAct.OnTriggered(func(bool) {
		if len(items) > 1 {
			w.showBatchRename(items)
			return
		}
		w.RenameSelected()
	})

	trashAct := menu.AddActionText("Move to Trash")
	trashAct.OnTriggered(func(bool) { w.trashURLs(urls) })

	w.appendCustomActions(menu, items, pasteTarget)
	w.appendViewsSubmenu(menu)

	menu.AddSeparator()

	propsAct := menu.AddActionText("Properties")
	propsAct.OnTriggered(func(bool) {
		ops.ShowProperties(items, p.loadedURL, w.win.Ptr())
	})
}

func urlsFromKFileItems(items []*kiocore.KFileItem) []string {
	urls := make([]string, 0, len(items))
	for _, it := range items {
		if it != nil && !it.IsNull() {
			if u := it.Url(); u != "" {
				urls = append(urls, u)
			}
		}
	}
	return urls
}

// addOpenWithMenu adds a single "Open With" submenu populated via KDE's
// KFileItemActions, folding any top-level "Open with <App>" entry into the
// submenu so only the submenu appears at top level.
func (w *MainWindow) addOpenWithMenu(menu *qtwidgets.QMenu, items []*kiocore.KFileItem) {
	fia := kiowidgets.NewKFileItemActions(menu.Ptr())
	fia.SetParentWidget(w.win.Ptr())
	props := kiocore.NewKFileItemListPropertiesWithKFileItems(items)
	defer props.Delete()
	fia.SetItemListProperties(props)

	fia.InsertOpenWithActionsTo(nil, menu.Ptr(), nil)

	// Locate the "Open With" submenu created by KFileItemActions, if any.
	var openWithSub *qtwidgets.QMenu
	for _, child := range menu.Children() {
		if sub := qtwidgets.QMenuCast(child); sub != nil {
			openWithSub = sub
			break
		}
	}

	if openWithSub != nil {
		subActPtr := openWithSub.MenuAction().Ptr()
		var promoted []*qtgui.QAction
		for _, a := range menu.Actions() {
			if a.Ptr() == subActPtr {
				continue
			}
			menu.RemoveAction(a)
			if !a.IsSeparator() {
				a.SetText(stripOpenWithPrefix(a.Text()))
				promoted = append(promoted, a)
			}
		}
		if len(promoted) > 0 {
			existing := openWithSub.Actions()
			var first *qtgui.QAction
			if len(existing) > 0 {
				first = existing[0]
			}
			for _, a := range promoted {
				openWithSub.InsertAction(first, a)
			}
		}
		return
	}

	// KFileItemActions did not create a submenu (0 or 1 associated app).
	// Wrap any inserted actions inside an "Open With" submenu.
	inserted := menu.Actions()
	for _, a := range inserted {
		menu.RemoveAction(a)
	}
	openWithSub = menu.AddMenuTitle("Open With")
	addedAny := false
	for _, a := range inserted {
		if a.IsSeparator() {
			continue
		}
		a.SetText(stripOpenWithPrefix(a.Text()))
		openWithSub.AddAction(a)
		addedAny = true
	}
	if !addedAny {
		urls := urlsFromKFileItems(items)
		other := openWithSub.AddActionText("Other Application…")
		other.OnTriggered(func(bool) {
			ops.ShowOpenWithDialog(urls, w.win.Ptr(), w.showError)
		})
	}
}

func stripOpenWithPrefix(text string) string {
	clean := strings.ReplaceAll(text, "&", "")
	for _, prefix := range []string{"Open with ", "Open With "} {
		if strings.HasPrefix(clean, prefix) {
			return strings.TrimSpace(clean[len(prefix):])
		}
	}
	return text
}

func (w *MainWindow) appendCustomActions(menu *qtwidgets.QMenu, items []*kiocore.KFileItem, dirURL string) {
	var matching []config.CustomAction
	for _, act := range w.cfg.CustomActions {
		if ops.CustomActionMatches(act, items) {
			matching = append(matching, act)
		}
	}
	if len(matching) == 0 {
		return
	}
	menu.AddSeparator()
	for _, act := range matching {
		a := act
		menuAct := menu.AddActionText(a.Name)
		menuAct.OnTriggered(func(bool) {
			ops.RunCustomAction(a, items, dirURL, w.showError)
		})
	}
}

func (w *MainWindow) appendViewsSubmenu(menu *qtwidgets.QMenu) {
	menu.AddSeparator()
	sub := menu.AddMenuTitle("Views")
	sub.SetObjectName("viewsContextSubmenu")

	saveAct := sub.AddActionText("Save View…")
	saveAct.OnTriggered(func(bool) { w.promptSaveView() })

	sub.AddSeparator()
	if len(w.cfg.SavedViews) == 0 {
		empty := sub.AddActionText("No saved views")
		empty.SetEnabled(false)
		return
	}
	for _, view := range w.cfg.SavedViews {
		v := view
		label := strings.ReplaceAll(v.Name, "&", "&&")
		act := sub.AddActionText(label)
		act.OnTriggered(func(bool) { w.ApplyView(v) })
	}
}

// ensureSubmenuSpacing ensures submenu labels have comfortable horizontal
// breathing room before their submenu arrow (some styles like Breeze size a
// menu without shortcuts right up against the submenu indicator).
func ensureSubmenuSpacing(menu *qtwidgets.QMenu) {
	menu.EnsurePolished()
	fm := menu.FontMetrics()
	defer fm.Delete()

	iconSize := menu.Style().PixelMetric(qtwidgets.QStylePM_SmallIconSize)
	if iconSize <= 0 {
		iconSize = 16
	}
	extra := iconSize + fm.Height()*4

	maxNeeded := 0
	for _, child := range menu.Children() {
		sub := qtwidgets.QMenuCast(child)
		if sub == nil {
			continue
		}
		clean := strings.ReplaceAll(sub.Title(), "&", "")
		if w := fm.HorizontalAdvance(clean) + extra; w > maxNeeded {
			maxNeeded = w
		}
	}
	if maxNeeded > menu.SizeHint().Width {
		menu.SetMinimumWidth(maxNeeded)
	}
}
