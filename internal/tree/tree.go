package tree

import (
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiofilewidgets"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
)

// Status describes the current directory item count and selection summary.
type Status struct {
	TotalItems    int
	SelectedCount int
	SelectedFiles int
	SelectedDirs  int
	SelectedBytes uint64
	SelectedName  string
}

// trailingCol is a virtual empty column appended after all KDirModel columns
// (like Dolphin) so the rightmost data column is pulled away from the right edge
// by a fixed trailing gap.
const trailingCol = int(kiowidgets.KDirModelColumnCount)

// displayProxy sits between KDirSortFilterProxyModel and QTreeView to format
// the Size column (hiding folder sizes unless enabled), format the Modified
// column (renamed from Date, showing full absolute timestamps), render
// Permissions in a fixed-width font, apply configurable column alignments,
// suppress tooltips, handle inline rename edits, and expose the trailing
// empty column.
type displayProxy struct {
	qtcore.QIdentityProxyModelBase
	dirModel        *kiowidgets.KDirModel
	sortProxy       *qtcore.QSortFilterProxyModel
	showFolderSizes bool
	sizeFormat      string
	dateFormat      string
	alignments      map[string]string
	onRename        func(item *kiocore.KFileItem, newName string)
}

func cloneAlignments(src map[string]string) map[string]string {
	out := make(map[string]string, len(config.AlignedColumns))
	for _, col := range config.AlignedColumns {
		out[col] = config.DefaultColumnAlignment(col)
		if src != nil {
			switch src[col] {
			case config.AlignLeft, config.AlignRight:
				out[col] = src[col]
			}
		}
	}
	return out
}

func alignmentsEqual(a, b map[string]string) bool {
	for _, col := range config.AlignedColumns {
		av := config.DefaultColumnAlignment(col)
		if a != nil && (a[col] == config.AlignLeft || a[col] == config.AlignRight) {
			av = a[col]
		}
		bv := config.DefaultColumnAlignment(col)
		if b != nil && (b[col] == config.AlignLeft || b[col] == config.AlignRight) {
			bv = b[col]
		}
		if av != bv {
			return false
		}
	}
	return true
}

func (p *displayProxy) alignmentForColumn(col kiowidgets.KDirModelModelColumns) (qtcore.Alignment, bool) {
	var key string
	switch col {
	case kiowidgets.KDirModelSize:
		key = "size"
	case kiowidgets.KDirModelModifiedTime:
		key = "modified"
	case kiowidgets.KDirModelPermissions:
		key = "permissions"
	default:
		return 0, false
	}
	align := config.DefaultColumnAlignment(key)
	if p.alignments != nil {
		switch p.alignments[key] {
		case config.AlignLeft, config.AlignRight:
			align = p.alignments[key]
		}
	}
	if align == config.AlignRight {
		return qtcore.AlignRight | qtcore.AlignVCenter, true
	}
	return qtcore.AlignLeft | qtcore.AlignVCenter, true
}

func (p *displayProxy) ColumnCount(parent *qtcore.QModelIndex) int {
	if p.SourceModel() == nil {
		return 0
	}
	return p.Super().ColumnCount(parent) + 1
}

func (p *displayProxy) RowCount(parent *qtcore.QModelIndex) int {
	if parent != nil && parent.IsValid() && parent.Column() == trailingCol {
		return 0
	}
	return p.Super().RowCount(parent)
}

func (p *displayProxy) HasChildren(parent *qtcore.QModelIndex) bool {
	if parent != nil && parent.IsValid() && parent.Column() == trailingCol {
		return false
	}
	return p.Super().HasChildren(parent)
}

func (p *displayProxy) Index(row, column int, parent *qtcore.QModelIndex) *qtcore.QModelIndex {
	if parent != nil && parent.IsValid() && parent.Column() == trailingCol {
		return qtcore.NewQModelIndex()
	}
	if column == trailingCol {
		col0 := p.Super().Index(row, 0, parent)
		if col0 == nil || !col0.IsValid() {
			return qtcore.NewQModelIndex()
		}
		return p.CreateIndexWithUint64(row, trailingCol, col0.InternalId())
	}
	return p.Super().Index(row, column, parent)
}

func (p *displayProxy) Parent(child *qtcore.QModelIndex) *qtcore.QModelIndex {
	if child != nil && child.IsValid() && child.Column() == trailingCol {
		col0 := p.CreateIndexWithUint64(child.Row(), 0, child.InternalId())
		return p.Super().Parent(col0)
	}
	return p.Super().Parent(child)
}

func (p *displayProxy) Sibling(row, column int, idx *qtcore.QModelIndex) *qtcore.QModelIndex {
	if idx != nil && idx.IsValid() && (column == trailingCol || idx.Column() == trailingCol) {
		return p.Index(row, column, p.Parent(idx))
	}
	return p.Super().Sibling(row, column, idx)
}

func (p *displayProxy) MapToSource(proxyIndex *qtcore.QModelIndex) *qtcore.QModelIndex {
	if proxyIndex != nil && proxyIndex.IsValid() && proxyIndex.Column() == trailingCol {
		return qtcore.NewQModelIndex()
	}
	return p.Super().MapToSource(proxyIndex)
}

func (p *displayProxy) Flags(index *qtcore.QModelIndex) qtcore.ItemFlags {
	if index != nil && index.IsValid() && index.Column() == trailingCol {
		col0 := p.CreateIndexWithUint64(index.Row(), 0, index.InternalId())
		return p.Super().Flags(col0) &^ (qtcore.ItemIsEditable | qtcore.ItemIsDragEnabled | qtcore.ItemIsDropEnabled)
	}
	flags := p.Super().Flags(index)
	if index != nil && index.IsValid() {
		if index.Column() == int(kiowidgets.KDirModelName) {
			flags |= qtcore.ItemIsEditable
		} else {
			flags &^= qtcore.ItemIsEditable
		}
	}
	return flags
}

func (p *displayProxy) SetData(index *qtcore.QModelIndex, value *qtcore.QVariant, role int) bool {
	if role != int(qtcore.EditRole) || index == nil || !index.IsValid() || index.Column() != int(kiowidgets.KDirModelName) {
		return p.Super().SetData(index, value, role)
	}
	newName, _ := value.Value().(string)
	newName = strings.TrimSpace(newName)
	item := p.itemForProxyIndex(index)
	if item == nil || item.IsNull() {
		return false
	}
	if newName == "" || newName == item.Name() || newName == "." || newName == ".." || strings.ContainsAny(newName, "/\x00") {
		return false
	}
	if p.onRename != nil {
		p.onRename(item, newName)
		return true
	}
	return false
}

func (p *displayProxy) HeaderData(section int, orientation qtcore.Orientations, role int) *qtcore.QVariant {
	if qtcore.ItemDataRole(role) == qtcore.ToolTipRole {
		return qtcore.NewQVariant()
	}
	if orientation == qtcore.Horizontal {
		if section == trailingCol {
			if qtcore.ItemDataRole(role) == qtcore.DisplayRole {
				return qtcore.NewQVariantOf("")
			}
			return qtcore.NewQVariant()
		}
		col := kiowidgets.KDirModelModelColumns(section)
		if qtcore.ItemDataRole(role) == qtcore.TextAlignmentRole {
			if align, ok := p.alignmentForColumn(col); ok {
				return qtcore.NewQVariantOf(int(align))
			}
		}
		if qtcore.ItemDataRole(role) == qtcore.DisplayRole {
			switch col {
			case kiowidgets.KDirModelModifiedTime:
				return qtcore.NewQVariantOf("Modified")
			case kiowidgets.KDirModelPermissions:
				return qtcore.NewQVariantOf("Permissions")
			}
		}
	}
	return p.Super().HeaderData(section, orientation, role)
}

