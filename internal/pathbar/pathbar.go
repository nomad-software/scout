package pathbar

import (
	"net/url"
	"strings"

	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/scout/internal/bridge"
)

// Segment is one clickable path component in the breadcrumb bar.
type Segment struct {
	Label string
	URL   string
}

// Segments splits a normalized URL into full-path breadcrumb segments.
// For local paths (file:///home/gary/src), Segment 0 is "/" and subsequent
// segments are "home", "gary", "src".
func Segments(rawURL string) []Segment {
	norm := bridge.NormalizeLocationURL(rawURL)
	if norm == "" {
		return nil
	}
	u, err := url.Parse(norm)
	if err != nil || u.Opaque != "" {
		return []Segment{{Label: norm, URL: norm}}
	}

	var rootLabel, rootURL string
	if u.Scheme == "file" && (u.Host == "" || strings.EqualFold(u.Host, "localhost")) {
		rootLabel = "/"
		rootURL = "file:///"
	} else {
		rootCopy := *u
		rootCopy.Path = "/"
		rootCopy.RawPath = ""
		rootCopy.RawQuery = ""
		rootCopy.Fragment = ""
		rootURL = rootCopy.String()
		if u.Host != "" {
			if u.User != nil && u.User.Username() != "" {
				rootLabel = u.Scheme + "://" + u.User.Username() + "@" + u.Host + "/"
			} else {
				rootLabel = u.Scheme + "://" + u.Host + "/"
			}
		} else {
			rootLabel = u.Scheme + ":/"
		}
	}

	out := []Segment{{Label: rootLabel, URL: rootURL}}

	trimmed := strings.Trim(u.Path, "/")
	if trimmed == "" {
		return out
	}

	parts := strings.Split(trimmed, "/")
	accPath := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		accPath += "/" + part
		segURL := *u
		segURL.Path = accPath
		segURL.RawPath = ""
		segURL.RawQuery = ""
		segURL.Fragment = ""
		out = append(out, Segment{
			Label: part,
			URL:   bridge.FormatURL(&segURL),
		})
	}
	return out
}

// EditableText converts a URL into the human-friendly string shown when editing:
// local file:// URLs become plain filesystem paths (/home/gary/src), while
// remote/virtual KIO URLs remain full URLs (trash:/, sftp://...).
func EditableText(rawURL string) string {
	norm := bridge.NormalizeLocationURL(rawURL)
	if lp, ok := bridge.LocalPath(norm); ok {
		return lp
	}
	return norm
}

// PathBar is built directly on a native QLineEdit (zero custom painting).
// In breadcrumb mode, a transparent QScrollArea sits inside the QLineEdit
// displaying clickable path segments separated by plain "/" labels alongside an
// always-visible Edit button on the right. Clicking the Edit button (or Ctrl+L)
// hides the breadcrumb overlay so the user edits directly in the native QLineEdit.
type PathBar struct {
	edit    *qtwidgets.QLineEdit
	lay     *qtwidgets.QHBoxLayout
	scroll  *qtwidgets.QScrollArea
	editBtn *qtwidgets.QToolButton
	innerH  int

	currentURL      string
	editing         bool
	activeHighlight bool
	onNavigate      func(rawURL string)
	onCancel        func()
	onInteract      func()
}

// extraBarHeight adds a slight vertical bump above the native QLineEdit height
// so breadcrumb segments and the Edit button have comfortable top/bottom room.
const extraBarHeight = 4

// paletteFilter tracks application palette, style, resize, and interaction events
// so PathBar keeps its breadcrumb background, spacing, right-edge scroll, and
// active-pane state aligned with the UI.
type paletteFilter struct {
	qtcore.QObjectBase
	onPaletteChange func()
	onStyleChange   func()
	onResize        func()
	onInteract      func()
}

