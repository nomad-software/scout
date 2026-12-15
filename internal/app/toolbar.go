package app

import (
	"github.com/nomad-software/fml/internal/icons"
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
		c := b.Palette().Color(qtgui.QPaletteWindowText)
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
	id       string
	label    string
	icon     string
	shortcut string
}

var toolbarActionSpecs = []toolbarActionSpec{
	{id: "back", label: "Back", icon: icons.Back, shortcut: "Alt+Left"},
	{id: "forward", label: "Forward", icon: icons.Forward, shortcut: "Alt+Right"},
	{id: "up", label: "Up", icon: icons.Up, shortcut: "Alt+Up"},
	{id: "new", label: "New", icon: icons.New, shortcut: "Ctrl+Shift+N"},
	{id: "search", label: "Search", icon: icons.Search, shortcut: "Ctrl+F"},
	{id: "settings", label: "Settings", icon: icons.Settings, shortcut: "Ctrl+,"},
	{id: "quit", label: "Close", icon: icons.Quit, shortcut: "Ctrl+Q"},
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
		if spec.shortcut != "" {
			act.SetShortcut(qtgui.NewQKeySequenceWithKey(spec.shortcut))
		}
		w.win.AddAction(act)
		id := spec.id
		act.OnTriggered(func(bool) { w.runAction(id) })
		w.acts[id] = act
	}
}

func (w *MainWindow) makeToolbar(parent qtwidgets.QWidgetLike) *qtwidgets.QToolBar {
	tb := qtwidgets.NewQToolBarWithTitleWith(&toolbarWidget{}, "Toolbar", parent)
	tb.SetObjectName("fmlToolbar")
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