func (p *displayProxy) Data(idx *qtcore.QModelIndex, role int) *qtcore.QVariant {
	if qtcore.ItemDataRole(role) == qtcore.ToolTipRole {
		return qtcore.NewQVariant()
	}
	if idx != nil && idx.IsValid() {
		if idx.Column() == trailingCol {
			return qtcore.NewQVariant()
		}
		col := kiowidgets.KDirModelModelColumns(idx.Column())
		if role == int(qtcore.TextAlignmentRole) {
			if align, ok := p.alignmentForColumn(col); ok {
				return qtcore.NewQVariantOf(int(align))
			}
		}
		if col == kiowidgets.KDirModelPermissions && role == int(qtcore.FontRole) {
			f := qtgui.QFontDatabaseGetSystemFont(qtgui.QFontDatabaseFixedFont)
			defer f.Delete()
			return f.ToQVariant()
		}
		if role == int(qtcore.DisplayRole) {
			switch col {
			case kiowidgets.KDirModelSize:
				if item := p.itemForProxyIndex(idx); item != nil && !item.IsNull() {
					if item.IsDir() {
						if !p.showFolderSizes {
							return qtcore.NewQVariant()
						}
						// Preserve KDirModel's localized directory item count string
						// (e.g. "3 items", "3 Elemente") rather than raw inode size.
						return p.Super().Data(idx, role)
					}
					if item.Size() == 0 {
						sup := p.Super().Data(idx, role)
						if s, ok := sup.Value().(string); !ok || s == "" {
							return sup
						}
						sup.Delete()
					}
					return qtcore.NewQVariantOf(config.FormatSize(item.Size(), p.sizeFormat))
				}
			case kiowidgets.KDirModelModifiedTime:
				if item := p.itemForProxyIndex(idx); item != nil && !item.IsNull() {
					t := item.Time(kiocore.KFileItemModificationTime)
					if !t.IsZero() {
						layout := p.dateFormat
						if layout == "" {
							layout = config.DefaultDateFormat
						}
						return qtcore.NewQVariantOf(config.FormatTime(t.Local(), layout))
					}
					return qtcore.NewQVariant()
				}
			case kiowidgets.KDirModelPermissions:
				if item := p.itemForProxyIndex(idx); item != nil && !item.IsNull() {
					if perms := item.PermissionsString(); perms != "" {
						return qtcore.NewQVariantOf(perms)
					}
					return qtcore.NewQVariant()
				}
			}
		}
	}
	return p.Super().Data(idx, role)
}

func (p *displayProxy) Sort(column int, order qtcore.SortOrder) {
	if column == trailingCol {
		return
	}
	p.Super().Sort(column, order)
}

func (p *displayProxy) itemForProxyIndex(idx *qtcore.QModelIndex) *kiocore.KFileItem {
	if !p.Alive() || !p.dirModel.Alive() || !p.sortProxy.Alive() || idx == nil || !idx.IsValid() {
		return nil
	}
	lookup := idx
	if idx.Column() == trailingCol {
		lookup = p.CreateIndexWithUint64(idx.Row(), 0, idx.InternalId())
		defer lookup.Delete()
	}
	sortIdx := p.MapToSource(lookup)
	if sortIdx == nil || !sortIdx.IsValid() {
		return nil
	}
	defer sortIdx.Delete()
	srcIdx := p.sortProxy.MapToSource(sortIdx)
	if srcIdx == nil || !srcIdx.IsValid() {
		return nil
	}
	defer srcIdx.Delete()
	item := p.dirModel.ItemForIndex(srcIdx.Ptr())
	runtime.KeepAlive(srcIdx)
	return item
}

// cellHPadding is the extra horizontal padding (left and right) added to the
// Size, Modified, and Permissions columns so text does not sit flush against column edges.
const cellHPadding = 5

func cellHMargin(style *qtwidgets.QStyle, opt *qtwidgets.QStyleOption, widget qtwidgets.QWidgetLike) int {
	return style.PixelMetricFull(qtwidgets.QStylePM_FocusFrameHMargin, opt, widget) + 1 + cellHPadding
}

func isPaddedColumn(col int) bool {
	c := kiowidgets.KDirModelModelColumns(col)
	return c == kiowidgets.KDirModelSize ||
		c == kiowidgets.KDirModelModifiedTime ||
		c == kiowidgets.KDirModelPermissions
}

// paddedHeaderView adds cellHPadding horizontal padding to the header labels of
// the Size, Modified, and Permissions columns so column titles align with their
// padded cells in both Breeze and Fusion styles (including when sorted).
type paddedHeaderView struct {
	qtwidgets.QHeaderViewBase
	display *displayProxy
}

func (h *paddedHeaderView) PaintSection(painter *qtgui.QPainter, rect qtcore.QRect, logicalIndex int) {
	if !isPaddedColumn(logicalIndex) {
		h.Super().PaintSection(painter, rect, logicalIndex)
		return
	}
	if rect.IsEmpty() {
		return
	}

	opt := qtwidgets.NewQStyleOptionHeader()
	defer opt.Delete()
	h.Super().InitStyleOptionForIndex(opt, logicalIndex)
	opt.SetRect(rect)

	align := opt.TextAlignment()
	if h.display != nil {
		if a, ok := h.display.alignmentForColumn(kiowidgets.KDirModelModelColumns(logicalIndex)); ok {
			align = a
		}
	}
	text := opt.Text()

	style := h.Style()
	painter.Save()
	defer painter.Restore()

	// Draw full-width native header background and section border.
	opt.SetText("")
	style.DrawControlFull(qtwidgets.QStyleCE_HeaderSection, opt.AsQStyleOption(), painter, h)

	// Match hiddenFadeDelegate.paintPaddedText horizontal padding so header
	// titles line up flush with their cells on both left and right edges.
	pad := cellHMargin(style, opt.AsQStyleOption(), h)
	leftPad, rightPad := pad, pad

	// Draw the native sort indicator arrow cleanly on the trailing edge so both
	// Breeze and Fusion keep left- and right-aligned titles vertically centered.
	if opt.SortIndicator() != qtwidgets.QStyleOptionHeaderNone {
		mark := style.PixelMetricFull(qtwidgets.QStylePM_HeaderMarkSize, opt.AsQStyleOption(), h)
		hdrMargin := style.PixelMetricFull(qtwidgets.QStylePM_HeaderMargin, opt.AsQStyleOption(), h)
		if mark <= 0 {
			mark = 12
		}
		if hdrMargin < 2 {
			hdrMargin = 4
		}
		arrowX := rect.X + rect.Width - mark - hdrMargin
		if h.LayoutDirection() == qtcore.RightToLeft {
			arrowX = rect.X + hdrMargin
		}
		arrowRect := qtcore.QRect{
			X:      arrowX,
			Y:      rect.Y + (rect.Height-mark)/2,
			Width:  mark,
			Height: mark,
		}
		opt.SetRect(arrowRect)
		style.DrawPrimitiveFull(qtwidgets.QStylePE_IndicatorHeaderArrow, opt.AsQStyleOption(), painter, h)
		if arrowSpace := mark + hdrMargin*2 + 2; arrowSpace > pad {
			if h.LayoutDirection() == qtcore.RightToLeft {
				leftPad = arrowSpace
			} else {
				rightPad = arrowSpace
			}
		}
	}

	if text == "" {
		return
	}

	textRect := rect.Adjusted(leftPad, 0, -rightPad, 0)
	if textRect.Width <= 0 {
		return
	}

	fm := opt.FontMetrics()
	defer fm.Delete()
	elided := fm.ElidedText(text, qtcore.ElideRight, textRect.Width)

	pal := opt.Palette()
	defer pal.Delete()
	enabled := opt.State()&qtwidgets.QStyleState_Enabled != 0
	style.DrawItemTextFull(painter, textRect, int(align), pal, enabled, elided, qtgui.QPaletteButtonText)
}

func (h *paddedHeaderView) SectionSizeFromContents(logicalIndex int) qtcore.QSize {
	sz := h.Super().SectionSizeFromContents(logicalIndex)
	if isPaddedColumn(logicalIndex) {
		sz.Width += cellHPadding * 2
	}
	return sz
}

// hiddenFadeDelegate renders hidden files and folders at 60% opacity (both
// icon and text across all columns), adds horizontal text padding to the
// Size, Modified, and Permissions columns using Qt's native QStyle primitives,
// and styles inline rename with a framed native QLineEdit and stem selection.
type hiddenFadeDelegate struct {
	qtwidgets.QStyledItemDelegateBase
	display     *displayProxy
	editingRow  *qtcore.QPersistentModelIndex
	painting    bool
	onEditEnded func()
}