func (f *paletteFilter) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	switch ev.Type() {
	case qtcore.QEventApplicationPaletteChange:
		if f.onPaletteChange != nil {
			f.onPaletteChange()
		}
	case qtcore.QEventStyleChange:
		if f.onStyleChange != nil {
			f.onStyleChange()
		}
	case qtcore.QEventResize:
		if f.onResize != nil {
			f.onResize()
		}
	case qtcore.QEventMouseButtonPress, qtcore.QEventFocusIn:
		if f.onInteract != nil {
			f.onInteract()
		}
	}
	return false
}

func setArrowCursor(w qtwidgets.QWidgetLike) {
	c := qtgui.NewQCursorWithCursorShape(qtcore.ArrowCursor)
	defer c.Delete()
	w.AsQWidget().SetCursor(c)
}

// New constructs a PathBar parented to parent using a real native QLineEdit.
func New(parent qtwidgets.QWidgetLike, editIcon *qtgui.QIcon) *PathBar {
	pb := &PathBar{}

	edit := qtwidgets.NewQLineEdit(parent)
	edit.SetObjectName("pathLineEdit")
	barH := edit.SizeHint().Height + extraBarHeight
	innerH := barH - 6
	if innerH < 22 {
		innerH = 22
		barH = innerH + 6
	}
	edit.SetFixedHeight(barH)

	lay := qtwidgets.NewQHBoxLayout(edit)
	lay.SetContentsMargins(qtcore.QMargins{Left: 4, Top: 3, Right: 4, Bottom: 3})
	lay.SetSpacing(2)

	// Breadcrumb overlay: frameless transparent QScrollArea inside the native QLineEdit.
	scroll := qtwidgets.NewQScrollArea(edit)
	scroll.SetObjectName("pathBarScroll")
	scroll.SetFrameShape(qtwidgets.QFrameNoFrame)
	scroll.SetWidgetResizable(true)
	scroll.SetHorizontalScrollBarPolicy(qtcore.ScrollBarAlwaysOff)
	scroll.SetVerticalScrollBarPolicy(qtcore.ScrollBarAlwaysOff)
	scroll.SetAutoFillBackground(false)
	scroll.Viewport().SetAutoFillBackground(false)
	scroll.SetFixedHeight(innerH)

	// Always-visible Edit button on the right inside the native QLineEdit.
	editBtn := qtwidgets.NewQToolButton(edit)
	editBtn.SetObjectName("pathEditButton")
	editBtn.SetCheckable(true)
	editBtn.SetAutoRaise(true)
	editBtn.SetFocusPolicy(qtcore.NoFocus)
	setArrowCursor(editBtn)
	editBtn.SetToolTip("Edit path (Ctrl+L)")
	editBtn.SetFixedHeight(innerH)
	btnW := innerH
	if editIcon != nil && !editIcon.IsNull() {
		editBtn.SetIcon(editIcon)
		editBtn.SetIconSize(qtcore.QSize{Width: 16, Height: 16})
		editBtn.SetFixedWidth(innerH)
	} else {
		editBtn.SetText("Edit")
		if w := editBtn.SizeHint().Width; w > btnW {
			btnW = w
		}
	}
	// Reserve room on the right so typed text in edit mode never overlaps the Edit button.
	edit.SetTextMargins(qtcore.QMargins{Right: btnW + 4})

	// Layout indices:
	//   0: breadcrumb scroll area (stretch=1 in breadcrumb mode, hidden in edit mode)
	//   1: spacer (stretch=0 in breadcrumb mode, stretch=1 in edit mode so editBtn
	//      stays pinned right while clicks pass straight through to the QLineEdit)
	//   2: always-visible Edit button
	lay.AddWidgetFull(scroll, 1, qtcore.AlignVCenter)
	lay.AddStretchFull(0)
	lay.AddWidgetFull(editBtn, 0, qtcore.AlignVCenter)

	pb.edit = edit
	pb.lay = lay
	pb.scroll = scroll
	pb.editBtn = editBtn
	pb.innerH = innerH

	pb.applyBreadcrumbMode()

	pf := &paletteFilter{
		onPaletteChange: pb.RefreshPalette,
		onStyleChange: func() {
			pb.RefreshPalette()
			if pb.currentURL != "" && pb.edit.Alive() {
				pb.rebuildCrumbs()
			}
		},
		onInteract: pb.notifyInteract,
	}
	qtcore.NewQObjectWith(pf, edit)
	edit.InstallEventFilter(pf)

	scrollResize := &paletteFilter{
		onResize: pb.scrollToEnd,
	}
	qtcore.NewQObjectWith(scrollResize, scroll)
	scroll.InstallEventFilter(scrollResize)

	vpInteract := &paletteFilter{
		onInteract: pb.notifyInteract,
	}
	qtcore.NewQObjectWith(vpInteract, scroll)
	scroll.Viewport().InstallEventFilter(vpInteract)

	edit.OverridePaintEvent(func(super func(*qtgui.QPaintEvent), ev *qtgui.QPaintEvent) {
		super(ev)
		if !pb.activeHighlight {
			return
		}
		qtgui.PaintOn(edit, func(p *qtgui.QPainter) {
			pal := qtgui.QGuiApplicationPalette()
			c := pal.Color(qtgui.QPaletteHighlight)
			pal.Delete()
			p.SetRenderHint(qtgui.QPainterAntialiasing)
			pen := qtgui.NewQPenWithColor(c)
			pen.SetWidthF(2.0)
			p.SetPen(pen)
			pen.Delete()
			p.SetBrushStyle(qtcore.NoBrush)
			r := edit.Rect()
			rect := qtcore.QRectF{
				X:      float64(r.X) + 1.0,
				Y:      float64(r.Y) + 1.0,
				Width:  float64(r.Width) - 2.0,
				Height: float64(r.Height) - 2.0,
			}
			p.DrawRoundedRectF(rect, 3.0, 3.0)
		})
	})

	editBtn.OnClicked(func(checked bool) {
		pb.notifyInteract()
		pb.SetEditing(checked)
		if !checked && pb.onCancel != nil {
			pb.onCancel()
		}
	})

	edit.OnReturnPressed(func() {
		if !pb.editing {
			return
		}
		text := strings.TrimSpace(edit.Text())
		pb.SetEditing(false)
		if text != "" {
			if pb.onNavigate != nil {
				pb.onNavigate(text)
			}
		} else if pb.onCancel != nil {
			pb.onCancel()
		}
	})

	edit.OverrideKeyPressEvent(func(super func(*qtgui.QKeyEvent), e *qtgui.QKeyEvent) {
		if !pb.editing {
			e.Ignore()
			return
		}
		if qtcore.Key(e.Key()) == qtcore.Key_Escape {
			pb.SetEditing(false)
			if pb.onCancel != nil {
				pb.onCancel()
			}
			return
		}
		super(e)
	})

	edit.OverrideFocusOutEvent(func(super func(*qtgui.QFocusEvent), e *qtgui.QFocusEvent) {
		super(e)
		if !pb.editing {
			return
		}
		switch e.Reason() {
		case qtcore.PopupFocusReason, qtcore.ActiveWindowFocusReason:
			return
		}
		pb.SetEditing(false)
	})

	return pb
}

