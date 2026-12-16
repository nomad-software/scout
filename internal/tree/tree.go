package tree

import (
	"runtime"
	"strings"
	"time"

	"github.com/nomad-software/fml/internal/bridge"
	"github.com/nomad-software/fml/internal/config"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiofilewidgets"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
)

// Status describes the current directory item count and selection summary.
type Status struct {
	TotalItems    int
	SelectedCount int
	SelectedFiles int
	SelectedDirs  int
	SelectedBytes uint64
}

// trailingCol is a virtual empty column appended after all KDirModel columns
// (like Dolphin) so the Modified column is pulled away from the right edge
// and its trailing gap width can be resized and persisted.
const trailingCol = int(kiowidgets.KDirModelColumnCount)

// defaultTrailingWidth is the initial empty trailing column width in pixels
// when no width has been saved in settings.json yet.
const defaultTrailingWidth = 20

// displayProxy sits between KDirSortFilterProxyModel and QTreeView to format
// the Size column (hiding folder sizes unless enabled), format the Modified
// column (renamed from Date, left-aligned, always showing full absolute
// timestamps), and expose the trailing empty column.
type displayProxy struct {
	qtcore.QIdentityProxyModelBase
	dirModel        *kiowidgets.KDirModel
	sortProxy       *qtcore.QSortFilterProxyModel
	showFolderSizes bool
	sizeFormat      string
	dateFormat      string
}

func (p *displayProxy) ColumnCount(parent *qtcore.QModelIndex) int {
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
		return p.Super().Flags(col0)
	}
	return p.Super().Flags(index)
}

func (p *displayProxy) HeaderData(section int, orientation qtcore.Orientations, role int) *qtcore.QVariant {
	if orientation == qtcore.Horizontal {
		if section == trailingCol {
			if qtcore.ItemDataRole(role) == qtcore.DisplayRole {
				return qtcore.NewQVariantOf("")
			}
			return qtcore.NewQVariant()
		}
		if kiowidgets.KDirModelModelColumns(section) == kiowidgets.KDirModelModifiedTime {
			switch qtcore.ItemDataRole(role) {
			case qtcore.DisplayRole:
				return qtcore.NewQVariantOf("Modified")
			case qtcore.TextAlignmentRole:
				return qtcore.NewQVariantOf(int(qtcore.AlignLeft | qtcore.AlignVCenter))
			}
		}
	}
	return p.Super().HeaderData(section, orientation, role)
}