func (d *hiddenFadeDelegate) setEditingRow(index *qtcore.QModelIndex) {
	d.clearEditingRow()
	if index != nil && index.IsValid() {
		d.editingRow = qtcore.NewQPersistentModelIndexWithModelIndex(index)
	}
}

func (d *hiddenFadeDelegate) clearEditingRow() {
	if d.editingRow != nil {
		if d.editingRow.Alive() {
			d.editingRow.Delete()
		}
		d.editingRow = nil
	}
}

func (d *hiddenFadeDelegate) isEditingNameCell(index *qtcore.QModelIndex) bool {
	if d.editingRow == nil || !d.editingRow.Alive() || !d.editingRow.IsValid() {
		return false
	}
	if index == nil || !index.IsValid() || index.Column() != int(kiowidgets.KDirModelName) {
		return false
	}
	if index.Row() != d.editingRow.Row() {
		return false
	}
	p1 := index.Parent()
	defer p1.Delete()
	p2 := d.editingRow.Parent()
	defer p2.Delete()
	return p1.Row() == p2.Row() && p1.Column() == p2.Column() && p1.InternalPointer() == p2.InternalPointer()
}

func (d *hiddenFadeDelegate) Paint(painter *qtgui.QPainter, option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) {
	if item := d.display.itemForProxyIndex(index); item != nil && !item.IsNull() && item.IsHidden() {
		painter.Save()
		painter.SetOpacity(0.6)
		defer painter.Restore()
	}
	if index != nil && index.IsValid() && isPaddedColumn(index.Column()) {
		d.paintPaddedText(painter, option, index)
		return
	}
	d.painting = true
	defer func() { d.painting = false }()
	d.Super().Paint(painter, option, index)
}

func (d *hiddenFadeDelegate) InitStyleOption(option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) {
	d.Super().InitStyleOption(option, index)
	if d.painting && d.isEditingNameCell(index) {
		// Keep the file/folder icon visible while hiding the underlying filename
		// text so it never peeks out behind the framed QLineEdit's borders or corners.
		option.SetText("")
	}
}

func (d *hiddenFadeDelegate) CreateEditor(parent *qtwidgets.QWidget, option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) *qtwidgets.QWidget {
	le := qtwidgets.NewQLineEdit(parent)
	le.SetObjectName("inlineRenameEditor")
	le.SetFrame(true)
	le.SetAutoFillBackground(true)
	return le.AsQWidget()
}

func (d *hiddenFadeDelegate) UpdateEditorGeometry(editor *qtwidgets.QWidget, option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) {
	d.Super().UpdateEditorGeometry(editor, option, index)
	if editor == nil || !editor.Alive() {
		return
	}
	geom := editor.Geometry()

	// Use the native QLineEdit's framed height so borders and vertical text
	// padding are never cramped, centered on the row and clamped inside the
	// viewport so the top and bottom rows never clip their frame.
	h := editor.SizeHint().Height
	if h < geom.Height {
		h = geom.Height
	}
	y := geom.Y - (h-geom.Height)/2
	if parent := editor.ParentWidget(); parent != nil && parent.Alive() {
		if y+h > parent.Height() {
			y = parent.Height() - h
		}
	}
	if y < 0 {
		y = 0
	}

	x := geom.X
	w := geom.Width
	if w > 48 {
		w -= 4
	}
	editor.SetGeometryRect(qtcore.QRect{X: x, Y: y, Width: w, Height: h})
}

func (d *hiddenFadeDelegate) DestroyEditor(editor *qtwidgets.QWidget, index *qtcore.QModelIndex) {
	d.Super().DestroyEditor(editor, index)
	if d.onEditEnded != nil {
		d.onEditEnded()
	}
}

func (d *hiddenFadeDelegate) SizeHint(option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) qtcore.QSize {
	sz := d.Super().SizeHint(option, index)
	if index != nil && index.IsValid() && isPaddedColumn(index.Column()) {
		sz.Width += cellHPadding * 2
	}
	return sz
}

// renameSelectionLen returns the UTF-16 code-unit length of the stem to select
// when starting inline rename (excluding the extension for non-directory files).
func renameSelectionLen(name string, isDir bool) int {
	stem := name
	if !isDir {
		// Skip leading dots so dotfiles like ".bashrc" or "..env" select the full name.
		leadDots := len(name) - len(strings.TrimLeft(name, "."))
		if dot := strings.LastIndex(name, "."); dot > leadDots {
			stem = name[:dot]
		}
	}
	return len(utf16.Encode([]rune(stem)))
}

func (d *hiddenFadeDelegate) SetEditorData(editor *qtwidgets.QWidget, index *qtcore.QModelIndex) {
	d.Super().SetEditorData(editor, index)
	le := qtwidgets.QLineEditCast(editor)
	if le == nil || !le.Alive() {
		return
	}
	item := d.display.itemForProxyIndex(index)
	isDir := item != nil && !item.IsNull() && item.IsDir()
	selLen := renameSelectionLen(le.Text(), isDir)
	qute.Post(func() {
		if le.Alive() {
			le.SetSelection(0, selLen)
		}
	})
}

func (d *hiddenFadeDelegate) paintPaddedText(painter *qtgui.QPainter, option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) {
	widget := option.Widget()
	var style *qtwidgets.QStyle
	if widget != nil {
		style = widget.Style()
	}
	if style == nil {
		style = qtwidgets.QApplicationStyle()
	}

	// Paint full-width native background (selection, hover, focus) so row highlights stay continuous.
	style.DrawPrimitiveFull(qtwidgets.QStylePE_PanelItemViewItem, option.AsQStyleOption(), painter, widget)

	text, _ := index.Data().Value().(string)
	if text == "" {
		return
	}

	pad := cellHMargin(style, option.AsQStyleOption(), widget)
	textRect := option.Rect().Adjusted(pad, 0, -pad, 0)
	if textRect.Width <= 0 {
		return
	}

	align := option.DisplayAlignment()
	if v := index.DataFull(int(qtcore.TextAlignmentRole)); v != nil && v.IsValid() {
		if a := v.ToInt(); a != 0 {
			align = qtcore.Alignment(a)
		}
	}
	if align == 0 {
		align = qtcore.AlignLeft | qtcore.AlignVCenter
	}

	var font *qtgui.QFont
	var fm *qtgui.QFontMetrics
	if kiowidgets.KDirModelModelColumns(index.Column()) == kiowidgets.KDirModelPermissions {
		font = qtgui.QFontDatabaseGetSystemFont(qtgui.QFontDatabaseFixedFont)
		fm = qtgui.NewQFontMetricsWithFont(font)
	} else {
		font = option.Font()
		fm = option.FontMetrics()
	}
	defer font.Delete()
	defer fm.Delete()
	elided := fm.ElidedText(text, option.TextElideMode(), textRect.Width)

	pal := option.Palette()
	defer pal.Delete()

	textRole := qtgui.QPaletteText
	if option.State()&qtwidgets.QStyleState_Selected != 0 {
		textRole = qtgui.QPaletteHighlightedText
	}
	enabled := option.State()&qtwidgets.QStyleState_Enabled != 0

	painter.Save()
	painter.SetFont(font)
	style.DrawItemTextFull(painter, textRect, int(align), pal, enabled, elided, textRole)
	painter.Restore()
}

// tipFilter suppresses Qt tooltips on the file tree and its header.
type tipFilter struct {
	qtcore.QObjectBase
}

func (f *tipFilter) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	return ev.Type() == qtcore.QEventToolTip
}

// viewportResizeFilter refits the Name column when the viewport width changes
// (for example, when the vertical scrollbar appears or disappears).
type viewportResizeFilter struct {
	qtcore.QObjectBase
	onResize func()
}

func (f *viewportResizeFilter) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	if ev.Type() == qtcore.QEventResize {
		f.onResize()
	}
	return false
}

