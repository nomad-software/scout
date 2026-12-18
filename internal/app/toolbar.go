package app

import (
	"github.com/nomad-software/scout/internal/icons"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
)

// toolButtonWidth matches notepad's minimum toolbar button width so short
// labels (Up, New, Quit) stay evenly proportioned with the rest.
const toolButtonWidth = 80

// toolbarLine is the opacity (out of 255) of the 1px divider painted along the
// bottom edge of the toolbar, matching notepad.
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

// tipFilter suppresses Qt's automatic action-text tooltips on toolbar buttons.
type tipFilter struct {
	qtcore.QObjectBase
}

func (f *tipFilter) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	return ev.Type() == qtcore.QEventToolTip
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
	"search", "",
	"settings", "",
	"quit",
}

func (w *MainWindow) makeActions() {
	for _, spec := range toolbarActionSpecs {
		act := qtgui.NewQActionWithText(spec.label, w.win)
		act.SetIconText(spec.label)
		act.SetIcon(toolbarIcon(spec.icon))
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

	noTips := &tipFilter{}
	qtcore.NewQObjectWith(noTips, tb)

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
		btn.InstallEventFilter(noTips)
	}

	// Give the New button a split popup menu just like Open in notepad.
	w.newMenu = qtwidgets.NewQMenu(tb)
	w.newMenu.SetObjectName("newMenu")
	newFolderAct := w.newMenu.AddActionText("New Folder…")
	newFolderAct.OnTriggered(func(bool) { w.promptNewFolder() })
	newFileAct := w.newMenu.AddActionText("New Empty File…")
	newFileAct.OnTriggered(func(bool) { w.promptNewFile() })

	newBtn := qtwidgets.QToolButtonCast(tb.WidgetForAction(w.acts["new"]))
	newBtn.SetMenu(w.newMenu)
	newBtn.SetPopupMode(qtwidgets.QToolButtonMenuButtonPopup)

	return tb
}