// Widget returns the outer PathBar widget (a native QLineEdit) for placement in a layout.
func (pb *PathBar) Widget() *qtwidgets.QWidget {
	return pb.edit.AsQWidget()
}

// EditButton returns the always-visible Edit toggle button on the right.
func (pb *PathBar) EditButton() *qtwidgets.QToolButton {
	return pb.editBtn
}

// LineEdit returns the underlying native QLineEdit.
func (pb *PathBar) LineEdit() *qtwidgets.QLineEdit {
	return pb.edit
}

// OnNavigate registers a callback invoked when the user clicks a breadcrumb
// segment or presses Enter in text edit mode.
func (pb *PathBar) OnNavigate(f func(rawURL string)) {
	pb.onNavigate = f
}

// OnCancel registers a callback invoked when the user presses Esc in text edit mode.
func (pb *PathBar) OnCancel(f func()) {
	pb.onCancel = f
}

// OnInteract registers a callback invoked when the user clicks or focuses any
// part of the path bar (breadcrumb segments, edit button, or text field).
func (pb *PathBar) OnInteract(f func()) {
	pb.onInteract = f
}

func (pb *PathBar) notifyInteract() {
	if pb.onInteract != nil {
		pb.onInteract()
	}
}

// SetActiveHighlight toggles the theme-accent outline drawn around the path
// bar border to indicate the focused pane in split view.
func (pb *PathBar) SetActiveHighlight(active bool) {
	if pb.activeHighlight == active {
		return
	}
	pb.activeHighlight = active
	if pb.edit != nil && pb.edit.Alive() {
		pb.edit.Update()
	}
}