// FileTree wraps a QTreeView backed by KDirModel -> KDirSortFilterProxyModel ->
// displayProxy, configured for expandable folders in list view.
type FileTree struct {
	view              *qtwidgets.QTreeView
	dirModel          *kiowidgets.KDirModel
	proxyModel        *kiofilewidgets.KDirSortFilterProxyModel
	qtProxy           *qtcore.QSortFilterProxyModel
	display           *displayProxy
	delegate          *hiddenFadeDelegate
	currentURL        string
	applyingPrefs     bool
	branchPressActive bool
	renaming          bool
	trailingWidth     int
	lastSortCol       int
	lastSortOrder     qtcore.SortOrder

	onNavigateDir func(url string)
	onRedirect    func(oldURL, newURL string)
	onOpenFile    func(item *kiocore.KFileItem)
	onStatus      func(Status)
	onPrefsChange func()
	onRename      func(item *kiocore.KFileItem, newName string)
	onContextMenu func(globalPos qtcore.QPoint, clickedItem *kiocore.KFileItem)
	onDrop        func(destDirURL string, event *qtgui.QDropEvent)
	onEscape      func()
}

// scrollTreeView prevents QWidget::scroll from blitting pixels in the
// QBackingStore during ScrollContentsBy and schedules a full viewport repaint
// instead. On Qt 6 Wayland (especially under fractional DPI scaling),
// backing-store blitting can leave stale pixel strips along the bottom edge of
// the file pane when scrolling long lists.
type scrollTreeView struct {
	qtwidgets.QTreeViewBase
}

func (v *scrollTreeView) ScrollContentsBy(dx, dy int) {
	vp := v.Viewport()
	if vp != nil && vp.Alive() && vp.UpdatesEnabled() {
		vp.SetUpdatesEnabled(false)
		v.Super().ScrollContentsBy(dx, dy)
		vp.SetUpdatesEnabled(true)
		vp.Update()
		return
	}
	v.Super().ScrollContentsBy(dx, dy)
	if vp != nil && vp.Alive() {
		vp.Update()
	}
}

// New constructs a FileTree parented to parent and applies initial view preferences.
func New(parent qtwidgets.QWidgetLike, prefs config.ViewSettings) *FileTree {
	view := qtwidgets.NewQTreeViewWith(&scrollTreeView{}, parent)
	view.SetObjectName("fileTreeView")
	view.SetItemsExpandable(true)
	view.SetRootIsDecorated(true)
	view.SetExpandsOnDoubleClick(false) // Double-click navigates into folders; arrow/Right expands.
	view.SetUniformRowHeights(true)
	view.SetAllColumnsShowFocus(true)
	view.SetAlternatingRowColors(false)
	view.SetSelectionBehavior(qtwidgets.QAbstractItemViewSelectRows)
	view.SetSelectionMode(qtwidgets.QAbstractItemViewExtendedSelection)
	view.SetEditTriggers(qtwidgets.QAbstractItemViewNoEditTriggers)
	view.SetDragEnabled(true)
	view.SetAcceptDrops(true)
	view.SetDropIndicatorShown(true)
	view.SetDragDropMode(qtwidgets.QAbstractItemViewDragDrop)
	view.SetAutoExpandDelay(750)
	view.SetIconSize(qtcore.QSize{Width: 22, Height: 22})

	dirModel := kiowidgets.NewKDirModel(view.Ptr())
	proxyModel := kiofilewidgets.NewKDirSortFilterProxyModel(view.Ptr())
	proxyModel.SetSortFoldersFirst(prefs.FoldersFirst)

	qtProxy := bridge.SortFilterProxy(proxyModel.Ptr())
	qtProxy.SetSourceModel(bridge.Model(dirModel.Ptr()))
	qtProxy.SetRecursiveFilteringEnabled(true)
	qtProxy.SetDynamicSortFilter(true)
	qtProxy.SetFilterCaseSensitivity(qtcore.CaseInsensitive)
	qtProxy.SetFilterKeyColumn(int(kiowidgets.KDirModelName))

	disp := &displayProxy{
		dirModel:        dirModel,
		sortProxy:       qtProxy,
		showFolderSizes: prefs.ShowFolderSizes,
		sizeFormat:      prefs.SizeFormat,
		dateFormat:      prefs.DateFormat,
		alignments:      cloneAlignments(prefs.ColumnAlignments),
	}
	qtcore.NewQIdentityProxyModelWith(disp, view)
	disp.SetSourceModel(qtProxy)

	hdr := &paddedHeaderView{display: disp}
	qtwidgets.NewQHeaderViewWith(hdr, qtcore.Horizontal, view)
	hdr.SetDefaultAlignment(qtcore.AlignLeft | qtcore.AlignVCenter)
	hdr.SetSectionsMovable(true)
	hdr.SetFirstSectionMovable(false)
	view.SetHeader(hdr)

	view.SetModel(disp)
	view.SetSortingEnabled(true)

	delegate := &hiddenFadeDelegate{display: disp}
	qtwidgets.NewQStyledItemDelegateWith(delegate, view)
	view.SetItemDelegate(delegate)

	noTips := &tipFilter{}
	qtcore.NewQObjectWith(noTips, view)
	view.InstallEventFilter(noTips)
	view.Viewport().InstallEventFilter(noTips)
	hdr.InstallEventFilter(noTips)
	hdr.Viewport().InstallEventFilter(noTips)

	ft := &FileTree{
		view:          view,
		dirModel:      dirModel,
		proxyModel:    proxyModel,
		qtProxy:       qtProxy,
		display:       disp,
		delegate:      delegate,
		trailingWidth: config.DefaultTrailingWidth,
		lastSortCol:   int(kiowidgets.KDirModelName),
		lastSortOrder: qtcore.AscendingOrder,
	}

	delegate.onEditEnded = ft.finishRename

	ft.applyPrefs(prefs, false)
	disp.onRename = func(item *kiocore.KFileItem, newName string) {
		if ft.onRename != nil {
			ft.onRename(item, newName)
		}
	}
	ft.wireSignals()
	return ft
}

// Widget returns the underlying QTreeView.
func (ft *FileTree) Widget() *qtwidgets.QTreeView {
	return ft.view
}

// OnNavigateDir registers a callback invoked when the user activates a folder (double-click or Enter).
func (ft *FileTree) OnNavigateDir(f func(url string)) {
	ft.onNavigateDir = f
}

// OnRedirect registers a callback invoked when KIO redirects the currently open
// directory URL (for example, "mtp:udi=..." redirecting to "mtp:/Device/").
func (ft *FileTree) OnRedirect(f func(oldURL, newURL string)) {
	ft.onRedirect = f
}

// SetMainWindow parents KDirLister's error and authentication dialogs to win.
func (ft *FileTree) SetMainWindow(win unsafe.Pointer) {
	if ft.dirModel != nil && ft.dirModel.Alive() {
		ft.dirModel.DirLister().SetMainWindow(win)
	}
}

// OnOpenFile registers a callback invoked when the user activates a non-directory item.
func (ft *FileTree) OnOpenFile(f func(item *kiocore.KFileItem)) {
	ft.onOpenFile = f
}

// OnStatus registers a callback invoked whenever item counts or selection change.
func (ft *FileTree) OnStatus(f func(Status)) {
	ft.onStatus = f
}

// OnPrefsChange registers a callback invoked when the user resizes columns or changes sort order.
func (ft *FileTree) OnPrefsChange(f func()) {
	ft.onPrefsChange = f
}

// OnRename registers a callback invoked when the user commits an inline rename.
func (ft *FileTree) OnRename(f func(item *kiocore.KFileItem, newName string)) {
	ft.onRename = f
}

// OnContextMenu registers a callback invoked on right-click in the file tree.
// clickedItem is nil when right-clicking empty space.
func (ft *FileTree) OnContextMenu(f func(globalPos qtcore.QPoint, clickedItem *kiocore.KFileItem)) {
	ft.onContextMenu = f
}

// OnDrop registers a callback invoked when dragged items are dropped onto a
// folder or empty space in the file tree.
func (ft *FileTree) OnDrop(f func(destDirURL string, event *qtgui.QDropEvent)) {
	ft.onDrop = f
}