func (p *displayProxy) Data(idx *qtcore.QModelIndex, role int) *qtcore.QVariant {
	if idx != nil && idx.IsValid() {
		if idx.Column() == trailingCol {
			return qtcore.NewQVariant()
		}
		col := kiowidgets.KDirModelModelColumns(idx.Column())
		if col == kiowidgets.KDirModelModifiedTime && role == int(qtcore.TextAlignmentRole) {
			return qtcore.NewQVariantOf(int(qtcore.AlignLeft | qtcore.AlignVCenter))
		}
		if role == int(qtcore.DisplayRole) {
			switch col {
			case kiowidgets.KDirModelSize:
				if item := p.itemForProxyIndex(idx); item != nil && !item.IsNull() {
					if item.IsDir() {
						if !p.showFolderSizes {
							return qtcore.NewQVariant()
						}
						sup := p.Super().Data(idx, role)
						if s, ok := sup.Value().(string); !ok || s == "" || strings.HasSuffix(s, " item") || strings.HasSuffix(s, " items") {
							return sup
						}
						return qtcore.NewQVariantOf(config.FormatSize(item.Size(), p.sizeFormat))
					}
					sup := p.Super().Data(idx, role)
					if s, ok := sup.Value().(string); !ok || s == "" {
						return sup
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
	if !p.dirModel.Alive() || !p.sortProxy.Alive() || idx == nil || !idx.IsValid() {
		return nil
	}
	sortIdx := p.MapToSource(idx)
	if sortIdx == nil || !sortIdx.IsValid() {
		return nil
	}
	srcIdx := p.sortProxy.MapToSource(sortIdx)
	if srcIdx == nil || !srcIdx.IsValid() {
		return nil
	}
	item := p.dirModel.ItemForIndex(srcIdx.Ptr())
	runtime.KeepAlive(srcIdx)
	return item
}

// cellHPadding is the extra horizontal padding (left and right) added to the
// Size and Modified columns so their text does not sit flush against column edges.
const cellHPadding = 5

func isPaddedColumn(col int) bool {
	c := kiowidgets.KDirModelModelColumns(col)
	return c == kiowidgets.KDirModelSize || c == kiowidgets.KDirModelModifiedTime
}

// paddedHeaderView adds cellHPadding horizontal padding to the header labels of
// the Size and Modified columns so column titles align with their padded cells.
type paddedHeaderView struct {
	qtwidgets.QHeaderViewBase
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

	style := h.Style()
	painter.Save()
	defer painter.Restore()

	// Draw full-width native header background and section border.
	style.DrawControlFull(qtwidgets.QStyleCE_HeaderSection, opt.AsQStyleOption(), painter, h)

	// Draw the native sort indicator arrow if active on this section.
	if opt.SortIndicator() != qtwidgets.QStyleOptionHeaderNone {
		arrowRect := style.SubElementRectFull(qtwidgets.QStyleSE_HeaderArrow, opt.AsQStyleOption(), h)
		opt.SetRect(arrowRect)
		style.DrawPrimitiveFull(qtwidgets.QStylePE_IndicatorHeaderArrow, opt.AsQStyleOption(), painter, h)
		opt.SetRect(rect)
	}

	// Inset the header label horizontally by cellHPadding on both sides.
	labelRect := style.SubElementRectFull(qtwidgets.QStyleSE_HeaderLabel, opt.AsQStyleOption(), h)
	labelRect = labelRect.Adjusted(cellHPadding, 0, -cellHPadding, 0)
	if labelRect.Width > 0 {
		fm := opt.FontMetrics()
		defer fm.Delete()
		if text := opt.Text(); text != "" {
			opt.SetText(fm.ElidedText(text, qtcore.ElideRight, labelRect.Width))
		}
		opt.SetRect(labelRect)
		style.DrawControlFull(qtwidgets.QStyleCE_HeaderLabel, opt.AsQStyleOption(), painter, h)
	}
}

func (h *paddedHeaderView) SectionSizeFromContents(logicalIndex int) qtcore.QSize {
	sz := h.Super().SectionSizeFromContents(logicalIndex)
	if isPaddedColumn(logicalIndex) {
		sz.Width += cellHPadding * 2
	}
	return sz
}

// hiddenFadeDelegate renders hidden files and folders at 60% opacity (both
// icon and text across all columns) and adds horizontal text padding to the
// Size and Modified columns using Qt's native QStyle primitives.
type hiddenFadeDelegate struct {
	qtwidgets.QStyledItemDelegateBase
	display *displayProxy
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
	d.Super().Paint(painter, option, index)
}

func (d *hiddenFadeDelegate) SizeHint(option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) qtcore.QSize {
	sz := d.Super().SizeHint(option, index)
	if index != nil && index.IsValid() && isPaddedColumn(index.Column()) {
		sz.Width += cellHPadding * 2
	}
	return sz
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

	hMargin := style.PixelMetricFull(qtwidgets.QStylePM_FocusFrameHMargin, option.AsQStyleOption(), widget) + 1
	pad := hMargin + cellHPadding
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

	fm := option.FontMetrics()
	defer fm.Delete()
	elided := fm.ElidedText(text, option.TextElideMode(), textRect.Width)

	pal := option.Palette()
	defer pal.Delete()
	font := option.Font()
	defer font.Delete()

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

// FileTree wraps a QTreeView backed by KDirModel -> KDirSortFilterProxyModel ->
// displayProxy, configured for expandable folders in list view.
type FileTree struct {
	view          *qtwidgets.QTreeView
	dirModel      *kiowidgets.KDirModel
	proxyModel    *kiofilewidgets.KDirSortFilterProxyModel
	qtProxy       *qtcore.QSortFilterProxyModel
	display       *displayProxy
	currentURL    string
	applyingPrefs bool
	trailingWidth int
	lastSortCol   int
	lastSortOrder qtcore.SortOrder

	onNavigateDir func(url string)
	onOpenFile    func(item *kiocore.KFileItem)
	onStatus      func(Status)
	onPrefsChange func()
}

// New constructs a FileTree parented to parent and applies initial view preferences.
func New(parent qtwidgets.QWidgetLike, prefs config.ViewSettings) *FileTree {
	view := qtwidgets.NewQTreeView(parent)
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
	}
	qtcore.NewQIdentityProxyModelWith(disp, view)
	disp.SetSourceModel(qtProxy)

	hdr := &paddedHeaderView{}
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

	ft := &FileTree{
		view:          view,
		dirModel:      dirModel,
		proxyModel:    proxyModel,
		qtProxy:       qtProxy,
		display:       disp,
		trailingWidth: defaultTrailingWidth,
		lastSortCol:   int(kiowidgets.KDirModelName),
		lastSortOrder: qtcore.AscendingOrder,
	}

	ft.applyPrefs(prefs, false)
	ft.wireSignals()
	return ft
}

// Widget returns the underlying QTreeView.
func (ft *FileTree) Widget() *qtwidgets.QTreeView {
	return ft.view
}

// DirModel returns the underlying KDirModel.
func (ft *FileTree) DirModel() *kiowidgets.KDirModel {
	return ft.dirModel
}

// CurrentURL returns the directory URL currently displayed at the tree root.
func (ft *FileTree) CurrentURL() string {
	return ft.currentURL
}

// OnNavigateDir registers a callback invoked when the user activates a folder (double-click or Enter).
func (ft *FileTree) OnNavigateDir(f func(url string)) {
	ft.onNavigateDir = f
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

// OpenURL loads url into the tree root.
func (ft *FileTree) OpenURL(url string) {
	ft.currentURL = url
	ft.view.ClearSelection()
	ft.dirModel.OpenUrl(url)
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
// folders-first, columns, and sort settings live.
func (ft *FileTree) ApplyViewPrefs(prefs config.ViewSettings) {
	hiddenChanged := ft.dirModel.DirLister().ShowHiddenFiles() != prefs.ShowHidden
	dateFormatChanged := ft.display.dateFormat != prefs.DateFormat
	sizeFormatChanged := ft.display.sizeFormat != prefs.SizeFormat
	displayChanged := ft.display.showFolderSizes != prefs.ShowFolderSizes || dateFormatChanged || sizeFormatChanged
	ft.display.showFolderSizes = prefs.ShowFolderSizes
	ft.display.sizeFormat = prefs.SizeFormat
	ft.display.dateFormat = prefs.DateFormat
	ft.proxyModel.SetSortFoldersFirst(prefs.FoldersFirst)
	ft.applyPrefs(prefs, dateFormatChanged)
	if hiddenChanged {
		ft.Reload()
	} else if displayChanged {
		ft.view.Viewport().Update()
	}
}

// TargetDirURL returns the directory URL that a "New Folder" / "New File" action
// should target: if a single directory is selected, that directory; if a nested
// file is selected, its parent directory; otherwise the current root URL.
func (ft *FileTree) TargetDirURL() string {
	sel := ft.SelectedItems()
	if len(sel) == 1 && sel[0] != nil && !sel[0].IsNull() {
		if sel[0].IsDir() {
			return sel[0].Url()
		}
		if up := kiocore.UpUrl(sel[0].Url()); up != "" {
			return up
		}
	}
	return ft.currentURL
}

// CapturePrefs writes the current sort column, sort order, hidden flag, folder-size flag,
// and column widths into prefs.
func (ft *FileTree) CapturePrefs(prefs *config.ViewSettings) {
	prefs.ShowHidden = ft.ShowHidden()
	prefs.ShowFolderSizes = ft.display.showFolderSizes
	prefs.SizeFormat = ft.display.sizeFormat
	prefs.DateFormat = ft.display.dateFormat
	prefs.FoldersFirst = ft.proxyModel.SortFoldersFirst()

	header := ft.view.Header()
	sortSec := header.SortIndicatorSection()
	if sortSec == trailingCol {
		sortSec = ft.lastSortCol
	}
	prefs.SortColumn = bridge.ColumnKey(sortSec)
	if header.SortIndicatorOrder() == qtcore.DescendingOrder {
		prefs.SortOrder = "desc"
	} else {
		prefs.SortOrder = "asc"
	}

	if prefs.ColumnWidths == nil {
		prefs.ColumnWidths = make(map[string]int)
	}
	for col := 0; col < int(kiowidgets.KDirModelColumnCount); col++ {
		if !ft.view.IsColumnHidden(col) {
			if w := ft.view.ColumnWidth(col); w > 0 {
				prefs.ColumnWidths[bridge.ColumnKey(col)] = w
			}
		}
	}
	prefs.ColumnWidths["trailing"] = ft.trailingWidth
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
	st := Status{
		TotalItems: ft.display.RowCount(qtcore.NewQModelIndex()),
	}
	for _, item := range ft.SelectedItems() {
		st.SelectedCount++
		if item.IsDir() {
			st.SelectedDirs++
		} else {
			st.SelectedFiles++
			st.SelectedBytes += item.Size()
		}
	}
	return st
}

// RowCount returns the number of top-level rows visible in the tree.
func (ft *FileTree) RowCount() int {
	return ft.display.RowCount(qtcore.NewQModelIndex())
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
	hdrW := fm.HorizontalAdvance("Modified") + 24

	// Match Qt's horizontal text cell margin plus our left/right column padding.
	margin := (ft.view.Style().PixelMetric(qtwidgets.QStylePM_FocusFrameHMargin)+1+cellHPadding)*2 + 4
	w := dateW + margin
	if minW := hdrW + margin; w < minW {
		w = minW
	}
	ft.view.SetColumnWidth(col, w)
}

// fitNameColumn sizes the Name column so all visible columns fit inside the
// viewport while preserving the user's chosen trailing column width.
func (ft *FileTree) fitNameColumn() {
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
	if nameW < 160 {
		nameW = 160
	}
	prev := ft.applyingPrefs
	ft.applyingPrefs = true
	ft.view.SetColumnWidth(nameCol, nameW)
	ft.applyingPrefs = prev
}

func (ft *FileTree) applyPrefs(prefs config.ViewSettings, refitModified bool) {
	ft.applyingPrefs = true
	defer func() { ft.applyingPrefs = false }()

	ft.dirModel.DirLister().SetShowHiddenFiles(prefs.ShowHidden)

	visible := make(map[int]bool, len(prefs.Columns))
	for _, k := range prefs.Columns {
		visible[bridge.ColumnIndex(k)] = true
	}
	if len(visible) == 0 {
		visible[int(kiowidgets.KDirModelName)] = true
		visible[int(kiowidgets.KDirModelSize)] = true
		visible[int(kiowidgets.KDirModelModifiedTime)] = true
	}

	if tw, ok := prefs.ColumnWidths["trailing"]; ok && tw >= 0 {
		ft.trailingWidth = tw
	} else {
		ft.trailingWidth = defaultTrailingWidth
	}

	header := ft.view.Header()
	header.SetMinimumSectionSize(0)
	header.SetStretchLastSection(true)
	modSaved := false
	for col := 0; col < int(kiowidgets.KDirModelColumnCount); col++ {
		hide := !visible[col]
		ft.view.SetColumnHidden(col, hide)
		if !hide {
			header.SetSectionResizeMode(col, qtwidgets.QHeaderViewInteractive)
			key := bridge.ColumnKey(col)
			if w, ok := prefs.ColumnWidths[key]; ok && w > 24 {
				ft.view.SetColumnWidth(col, w)
				if col == int(kiowidgets.KDirModelModifiedTime) {
					modSaved = true
				}
			}
		}
	}
	ft.view.SetColumnHidden(trailingCol, false)
	header.SetSectionResizeMode(trailingCol, qtwidgets.QHeaderViewInteractive)
	ft.view.SetColumnWidth(trailingCol, ft.trailingWidth)

	if refitModified || !modSaved {
		ft.fitModifiedColumn()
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
	ft.view.OnDoubleClicked(func(idx *qtcore.QModelIndex) {
		ft.activateIndex(idx)
	})

	ft.view.OverrideKeyPressEvent(func(super func(*qtgui.QKeyEvent), e *qtgui.QKeyEvent) {
		switch qtcore.Key(e.Key()) {
		case qtcore.Key_Return, qtcore.Key_Enter:
			if idx := ft.view.CurrentIndex(); idx != nil && idx.IsValid() {
				ft.activateIndex(idx)
				return
			}
		}
		super(e)
	})

	ft.view.OverrideResizeEvent(func(super func(*qtgui.QResizeEvent), e *qtgui.QResizeEvent) {
		super(e)
		ft.fitNameColumn()
	})

	if sel := ft.view.SelectionModel(); sel != nil {
		sel.OnSelectionChanged(func(*qtcore.QItemSelection, *qtcore.QItemSelection) {
			ft.emitStatus()
		})
	}

	dl := ft.dirModel.DirLister()
	dl.OnCompleted(func() { ft.emitStatus() })
	dl.OnItemsAdded(func(string, []*kiocore.KFileItem) { ft.emitStatus() })
	dl.OnItemsDeleted(func([]*kiocore.KFileItem) { ft.emitStatus() })
	dl.OnClear(func() { ft.emitStatus() })

	header := ft.view.Header()
	header.OnSortIndicatorChanged(func(section int, order qtcore.SortOrder) {
		if ft.applyingPrefs {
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
	header.OnSectionResized(func(section int, _ int, _ int) {
		if ft.applyingPrefs {
			return
		}
		if section != trailingCol {
			if avail := ft.view.Viewport().Width(); avail > 0 {
				nonTrailing := 0
				for col := 0; col < int(kiowidgets.KDirModelColumnCount); col++ {
					if !ft.view.IsColumnHidden(col) {
						nonTrailing += ft.view.ColumnWidth(col)
					}
				}
				tw := avail - nonTrailing
				if tw < 0 {
					tw = 0
				}
				ft.trailingWidth = tw
			}
		}
		if ft.onPrefsChange != nil {
			ft.onPrefsChange()
		}
	})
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

func (ft *FileTree) emitStatus() {
	if ft.onStatus == nil || !ft.view.Alive() || !ft.qtProxy.Alive() || !ft.dirModel.Alive() || !ft.display.Alive() {
		return
	}
	ft.onStatus(ft.Status())
}