// ActiveHighlight reports whether the active-pane accent outline is enabled.
func (pb *PathBar) ActiveHighlight() bool {
	return pb.activeHighlight
}

// IsEditing reports whether the path bar is currently in text-only edit mode.
func (pb *PathBar) IsEditing() bool {
	return pb.editing
}

// SetURL updates the displayed path and exits text edit mode if active.
func (pb *PathBar) SetURL(rawURL string) {
	if !pb.edit.Alive() {
		return
	}
	pb.currentURL = bridge.NormalizeLocationURL(rawURL)
	pb.rebuildCrumbs()
	if pb.editing {
		pb.SetEditing(false)
	}
}

// SetEditing switches between breadcrumb mode (false) and text-only edit mode (true).
// The Edit button remains visible in both modes.
func (pb *PathBar) SetEditing(editing bool) {
	if !pb.edit.Alive() {
		return
	}
	pb.editing = editing
	pb.editBtn.SetChecked(editing)
	if editing {
		pb.applyEditMode()
	} else {
		pb.applyBreadcrumbMode()
	}
}

// SetEditShortcutHint updates the Edit button tooltip to reflect the active shortcut.
func (pb *PathBar) SetEditShortcutHint(shortcut string) {
	if !pb.editBtn.Alive() {
		return
	}
	if shortcut == "" {
		pb.editBtn.SetToolTip("Edit path")
		return
	}
	pb.editBtn.SetToolTip("Edit path (" + shortcut + ")")
}

// RefreshPalette re-applies the breadcrumb background tint from the active
// application palette so PathBar tracks runtime theme and system palette changes.
func (pb *PathBar) RefreshPalette() {
	if !pb.edit.Alive() {
		return
	}
	if !pb.editing {
		pb.applyBreadcrumbPalette()
	}
	if pb.activeHighlight {
		pb.edit.Update()
	}
}

func (pb *PathBar) scrollToEnd() {
	if pb.editing || !pb.scroll.Alive() {
		return
	}
	hbar := pb.scroll.HorizontalScrollBar()
	if hbar != nil && hbar.Alive() {
		hbar.SetValue(hbar.Maximum())
	}
}

func (pb *PathBar) applyBreadcrumbPalette() {
	// Match KUrlNavigator's non-dark native breadcrumb fill (AlternateBase)
	// while letting the native QLineEdit draw its standard rounded border.
	pal := qtgui.QGuiApplicationPalette()
	defer pal.Delete()
	pal.SetColor(qtgui.QPaletteBase, pal.Color(qtgui.QPaletteAlternateBase))
	pb.edit.SetPalette(pal)
}

func (pb *PathBar) applyBreadcrumbMode() {
	if pb.edit.HasFocus() {
		pb.edit.ClearFocus()
	}
	pb.edit.SetText("")
	pb.edit.SetFocusPolicy(qtcore.NoFocus)
	pb.edit.SetContextMenuPolicy(qtcore.PreventContextMenu)
	setArrowCursor(pb.edit)
	pb.applyBreadcrumbPalette()
	pb.scroll.SetVisible(true)
	pb.lay.SetStretch(0, 1)
	pb.lay.SetStretch(1, 0)
	qute.Post(pb.scrollToEnd)
}