// OnEscape registers a callback invoked when Escape is pressed in the tree view.
func (ft *FileTree) OnEscape(f func()) {
	ft.onEscape = f
}

// FocusFirstItem moves keyboard focus to the tree view and selects the first
// visible row, if any.
func (ft *FileTree) FocusFirstItem() {
	ft.view.SetFocus()
	root := qtcore.NewQModelIndex()
	defer root.Delete()
	if ft.display.RowCount(root) <= 0 {
		return
	}
	first := ft.display.Index(0, 0, root)
	if first == nil || !first.IsValid() {
		return
	}
	defer first.Delete()
	if sel := ft.view.SelectionModel(); sel != nil {
		sel.SetCurrentIndex(first, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
	} else {
		ft.view.SetCurrentIndex(first)
	}
	ft.view.ScrollTo(first)
}

// StartRename opens the inline rename editor on the currently selected item's Name cell.
func (ft *FileTree) StartRename() bool {
	sel := ft.view.SelectionModel()
	var idx *qtcore.QModelIndex
	if sel != nil {
		rows := sel.SelectedRows()
		if len(rows) != 1 {
			return false
		}
		idx = rows[0]
	} else {
		idx = ft.view.CurrentIndex()
	}
	if idx == nil || !idx.IsValid() {
		return false
	}
	nameIdx := idx.SiblingAtColumn(int(kiowidgets.KDirModelName))
	if nameIdx == nil || !nameIdx.IsValid() {
		if nameIdx != nil {
			nameIdx.Delete()
		}
		return false
	}
	defer nameIdx.Delete()

	ft.clearRenaming()
	ft.renaming = true
	ft.delegate.setEditingRow(nameIdx)
	if sel != nil {
		// Remove row highlight while renaming so the framed input sits cleanly
		// on the base background; finishRename restores it when editing ends.
		sel.SetCurrentIndex(nameIdx, qtcore.QItemSelectionModelClear)
	} else {
		ft.view.SetCurrentIndex(nameIdx)
	}
	ft.view.Edit(nameIdx)
	if ft.view.Protected().State() != qtwidgets.QAbstractItemViewEditingState {
		ft.finishRename()
		return false
	}
	return true
}

// Cleanup releases native state held by FileTree before its widget is destroyed.
func (ft *FileTree) Cleanup() {
	ft.clearRenaming()
}

func (ft *FileTree) clearRenaming() {
	ft.renaming = false
	if ft.delegate != nil {
		ft.delegate.clearEditingRow()
	}
}

func (ft *FileTree) finishRename() {
	if !ft.renaming {
		return
	}
	var restoreIdx *qtcore.QModelIndex
	if ft.delegate != nil && ft.delegate.editingRow != nil && ft.delegate.editingRow.Alive() && ft.delegate.editingRow.IsValid() {
		restoreIdx = ft.delegate.editingRow.Sibling(ft.delegate.editingRow.Row(), int(kiowidgets.KDirModelName))
	}
	ft.clearRenaming()
	if restoreIdx != nil {
		defer restoreIdx.Delete()
		if restoreIdx.IsValid() && ft.view.Alive() {
			if sel := ft.view.SelectionModel(); sel != nil && !sel.HasSelection() {
				sel.SetCurrentIndex(restoreIdx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
			}
			ft.view.Viewport().Update()
		}
	}
	ft.emitStatus()
}

// SelectedURLs returns the KIO URLs of all currently selected rows.
func (ft *FileTree) SelectedURLs() []string {
	items := ft.SelectedItems()
	if len(items) == 0 {
		return nil
	}
	urls := make([]string, 0, len(items))
	for _, it := range items {
		if u := it.Url(); u != "" {
			urls = append(urls, u)
		}
	}
	return urls
}

// OpenURL loads url into the tree root.
func (ft *FileTree) OpenURL(url string) {
	ft.currentURL = bridge.NormalizeLocationURL(url)
	ft.branchPressActive = false
	ft.clearRenaming()
	ft.view.ClearSelection()
	ft.dirModel.OpenUrl(ft.currentURL)
	ft.emitStatus()
}

// Reload reloads the current directory from KIO.
func (ft *FileTree) Reload() {
	if ft.currentURL == "" {
		return
	}
	ft.dirModel.OpenUrlFull(ft.currentURL, kiowidgets.KDirModelReload)
}

// SetShowHidden toggles hidden files visibility and reloads the directory listing.
func (ft *FileTree) SetShowHidden(show bool) {
	dl := ft.dirModel.DirLister()
	if dl.ShowHiddenFiles() == show {
		return
	}
	dl.SetShowHiddenFiles(show)
	ft.Reload()
	if ft.onPrefsChange != nil {
		ft.onPrefsChange()
	}
}

// ShowHidden reports whether hidden files are currently shown.
func (ft *FileTree) ShowHidden() bool {
	return ft.dirModel.DirLister().ShowHiddenFiles()
}

// SetFilter filters visible rows (including inside expanded folders) by substring.
func (ft *FileTree) SetFilter(pattern string) {
	ft.qtProxy.SetFilterFixedString(pattern)
	ft.emitStatus()
}

// ApplyViewPrefs updates hidden files, folder sizes, size format, date format,
// folders-first, columns, column alignments, and sort settings live.
func (ft *FileTree) ApplyViewPrefs(prefs config.ViewSettings) {
	hiddenChanged := ft.dirModel.DirLister().ShowHiddenFiles() != prefs.ShowHidden
	dateFormatChanged := ft.display.dateFormat != prefs.DateFormat
	sizeFormatChanged := ft.display.sizeFormat != prefs.SizeFormat
	alignmentsChanged := !alignmentsEqual(ft.display.alignments, prefs.ColumnAlignments)
	displayChanged := ft.display.showFolderSizes != prefs.ShowFolderSizes || dateFormatChanged || sizeFormatChanged || alignmentsChanged
	ft.display.showFolderSizes = prefs.ShowFolderSizes
	ft.display.sizeFormat = prefs.SizeFormat
	ft.display.dateFormat = prefs.DateFormat
	ft.display.alignments = cloneAlignments(prefs.ColumnAlignments)
	ft.proxyModel.SetSortFoldersFirst(prefs.FoldersFirst)
	ft.applyPrefs(prefs, dateFormatChanged)
	if hiddenChanged {
		ft.Reload()
	} else if displayChanged {
		ft.view.Viewport().Update()
	}
	if alignmentsChanged {
		ft.display.EmitHeaderDataChanged(qtcore.Horizontal, 0, trailingCol)
		hdr := ft.view.Header()
		hdr.HeaderDataChanged(qtcore.Horizontal, 0, trailingCol)
		hdr.Viewport().Update()
		hdr.AsQWidget().Update()
	}
}

// TargetDirURL returns the directory URL that a "New Folder" / "New File" action
// should target: if a single directory is selected, that directory; if a nested
// file is selected, its parent directory; otherwise the current root URL.
func (ft *FileTree) TargetDirURL() string {
	sel := ft.SelectedItems()
	if len(sel) == 1 && sel[0] != nil && !sel[0].IsNull() {
		if sel[0].IsDir() {
			return bridge.NormalizeLocationURL(sel[0].Url())
		}
		if up := bridge.NormalizeLocationURL(kiocore.UpUrl(sel[0].Url())); up != "" {
			return up
		}
	}
	return ft.currentURL
}

// CapturePrefs writes the current sort column, sort order, hidden flag,
// folder-size flag, size/date formats, folders-first flag, visible column
// order, column widths, and column alignments into prefs.
func (ft *FileTree) CapturePrefs(prefs *config.ViewSettings) {
	prefs.ShowHidden = ft.ShowHidden()
	prefs.ShowFolderSizes = ft.display.showFolderSizes
	prefs.SizeFormat = ft.display.sizeFormat
	prefs.DateFormat = ft.display.dateFormat
	prefs.FoldersFirst = ft.proxyModel.SortFoldersFirst()

	header := ft.view.Header()
	sortSec := header.SortIndicatorSection()
	sortOrder := header.SortIndicatorOrder()
	if sortSec == trailingCol {
		sortSec = ft.lastSortCol
		sortOrder = ft.lastSortOrder
	}
	prefs.SortColumn = bridge.ColumnKey(sortSec)
	if sortOrder == qtcore.DescendingOrder {
		prefs.SortOrder = "desc"
	} else {
		prefs.SortOrder = "asc"
	}

	if prefs.ColumnWidths == nil {
		prefs.ColumnWidths = make(map[string]int)
	}
	visibleCols := make([]string, 0, int(kiowidgets.KDirModelColumnCount))
	for v := 0; v < header.Count(); v++ {
		col := header.LogicalIndex(v)
		if col < 0 || col >= int(kiowidgets.KDirModelColumnCount) || ft.view.IsColumnHidden(col) {
			continue
		}
		key := bridge.ColumnKey(col)
		visibleCols = append(visibleCols, key)
		if w := ft.view.ColumnWidth(col); w > 0 {
			prefs.ColumnWidths[key] = w
		}
	}
	if len(visibleCols) > 0 {
		prefs.Columns = visibleCols
	}
	prefs.ColumnWidths["trailing"] = ft.trailingWidth
	prefs.ColumnAlignments = cloneAlignments(ft.display.alignments)
}

// ItemForIndex resolves any view QModelIndex (including items inside expanded subfolders)
// to its KFileItem in O(1) via KDirModel::itemForIndex.
func (ft *FileTree) ItemForIndex(idx *qtcore.QModelIndex) *kiocore.KFileItem {
	return ft.display.itemForProxyIndex(idx)
}

// SelectedItems returns the KFileItems for all currently selected rows.
func (ft *FileTree) SelectedItems() []*kiocore.KFileItem {
	sel := ft.view.SelectionModel()
	if sel == nil {
		return nil
	}
	rows := sel.SelectedRows()
	if len(rows) == 0 {
		return nil
	}
	items := make([]*kiocore.KFileItem, 0, len(rows))
	for _, row := range rows {
		if it := ft.ItemForIndex(row); it != nil && !it.IsNull() {
			items = append(items, it)
		}
	}
	return items
}

// Status computes the current directory item count and selection statistics.
func (ft *FileTree) Status() Status {
	root := qtcore.NewQModelIndex()
	defer root.Delete()
	st := Status{
		TotalItems: ft.display.RowCount(root),
	}
	items := ft.SelectedItems()
	for _, item := range items {
		st.SelectedCount++
		if item.IsDir() {
			st.SelectedDirs++
		} else {
			st.SelectedFiles++
			st.SelectedBytes += item.Size()
		}
	}
	if st.SelectedCount == 1 {
		name := items[0].Text()
		if name == "" {
			name = items[0].Name()
		}
		st.SelectedName = name
	}
	return st
}

// RowCount returns the number of top-level rows visible in the tree.
func (ft *FileTree) RowCount() int {
	root := qtcore.NewQModelIndex()
	defer root.Delete()
	return ft.display.RowCount(root)
}

// TrailingWidth returns the configured width of the empty trailing column.
func (ft *FileTree) TrailingWidth() int {
	return ft.trailingWidth
}

// fitModifiedColumn sizes the Modified column snugly to the rendered width of
// the configured date format so there is no wasted gap beside the date.
func (ft *FileTree) fitModifiedColumn() {
	col := int(kiowidgets.KDirModelModifiedTime)
	if ft.view.IsColumnHidden(col) {
		return
	}
	layout := ft.display.dateFormat
	if layout == "" {
		layout = config.DefaultDateFormat
	}
	// Use wide digits/month/meridiem to compute the tightest non-truncating width.
	sample := time.Date(2026, time.September, 28, 22, 58, 58, 0, time.Local)
	fm := ft.view.FontMetrics()
	defer fm.Delete()
	dateW := fm.HorizontalAdvance(config.FormatTime(sample, layout))

	hdrFM := ft.view.Header().FontMetrics()
	defer hdrFM.Delete()
	hdrW := hdrFM.HorizontalAdvance("Modified") + 28

	// Match Qt's horizontal text cell margin plus our left/right column padding.
	margin := cellHMargin(ft.view.Style(), nil, nil)*2 + 4
	w := max(dateW+margin, hdrW+margin)
	ft.view.SetColumnWidth(col, w)
}

// fitPermissionsColumn sizes the Permissions column snugly to "drwxrwxrwx"
// in the default monospaced font and the "Permissions" header label.
func (ft *FileTree) fitPermissionsColumn() {
	col := int(kiowidgets.KDirModelPermissions)
	if ft.view.IsColumnHidden(col) {
		return
	}
	mono := qtgui.QFontDatabaseGetSystemFont(qtgui.QFontDatabaseFixedFont)
	defer mono.Delete()
	fm := qtgui.NewQFontMetricsWithFont(mono)
	defer fm.Delete()
	permW := fm.HorizontalAdvance("drwxrwxrwx")

	hdrFM := ft.view.Header().FontMetrics()
	defer hdrFM.Delete()
	hdrW := hdrFM.HorizontalAdvance("Permissions") + 28

	margin := cellHMargin(ft.view.Style(), nil, nil)*2 + 4
	w := max(permW+margin, hdrW+margin)
	ft.view.SetColumnWidth(col, w)
}

const (
	minNameColWidth = 160
	minDataColWidth = 40
)

// fitNameColumn sizes the Name column so all visible columns fit inside the
// viewport while preserving the fixed trailing column width.
func (ft *FileTree) fitNameColumn() {
	if !ft.view.Alive() {
		return
	}
	nameCol := int(kiowidgets.KDirModelName)
	if ft.view.IsColumnHidden(nameCol) {
		return
	}
	avail := ft.view.Viewport().Width()
	if avail <= 0 {
		return
	}
	otherW := 0
	for col := 0; col < int(kiowidgets.KDirModelColumnCount); col++ {
		if col == nameCol || ft.view.IsColumnHidden(col) {
			continue
		}
		otherW += ft.view.ColumnWidth(col)
	}
	nameW := avail - otherW - ft.trailingWidth
	if nameW < minNameColWidth {
		nameW = minNameColWidth
	}
	prev := ft.applyingPrefs
	ft.applyingPrefs = true
	ft.view.SetColumnWidth(nameCol, nameW)
	ft.applyingPrefs = prev
}

func (ft *FileTree) lastVisibleDataColumn() int {
	header := ft.view.Header()
	for v := header.Count() - 1; v >= 0; v-- {
		logical := header.LogicalIndex(v)
		if logical >= 0 && logical != trailingCol && !ft.view.IsColumnHidden(logical) {
			return logical
		}
	}
	return -1
}

// updateColumnResizeModes makes every visible data column except the rightmost
// one Interactive so every interior divider cleanly resizes the two adjacent
// columns, while the rightmost data column and the trailing gap column stay
// Fixed on their right edges (resizing the rightmost data column from its left).
func (ft *FileTree) updateColumnResizeModes() {
	header := ft.view.Header()
	lastData := ft.lastVisibleDataColumn()
	for col := 0; col < int(kiowidgets.KDirModelColumnCount); col++ {
		if ft.view.IsColumnHidden(col) {
			continue
		}
		if col == lastData {
			header.SetSectionResizeMode(col, qtwidgets.QHeaderViewFixed)
		} else {
			header.SetSectionResizeMode(col, qtwidgets.QHeaderViewInteractive)
		}
	}
	header.SetSectionResizeMode(trailingCol, qtwidgets.QHeaderViewFixed)
}

func (ft *FileTree) applyPrefs(prefs config.ViewSettings, refitModified bool) {
	ft.applyingPrefs = true
	defer func() { ft.applyingPrefs = false }()

	ft.dirModel.DirLister().SetShowHiddenFiles(prefs.ShowHidden)

	visible := make(map[int]bool, len(prefs.Columns)+1)
	orderedCols := make([]int, 0, len(prefs.Columns)+1)
	// The Name column must always be shown and stay first.
	visible[int(kiowidgets.KDirModelName)] = true
	orderedCols = append(orderedCols, int(kiowidgets.KDirModelName))
	for _, k := range prefs.Columns {
		col := bridge.ColumnIndex(k)
		if !visible[col] {
			visible[col] = true
			orderedCols = append(orderedCols, col)
		}
	}

	ft.trailingWidth = config.DefaultTrailingWidth

	header := ft.view.Header()
	header.SetMinimumSectionSize(0)
	header.SetStretchLastSection(false)
	modSaved := false
	permSaved := false
	for col := 0; col < int(kiowidgets.KDirModelColumnCount); col++ {
		hide := !visible[col]
		ft.view.SetColumnHidden(col, hide)
		if !hide {
			header.SetSectionResizeMode(col, qtwidgets.QHeaderViewInteractive)
			key := bridge.ColumnKey(col)
			if w, ok := prefs.ColumnWidths[key]; ok && w > 24 {
				ft.view.SetColumnWidth(col, w)
				switch kiowidgets.KDirModelModelColumns(col) {
				case kiowidgets.KDirModelModifiedTime:
					modSaved = true
				case kiowidgets.KDirModelPermissions:
					permSaved = true
				}
			}
		}
	}
	// Restore saved visual column order (Name first, visible data columns in
	// saved order, trailing gap always last).
	for targetVis, col := range orderedCols {
		if curVis := header.VisualIndex(col); curVis >= 0 && curVis != targetVis {
			header.MoveSection(curVis, targetVis)
		}
	}
	if lastVis := header.Count() - 1; lastVis >= 0 {
		if curVis := header.VisualIndex(trailingCol); curVis >= 0 && curVis != lastVis {
			header.MoveSection(curVis, lastVis)
		}
	}
	ft.view.SetColumnHidden(trailingCol, false)
	ft.updateColumnResizeModes()
	ft.view.SetColumnWidth(trailingCol, ft.trailingWidth)

	if refitModified || !modSaved {
		ft.fitModifiedColumn()
	}
	if !permSaved {
		ft.fitPermissionsColumn()
	}
	ft.fitNameColumn()

	sortCol := bridge.ColumnIndex(prefs.SortColumn)
	sortOrder := qtcore.AscendingOrder
	if prefs.SortOrder == "desc" {
		sortOrder = qtcore.DescendingOrder
	}
	ft.lastSortCol = sortCol
	ft.lastSortOrder = sortOrder
	ft.view.SortByColumn(sortCol, sortOrder)
}

func (ft *FileTree) wireSignals() {
	// Work around a Qt QTreeView bug where pressing on a branch disclosure arrow
	// skips QAbstractItemView::mousePressEvent (leaving pressedPosition stale),
	// so any slight pointer drift off the arrow before button release triggers
	// drag-selection from the stale position (often selecting rows above).
	ft.view.OverrideMousePressEvent(func(super func(*qtgui.QMouseEvent), e *qtgui.QMouseEvent) {
		if e.Button() == qtcore.LeftButton {
			ft.branchPressActive = ft.isOnBranchDisclosure(e.Position().ToPoint())
		}
		super(e)
	})
	ft.view.OverrideMouseDoubleClickEvent(func(super func(*qtgui.QMouseEvent), e *qtgui.QMouseEvent) {
		if e.Button() == qtcore.LeftButton {
			ft.branchPressActive = ft.isOnBranchDisclosure(e.Position().ToPoint())
		}
		super(e)
	})
	ft.view.OverrideMouseMoveEvent(func(super func(*qtgui.QMouseEvent), e *qtgui.QMouseEvent) {
		if ft.branchPressActive {
			if e.Buttons()&qtcore.LeftButton == 0 {
				ft.branchPressActive = false
			} else {
				e.AsQEvent().Accept()
				return
			}
		}
		super(e)
	})
	ft.view.OverrideMouseReleaseEvent(func(super func(*qtgui.QMouseEvent), e *qtgui.QMouseEvent) {
		if ft.branchPressActive && e.Button() == qtcore.LeftButton {
			ft.branchPressActive = false
			if ft.isOnBranchDisclosure(e.Position().ToPoint()) {
				super(e)
				return
			}
			e.AsQEvent().Accept()
			return
		}
		super(e)
	})

	ft.view.OnDoubleClicked(func(idx *qtcore.QModelIndex) {
		ft.activateIndex(idx)
	})

	ft.view.SetContextMenuPolicy(qtcore.CustomContextMenu)
	ft.view.OnCustomContextMenuRequested(func(pos qtcore.QPoint) {
		if ft.onContextMenu == nil {
			return
		}
		idx := ft.view.IndexAt(pos)
		var clicked *kiocore.KFileItem
		if idx != nil && idx.IsValid() {
			sel := ft.view.SelectionModel()
			if sel != nil && !sel.IsSelected(idx) {
				sel.SetCurrentIndex(idx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
			}
			clicked = ft.ItemForIndex(idx)
		} else {
			ft.view.ClearSelection()
		}
		ft.onContextMenu(ft.view.Viewport().MapToGlobal(pos), clicked)
	})

	ft.view.OverrideKeyPressEvent(func(super func(*qtgui.QKeyEvent), e *qtgui.QKeyEvent) {
		// While an inline rename editor is open, QLineEdit ignores Return/Enter
		// after QStyledItemDelegate queues commit+close, so the key event bubbles
		// up to QTreeView. Consume it here instead of activating the old item.
		if ft.view.Protected().State() == qtwidgets.QAbstractItemViewEditingState {
			switch qtcore.Key(e.Key()) {
			case qtcore.Key_Return, qtcore.Key_Enter, qtcore.Key_Escape:
				e.AsQEvent().Accept()
				return
			}
			super(e)
			return
		}
		switch qtcore.Key(e.Key()) {
		case qtcore.Key_Return, qtcore.Key_Enter:
			mods := e.Modifiers()
			if mods == qtcore.NoModifier || mods == qtcore.KeypadModifier {
				if idx := ft.view.CurrentIndex(); idx != nil && idx.IsValid() {
					ft.activateIndex(idx)
					return
				}
			}
		case qtcore.Key_Escape:
			if ft.onEscape != nil {
				ft.onEscape()
				return
			}
		}
		super(e)
	})

	ft.view.OverrideDragEnterEvent(func(super func(*qtgui.QDragEnterEvent), e *qtgui.QDragEnterEvent) {
		if ft.onDrop == nil || !canAcceptDrop(e.MimeData()) {
			e.AsQEvent().Ignore()
			return
		}
		super(e)
		e.AcceptProposedAction()
	})
	ft.view.OverrideDragMoveEvent(func(super func(*qtgui.QDragMoveEvent), e *qtgui.QDragMoveEvent) {
		if ft.onDrop == nil || !canAcceptDrop(e.MimeData()) {
			e.AsQEvent().Ignore()
			return
		}
		super(e)
		dest := ft.dropTargetURL(e.Position().ToPoint())
		if dest == "" || isSelfOrDescendantDrop(e.MimeData(), dest) {
			e.AsQEvent().Ignore()
			return
		}
		if !e.IsAccepted() {
			e.AcceptProposedAction()
		}
	})
	ft.view.OverrideDropEvent(func(_ func(*qtgui.QDropEvent), e *qtgui.QDropEvent) {
		// Clear QTreeView's drag indicator, auto-scroll, and spring-loaded expand timer.
		leaveEv := qtgui.NewQDragLeaveEvent()
		qtcore.QCoreApplicationSendEvent(ft.view, leaveEv)
		leaveEv.Delete()

		if !canAcceptDrop(e.MimeData()) || ft.onDrop == nil {
			e.Ignore()
			return
		}
		dest := ft.dropTargetURL(e.Position().ToPoint())
		if dest == "" || isSelfOrDescendantDrop(e.MimeData(), dest) {
			e.Ignore()
			return
		}
		e.AcceptProposedAction()
		ft.onDrop(dest, e)
	})

	ft.view.OverrideResizeEvent(func(super func(*qtgui.QResizeEvent), e *qtgui.QResizeEvent) {
		super(e)
		ft.fitNameColumn()
	})
	vpFilter := &viewportResizeFilter{onResize: ft.fitNameColumn}
	qtcore.NewQObjectWith(vpFilter, ft.view)
	ft.view.Viewport().InstallEventFilter(vpFilter)

	if sel := ft.view.SelectionModel(); sel != nil {
		sel.OnSelectionChanged(func(*qtcore.QItemSelection, *qtcore.QItemSelection) {
			ft.emitStatus()
		})
	}
	ft.display.OnDataChanged(func(*qtcore.QModelIndex, *qtcore.QModelIndex, []int) {
		ft.emitStatus()
	})

	dl := ft.dirModel.DirLister()
	dl.OnCompleted(func() { ft.emitStatus() })
	dl.OnItemsAdded(func(string, []*kiocore.KFileItem) { ft.emitStatus() })
	dl.OnItemsDeleted(func([]*kiocore.KFileItem) { ft.emitStatus() })
	dl.OnClear(func() { ft.emitStatus() })
	dl.OnRedirection(func(oldURL, newURL string) {
		normOld := bridge.NormalizeLocationURL(oldURL)
		normNew := bridge.NormalizeLocationURL(newURL)
		if normNew == "" || normNew == ft.currentURL {
			return
		}
		if normOld == "" || normOld == ft.currentURL {
			ft.currentURL = normNew
			if ft.onRedirect != nil {
				ft.onRedirect(normOld, normNew)
			}
		}
	})

	header := ft.view.Header()
	header.OnSortIndicatorChanged(func(section int, order qtcore.SortOrder) {
		if ft.applyingPrefs || !ft.view.Alive() {
			return
		}
		if section == trailingCol {
			ft.applyingPrefs = true
			header.SetSortIndicator(ft.lastSortCol, ft.lastSortOrder)
			ft.applyingPrefs = false
			return
		}
		ft.lastSortCol = section
		ft.lastSortOrder = order
		if ft.onPrefsChange != nil {
			ft.onPrefsChange()
		}
	})
	header.OnSectionMoved(func(logicalIndex int, _ int, _ int) {
		if ft.applyingPrefs || !ft.view.Alive() {
			return
		}
		ft.applyingPrefs = true
		lastVis := header.Count() - 1
		if curVis := header.VisualIndex(trailingCol); curVis != lastVis {
			header.MoveSection(curVis, lastVis)
		}
		ft.updateColumnResizeModes()
		ft.applyingPrefs = false
		if logicalIndex != trailingCol && ft.onPrefsChange != nil {
			ft.onPrefsChange()
		}
	})
	header.OnSectionResized(func(section int, oldSize int, newSize int) {
		if ft.applyingPrefs || !ft.view.Alive() {
			return
		}
		if section == trailingCol {
			if newSize != ft.trailingWidth {
				ft.applyingPrefs = true
				ft.view.SetColumnWidth(trailingCol, ft.trailingWidth)
				ft.applyingPrefs = false
			}
			return
		}
		nextCol := ft.nextVisibleColumn(section)
		if nextCol >= 0 {
			minCur := minDataColWidth
			if section == int(kiowidgets.KDirModelName) {
				minCur = minNameColWidth
			}
			oldNext := ft.view.ColumnWidth(nextCol)
			total := oldSize + oldNext
			maxCur := total - minDataColWidth
			if maxCur < 1 {
				maxCur = max(total/2, 1)
			}
			effMin := min(minCur, maxCur)
			clamped := min(max(newSize, effMin), maxCur)
			nextW := max(total-clamped, 0)

			ft.applyingPrefs = true
			if clamped != newSize {
				ft.view.SetColumnWidth(section, clamped)
			}
			ft.view.SetColumnWidth(nextCol, nextW)
			ft.applyingPrefs = false
		} else {
			ft.fitNameColumn()
		}
		if ft.onPrefsChange != nil {
			ft.onPrefsChange()
		}
	})
}

func (ft *FileTree) isOnBranchDisclosure(pos qtcore.QPoint) bool {
	if !ft.view.ItemsExpandable() {
		return false
	}
	if ft.view.Header().LogicalIndexAt(pos.X) != int(kiowidgets.KDirModelName) {
		return false
	}
	idx := ft.view.IndexAt(pos)
	if idx == nil || !idx.IsValid() {
		return false
	}
	if idx.Column() != int(kiowidgets.KDirModelName) {
		idx = idx.SiblingAtColumn(int(kiowidgets.KDirModelName))
		if idx == nil || !idx.IsValid() {
			return false
		}
	}
	if !ft.view.RootIsDecorated() && !idx.Parent().IsValid() {
		return false
	}
	if !ft.display.HasChildren(idx) {
		return false
	}
	rect := ft.view.VisualRect(idx)
	indent := ft.view.Indentation()
	if rect.IsEmpty() || indent <= 0 {
		return false
	}
	var branchRect qtcore.QRect
	if ft.view.LayoutDirection() == qtcore.RightToLeft {
		branchRect = qtcore.QRect{
			X:      rect.X + rect.Width,
			Y:      rect.Y,
			Width:  indent,
			Height: rect.Height,
		}
	} else {
		branchRect = qtcore.QRect{
			X:      rect.X - indent,
			Y:      rect.Y,
			Width:  indent,
			Height: rect.Height,
		}
	}
	opt := qtwidgets.NewQStyleOption()
	defer opt.Delete()
	opt.InitFrom(ft.view)
	opt.SetRect(branchRect)
	disclosureRect := ft.view.Style().SubElementRectFull(qtwidgets.QStyleSE_TreeViewDisclosureItem, opt, ft.view)
	if !disclosureRect.IsEmpty() {
		return disclosureRect.Contains(pos)
	}
	return branchRect.Contains(pos)
}

func (ft *FileTree) nextVisibleColumn(section int) int {
	header := ft.view.Header()
	start := header.VisualIndex(section)
	for v := start + 1; v < header.Count(); v++ {
		logical := header.LogicalIndex(v)
		if logical >= 0 && logical != trailingCol && !ft.view.IsColumnHidden(logical) {
			return logical
		}
	}
	return -1
}

func (ft *FileTree) activateIndex(idx *qtcore.QModelIndex) {
	item := ft.ItemForIndex(idx)
	if item == nil || item.IsNull() {
		return
	}
	if item.IsDir() {
		if ft.onNavigateDir != nil {
			ft.onNavigateDir(item.Url())
		}
		return
	}
	if ft.onOpenFile != nil {
		ft.onOpenFile(item)
	}
}

func (ft *FileTree) dropTargetURL(pos qtcore.QPoint) string {
	idx := ft.view.IndexAt(pos)
	if idx != nil && idx.IsValid() {
		if item := ft.ItemForIndex(idx); item != nil && !item.IsNull() {
			if item.IsDir() {
				return item.Url()
			}
			if up := kiocore.UpUrl(item.Url()); up != "" {
				return up
			}
		}
	}
	return ft.currentURL
}

func canAcceptDrop(md *qtcore.QMimeData) bool {
	if md == nil || !md.Alive() {
		return false
	}
	return md.HasUrls() || kiowidgets.CanPasteMimeData(md.Ptr())
}

func isSelfOrDescendantDrop(md *qtcore.QMimeData, destDirURL string) bool {
	if md == nil || !md.Alive() || !md.HasUrls() {
		return false
	}
	dest := strings.TrimRight(bridge.NormalizeLocationURL(destDirURL), "/")
	if dest == "" {
		return false
	}
	urls := md.Urls()
	rejected := false
	for _, u := range urls {
		if u == nil {
			continue
		}
		raw := u.ToString()
		u.Delete()
		src := strings.TrimRight(bridge.NormalizeLocationURL(raw), "/")
		if src == "" {
			continue
		}
		if dest == src || strings.HasPrefix(dest, src+"/") {
			rejected = true
		}
	}
	return rejected
}

func (ft *FileTree) emitStatus() {
	if ft.renaming || ft.onStatus == nil || !ft.view.Alive() || !ft.qtProxy.Alive() || !ft.dirModel.Alive() || !ft.display.Alive() {
		return
	}
	ft.onStatus(ft.Status())
}
