package app

import (
	"github.com/nomad-software/scout/internal/icons"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
)

// toolButtonWidth sets the minimum toolbar button width so short labels
// (Up, New, Quit) stay evenly proportioned with the rest.
const toolButtonWidth = 80

// toolbarLine is the opacity (out of 255) of the 1px divider painted along the
// bottom edge of the toolbar.
const toolbarLine = 60

// toolbarWidget is the window's QToolBar, painting a subtle bottom divider
// since it lives inside the central widget rather than a QMainWindow tool area.
type toolbarWidget struct {
	qtwidgets.QToolBarBase
}

func (b *toolbarWidget) PaintEvent(ev *qtgui.QPaintEvent) {
	b.Super().PaintEvent(ev)
	qtgui.PaintOn(b, func(p *qtgui.QPainter) {
		pal := b.Palette()
		c := pal.Color(qtgui.QPaletteWindowText)
		pal.Delete()
		c.A = toolbarLine
		p.FillRect(qtcore.QRect{Y: b.Height() - 1, Width: b.Width(), Height: 1}, c)
	})
}

// tipFilter suppresses Qt tooltips on installed widgets.
type tipFilter struct {
	qtcore.QObjectBase
}

func (f *tipFilter) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	return ev.Type() == qtcore.QEventToolTip
}

// suppressTooltips installs a single tipFilter parented to parent on all widgets.
func suppressTooltips(parent qtcore.QObjectLike, widgets ...qtwidgets.QWidgetLike) {
	f := &tipFilter{}
	qtcore.NewQObjectWith(f, parent)
	for _, w := range widgets {
		if w != nil {
			w.AsQWidget().InstallEventFilter(f)
		}
	}
}

type toolbarActionSpec struct {
	id    string
	label string
	icon  string
}

var toolbarActionSpecs = []toolbarActionSpec{
	{id: "back", label: "Back", icon: icons.Back},
	{id: "forward", label: "Forward", icon: icons.Forward},
	{id: "up", label: "Up", icon: icons.Up},
	{id: "new", label: "New", icon: icons.New},
	{id: "split", label: "Split", icon: icons.Split},
	{id: "views", label: "Views", icon: icons.Views},
	{id: "search", label: "Search", icon: icons.Search},
	{id: "settings", label: "Settings", icon: icons.Settings},
	{id: "quit", label: "Close", icon: icons.Quit},
}

type shortcutSpec struct {
	id    string
	label string
}

// shortcutSpecs lists every configurable action in the order shown in the
// Settings dialog's Keyboard Shortcuts tab.
var shortcutSpecs = []shortcutSpec{
	{id: "back", label: "Back"},
	{id: "forward", label: "Forward"},
	{id: "up", label: "Up"},
	{id: "edit_path", label: "Edit Path"},
	{id: "refresh", label: "Refresh"},
	{id: "new", label: "New Folder"},
	{id: "new_file", label: "New Empty File"},
	{id: "copy", label: "Copy"},
	{id: "cut", label: "Cut"},
	{id: "paste", label: "Paste"},
	{id: "rename", label: "Rename"},
	{id: "trash", label: "Move to Trash"},
	{id: "undo", label: "Undo"},
	{id: "properties", label: "Properties"},
	{id: "search", label: "Search"},
	{id: "split", label: "Split View"},
	{id: "views", label: "Save View"},
	{id: "switch_pane", label: "Switch Pane"},
	{id: "toggle_hidden", label: "Show Hidden Files"},
	{id: "toggle_toolbar", label: "Show Toolbar"},
	{id: "settings", label: "Settings"},
	{id: "quit", label: "Close"},
}

func keySequence(text string) *qtgui.QKeySequence {
	return qtgui.NewQKeySequenceWithKey(text)
}

// toolbarLayout defines the exact toolbar button order, with "" as a separator.
var toolbarLayout = []string{
	"back", "forward", "up", "",
	"new", "",
	"split", "views", "",
	"search", "",
	"settings", "",
	"quit",
}

func (w *MainWindow) makeActions() {
	for _, spec := range toolbarActionSpecs {
		act := qtgui.NewQActionWithText(spec.label, w.win)
		act.SetIconText(spec.label)
		if spec.id == "split" {
			act.SetCheckable(true)
		}
		ic := toolbarIcon(spec.icon)
		act.SetIcon(ic)
		ic.Delete()
		act.SetShortcutContext(qtcore.WindowShortcut)
		w.win.AddAction(act)
		id := spec.id
		act.OnTriggered(func(bool) { w.runAction(id) })
		w.acts[id] = act
	}
}

func (w *MainWindow) makeToolbar(parent qtwidgets.QWidgetLike) *qtwidgets.QToolBar {
	tb := qtwidgets.NewQToolBarWithTitleWith(&toolbarWidget{}, "Toolbar", parent)
	tb.SetObjectName("scoutToolbar")
	tb.SetMovable(false)
	tb.SetFloatable(false)
	tb.SetToolButtonStyle(qtcore.ToolButtonTextUnderIcon)
	tb.SetIconSize(qtcore.QSize{Width: 32, Height: 32})
	tb.SetFocusPolicy(qtcore.NoFocus)
	tb.SetContextMenuPolicy(qtcore.PreventContextMenu)

	var btns []qtwidgets.QWidgetLike
	for _, id := range toolbarLayout {
		if id == "" {
			tb.AddSeparator()
			continue
		}
		act := w.acts[id]
		tb.AddAction(act)
		btn := tb.WidgetForAction(act)
		btn.SetObjectName("toolbar_" + id)
		btn.SetFocusPolicy(qtcore.NoFocus)
		btn.SetMinimumWidth(toolButtonWidth)
		btns = append(btns, btn)
	}
	suppressTooltips(tb, btns...)

	// Give the New button a split popup menu for New Folder / New Empty File.
	newMenu := qtwidgets.NewQMenu(tb)
	newMenu.SetObjectName("newMenu")
	newFolderAct := newMenu.AddActionText("New Folder…")
	newFolderAct.OnTriggered(func(bool) { w.promptNewFolder() })
	newFileAct := newMenu.AddActionText("New Empty File…")
	newFileAct.OnTriggered(func(bool) { w.promptNewFile() })

	newBtn := qtwidgets.QToolButtonCast(tb.WidgetForAction(w.acts["new"]))
	newBtn.SetMenu(newMenu)
	newBtn.SetPopupMode(qtwidgets.QToolButtonMenuButtonPopup)

	// Give the Views button a split popup menu to select saved views while
	// clicking the button itself saves the current view.
	w.viewsMenu = qtwidgets.NewQMenu(tb)
	w.viewsMenu.SetObjectName("viewsMenu")
	w.viewsMenu.OnAboutToShow(w.rebuildViewsMenu)
	w.rebuildViewsMenu()

	viewsBtn := qtwidgets.QToolButtonCast(tb.WidgetForAction(w.acts["views"]))
	viewsBtn.SetMenu(w.viewsMenu)
	viewsBtn.SetPopupMode(qtwidgets.QToolButtonMenuButtonPopup)

	return tb
}