func (pb *PathBar) applyEditMode() {
	pb.scroll.SetVisible(false)
	pb.lay.SetStretch(0, 0)
	pb.lay.SetStretch(1, 1)
	defaultPal := qtgui.NewQPalette()
	defer defaultPal.Delete()
	pb.edit.SetPalette(defaultPal)
	pb.edit.SetContextMenuPolicy(qtcore.DefaultContextMenu)
	pb.edit.SetFocusPolicy(qtcore.StrongFocus)
	pb.edit.UnsetCursor()
	pb.edit.SetText(EditableText(pb.currentURL))
	pb.edit.SetFocus()
	pb.edit.SelectAll()
}

func (pb *PathBar) rebuildCrumbs() {
	if !pb.edit.Alive() || !pb.scroll.Alive() {
		return
	}
	if old := pb.scroll.TakeWidget(); old != nil {
		old.Hide()
		old.DeleteLater()
	}

	container := qtwidgets.NewQWidget(nil)
	container.SetObjectName("pathBarCrumbs")
	container.SetAutoFillBackground(false)
	lay := qtwidgets.NewQHBoxLayout(container)
	lay.SetContentsMargins(qtcore.QMargins{})
	lay.SetSpacing(0)

	itemH := pb.innerH

	// Measure one side of horizontal padding the active style gives a segment button
	// so the root "/" and every "/" separator have equal visual whitespace on both sides.
	probeBtn := qtwidgets.NewQToolButton(container)
	probeBtn.SetAutoRaise(true)
	probeBtn.SetText("home")
	probeFM := probeBtn.FontMetrics()
	slashW := probeFM.HorizontalAdvance("/")
	btnPad := (probeBtn.SizeHint().Width - probeFM.HorizontalAdvance("home")) / 2
	probeFM.Delete()
	probeBtn.Hide()
	probeBtn.DeleteLater()
	if btnPad < 4 {
		btnPad = 4
	}

	const rootHalfPad = 1 // horizontal padding on each side of "/" inside the root button

	segs := Segments(pb.currentURL)
	for i, seg := range segs {
		// Insert plain "/" text separator between non-root segments (never a menu).
		// Segment 0 for file:// is already "/", so don't double-slash before segment 1.
		if i > 0 && !strings.HasSuffix(segs[i-1].Label, "/") {
			sep := qtwidgets.NewQLabelWithText("/", container)
			sep.SetObjectName("pathSep")
			sep.SetAlignment(qtcore.AlignCenter)
			sep.SetFixedWidth(slashW + rootHalfPad*2)
			sep.SetFixedHeight(itemH)
			lay.AddWidget(sep)
		}

		if i == 0 && seg.Label == "/" {
			lay.AddSpacing(btnPad)
		}

		btn := qtwidgets.NewQToolButton(container)
		btn.SetObjectName("pathSegment")
		// Escape '&' so Qt does not treat directory names like "R&D" as mnemonics.
		btn.SetText(strings.ReplaceAll(seg.Label, "&", "&&"))
		btn.SetAutoRaise(true)
		btn.SetFocusPolicy(qtcore.NoFocus)
		btn.SetContextMenuPolicy(qtcore.PreventContextMenu)
		btn.SetFixedHeight(itemH)
		if seg.Label == "/" {
			btn.SetFixedWidth(slashW + rootHalfPad*2)
		}

		targetURL := seg.URL
		btn.OnClicked(func(bool) {
			pb.notifyInteract()
			if pb.onNavigate != nil {
				pb.onNavigate(targetURL)
			}
		})
		lay.AddWidget(btn)
	}

	lay.AddStretch()
	pb.scroll.SetWidget(container)
	// QScrollArea::setWidget unconditionally sets autoFillBackground(true) on its
	// child, which would paint an opaque Window-colored slab over the QLineEdit.
	container.SetAutoFillBackground(false)
	pb.scroll.Viewport().SetAutoFillBackground(false)

	// Scroll to the rightmost (current) segment after Qt completes the container layout.
	pb.scrollToEnd()
	qute.Post(pb.scrollToEnd)
}
