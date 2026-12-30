package app

import (
	"fmt"
	"strings"

	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/search"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
)

const (
	searchColName = iota
	searchColLocation
	searchColSize
	searchColModified
	searchColCount
)

type searchResultsModel struct {
	qtcore.QAbstractTableModelBase
	results    []search.Result
	prefs      config.ViewSettings
	mimeDB     *qtcore.QMimeDatabase
	iconCache  map[string]*qtgui.QIcon
	folderIcon *qtgui.QIcon
	fileIcon   *qtgui.QIcon
}

func newSearchResultsModel(parent qtcore.QObjectLike, prefs config.ViewSettings) *searchResultsModel {
	m := &searchResultsModel{
		prefs:     prefs,
		mimeDB:    qtcore.NewQMimeDatabase(),
		iconCache: make(map[string]*qtgui.QIcon),
	}
	qtcore.NewQAbstractTableModelWith(m, parent)
	return m
}

func (m *searchResultsModel) setResults(results []search.Result) {
	m.BeginResetModel()
	m.results = results
	m.EndResetModel()
}

func (m *searchResultsModel) applyPrefs(prefs config.ViewSettings) {
	m.prefs = prefs
	if !m.Alive() {
		return
	}
	if len(m.results) > 0 {
		tl := m.Index(0, 0)
		br := m.Index(len(m.results)-1, searchColCount-1)
		m.EmitDataChanged(tl, br)
		tl.Delete()
		br.Delete()
	}
	m.EmitHeaderDataChanged(qtcore.Horizontal, 0, searchColCount-1)
}

func (m *searchResultsModel) RowCount(parent *qtcore.QModelIndex) int {
	if parent != nil && parent.IsValid() {
		return 0
	}
	return len(m.results)
}

func (m *searchResultsModel) ColumnCount(parent *qtcore.QModelIndex) int {
	if parent != nil && parent.IsValid() {
		return 0
	}
	return searchColCount
}

func (m *searchResultsModel) alignmentForCol(col int) qtcore.Alignment {
	switch col {
	case searchColSize:
		if m.prefs.ColumnAlignment("size") == config.AlignRight {
			return qtcore.AlignRight | qtcore.AlignVCenter
		}
	case searchColModified:
		if m.prefs.ColumnAlignment("modified") == config.AlignRight {
			return qtcore.AlignRight | qtcore.AlignVCenter
		}
	}
	return qtcore.AlignLeft | qtcore.AlignVCenter
}

func (m *searchResultsModel) HeaderData(section int, orientation qtcore.Orientations, role int) *qtcore.QVariant {
	if qtcore.ItemDataRole(role) == qtcore.ToolTipRole {
		return qtcore.NewQVariant()
	}
	if orientation == qtcore.Horizontal {
		switch qtcore.ItemDataRole(role) {
		case qtcore.DisplayRole:
			switch section {
			case searchColName:
				return qtcore.NewQVariantOf("Name")
			case searchColLocation:
				return qtcore.NewQVariantOf("Location")
			case searchColSize:
				return qtcore.NewQVariantOf("Size")
			case searchColModified:
				return qtcore.NewQVariantOf("Modified")
			}
		case qtcore.TextAlignmentRole:
			return qtcore.NewQVariantOf(int(m.alignmentForCol(section)))
		}
	}
	return m.Super().HeaderData(section, orientation, role)
}

func (m *searchResultsModel) iconForResult(r search.Result) *qtgui.QIcon {
	if r.IsDir {
		if m.folderIcon == nil {
			ic := qtgui.QIconFromTheme("inode-directory")
			if ic.IsNull() {
				ic.Delete()
				ic = qtgui.QIconFromTheme("folder")
			}
			m.folderIcon = ic
		}
		return m.folderIcon
	}
	if m.mimeDB == nil {
		return nil
	}
	mt := m.mimeDB.MimeTypeForFileFull(r.Name, qtcore.QMimeDatabaseMatchExtension)
	iconName := mt.IconName()
	genericName := mt.GenericIconName()
	mt.Delete()

	for _, name := range []string{iconName, genericName} {
		if name == "" {
			continue
		}
		if cached, ok := m.iconCache[name]; ok {
			if cached != nil {
				return cached
			}
			continue
		}
		ic := qtgui.QIconFromTheme(name)
		if !ic.IsNull() {
			m.iconCache[name] = ic
			return ic
		}
		ic.Delete()
		m.iconCache[name] = nil
	}
	if m.fileIcon == nil {
		ic := qtgui.QIconFromTheme("text-x-generic")
		if ic.IsNull() {
			ic.Delete()
			ic = qtgui.QIconFromTheme("application-octet-stream")
		}
		m.fileIcon = ic
	}
	return m.fileIcon
}

func (m *searchResultsModel) Data(idx *qtcore.QModelIndex, role int) *qtcore.QVariant {
	if qtcore.ItemDataRole(role) == qtcore.ToolTipRole {
		return qtcore.NewQVariant()
	}
	if idx == nil || !idx.IsValid() {
		return qtcore.NewQVariant()
	}
	row := idx.Row()
	if row < 0 || row >= len(m.results) {
		return qtcore.NewQVariant()
	}
	r := m.results[row]
	col := idx.Column()

	switch qtcore.ItemDataRole(role) {
	case qtcore.DisplayRole:
		switch col {
		case searchColName:
			return qtcore.NewQVariantOf(r.Name)
		case searchColLocation:
			if r.RelDir == "" {
				return qtcore.NewQVariantOf(".")
			}
			return qtcore.NewQVariantOf(r.RelDir)
		case searchColSize:
			if r.IsDir {
				return qtcore.NewQVariant()
			}
			return qtcore.NewQVariantOf(config.FormatSize(r.Size, m.prefs.SizeFormat))
		case searchColModified:
			if r.ModTime.IsZero() {
				return qtcore.NewQVariant()
			}
			layout := m.prefs.DateFormat
			if layout == "" {
				layout = config.DefaultDateFormat
			}
			return qtcore.NewQVariantOf(config.FormatTime(r.ModTime.Local(), layout))
		}
	case qtcore.DecorationRole:
		if col == searchColName {
			if ic := m.iconForResult(r); ic != nil && !ic.IsNull() {
				return ic.ToQVariant()
			}
		}
	case qtcore.TextAlignmentRole:
		return qtcore.NewQVariantOf(int(m.alignmentForCol(col)))
	}
	return qtcore.NewQVariant()
}

type searchRowDelegate struct {
	qtwidgets.QStyledItemDelegateBase
	model *searchResultsModel
}

func (d *searchRowDelegate) Paint(painter *qtgui.QPainter, option *qtwidgets.QStyleOptionViewItem, index *qtcore.QModelIndex) {
	if index != nil && index.IsValid() {
		row := index.Row()
		if row >= 0 && row < len(d.model.results) && d.model.results[row].Hidden {
			painter.Save()
			painter.SetOpacity(0.6)
			defer painter.Restore()
		}
	}
	d.Super().Paint(painter, option, index)
}

type themeChangeFilter struct {
	qtcore.QObjectBase
	onChange func()
}

func (f *themeChangeFilter) EventFilter(_ *qtcore.QObject, ev *qtcore.QEvent) bool {
	switch ev.Type() {
	case qtcore.QEventApplicationPaletteChange, qtcore.QEventThemeChange:
		if f.onChange != nil {
			f.onChange()
		}
	}
	return false
}

// searchResultsView displays ranked recursive search results in a flat
// native table view matching FileTree's look and keyboard ergonomics.
type searchResultsView struct {
	view  *qtwidgets.QTreeView
	model *searchResultsModel

	onActivate    func(search.Result)
	onEscape      func()
	onSelection   func()
	onContextMenu func(globalPos qtcore.QPoint, clicked *search.Result)
}

// searchTreeView avoids backing-store scroll blitting on the viewport so
// scrolling long search result lists always repaints cleanly without leaving
// stale pixel strips along the bottom edge.
type searchTreeView struct {
	qtwidgets.QTreeViewBase
}

func (v *searchTreeView) ScrollContentsBy(dx, dy int) {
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

func newSearchResultsView(parent qtwidgets.QWidgetLike, prefs config.ViewSettings) *searchResultsView {
	view := qtwidgets.NewQTreeViewWith(&searchTreeView{}, parent)
	view.SetObjectName("searchResultsView")
	view.SetRootIsDecorated(false)
	view.SetItemsExpandable(false)
	view.SetUniformRowHeights(true)
	view.SetAllColumnsShowFocus(true)
	view.SetAlternatingRowColors(false)
	view.SetSelectionBehavior(qtwidgets.QAbstractItemViewSelectRows)
	view.SetSelectionMode(qtwidgets.QAbstractItemViewExtendedSelection)
	view.SetEditTriggers(qtwidgets.QAbstractItemViewNoEditTriggers)
	view.SetIconSize(qtcore.QSize{Width: 22, Height: 22})

	model := newSearchResultsModel(view, prefs)
	view.SetModel(model)

	delegate := &searchRowDelegate{model: model}
	qtwidgets.NewQStyledItemDelegateWith(delegate, view)
	view.SetItemDelegate(delegate)

	hdr := view.Header()
	hdr.SetStretchLastSection(false)
	hdr.SetSectionResizeMode(searchColName, qtwidgets.QHeaderViewInteractive)
	hdr.SetSectionResizeMode(searchColLocation, qtwidgets.QHeaderViewStretch)
	hdr.SetSectionResizeMode(searchColSize, qtwidgets.QHeaderViewInteractive)
	hdr.SetSectionResizeMode(searchColModified, qtwidgets.QHeaderViewResizeToContents)
	view.SetColumnWidth(searchColName, 260)
	view.SetColumnWidth(searchColSize, 100)

	suppressTooltips(view, view, view.Viewport(), hdr, hdr.Viewport())

	sv := &searchResultsView{
		view:  view,
		model: model,
	}

	themeFilter := &themeChangeFilter{onChange: sv.ClearIconCache}
	qtcore.NewQObjectWith(themeFilter, view)
	view.InstallEventFilter(themeFilter)

	view.OnDoubleClicked(func(idx *qtcore.QModelIndex) {
		sv.activateIndex(idx)
	})
	view.SetContextMenuPolicy(qtcore.CustomContextMenu)
	view.OnCustomContextMenuRequested(func(pos qtcore.QPoint) {
		if sv.onContextMenu == nil {
			return
		}
		idx := view.IndexAt(pos)
		var clicked *search.Result
		if idx != nil && idx.IsValid() {
			if sel := view.SelectionModel(); sel != nil && !sel.IsSelected(idx) {
				sel.SetCurrentIndex(idx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
			}
			if r, ok := sv.resultAt(idx.Row()); ok {
				cp := r
				clicked = &cp
			}
		} else {
			view.ClearSelection()
		}
		sv.onContextMenu(view.Viewport().MapToGlobal(pos), clicked)
	})
	if sel := view.SelectionModel(); sel != nil {
		sel.OnSelectionChanged(func(*qtcore.QItemSelection, *qtcore.QItemSelection) {
			if sv.onSelection != nil {
				sv.onSelection()
			}
		})
	}
	view.OverrideKeyPressEvent(func(super func(*qtgui.QKeyEvent), e *qtgui.QKeyEvent) {
		switch qtcore.Key(e.Key()) {
		case qtcore.Key_Return, qtcore.Key_Enter:
			mods := e.Modifiers()
			if mods == qtcore.NoModifier || mods == qtcore.KeypadModifier {
				if idx := view.CurrentIndex(); idx != nil && idx.IsValid() {
					sv.activateIndex(idx)
					return
				}
			}
		case qtcore.Key_Escape:
			if sv.onEscape != nil {
				sv.onEscape()
				return
			}
		}
		super(e)
	})

	return sv
}

func (sv *searchResultsView) Widget() *qtwidgets.QTreeView {
	return sv.view
}

func (sv *searchResultsView) SetResults(results []search.Result) {
	// Preserve selection across streaming search updates when the same URLs remain.
	var prevSel map[string]bool
	var prevCur string
	if len(results) > 0 && sv.view.Alive() {
		if sel := sv.SelectedResults(); len(sel) > 0 {
			prevSel = make(map[string]bool, len(sel))
			for _, r := range sel {
				prevSel[r.URL] = true
			}
		}
		if cur := sv.view.CurrentIndex(); cur != nil && cur.IsValid() {
			if r, ok := sv.resultAt(cur.Row()); ok {
				prevCur = r.URL
			}
		}
	}
	sv.model.setResults(results)
	if len(prevSel) == 0 && prevCur == "" {
		return
	}
	selModel := sv.view.SelectionModel()
	if selModel == nil {
		return
	}
	for row, r := range results {
		idx := sv.model.Index(row, 0)
		if idx == nil || !idx.IsValid() {
			if idx != nil {
				idx.Delete()
			}
			continue
		}
		if prevSel[r.URL] {
			selModel.Select(idx, qtcore.QItemSelectionModelSelect|qtcore.QItemSelectionModelRows)
		}
		if r.URL == prevCur {
			selModel.SetCurrentIndex(idx, qtcore.QItemSelectionModelNoUpdate)
		}
		idx.Delete()
	}
}

func (sv *searchResultsView) ApplyViewPrefs(prefs config.ViewSettings) {
	sv.model.applyPrefs(prefs)
}

func (sv *searchResultsView) ClearIconCache() {
	sv.clearIcons()
	m := sv.model
	if len(m.results) > 0 && m.Alive() {
		tl := m.Index(0, searchColName)
		br := m.Index(len(m.results)-1, searchColName)
		m.EmitDataChanged(tl, br)
		tl.Delete()
		br.Delete()
	}
}

func (sv *searchResultsView) clearIcons() {
	m := sv.model
	if m.folderIcon != nil {
		m.folderIcon.Delete()
		m.folderIcon = nil
	}
	if m.fileIcon != nil {
		m.fileIcon.Delete()
		m.fileIcon = nil
	}
	for k, ic := range m.iconCache {
		if ic != nil {
			ic.Delete()
		}
		delete(m.iconCache, k)
	}
}

// Cleanup frees native QIcon and QMimeDatabase resources owned by the search model.
func (sv *searchResultsView) Cleanup() {
	sv.clearIcons()
	if sv.model.mimeDB != nil {
		sv.model.mimeDB.Delete()
		sv.model.mimeDB = nil
	}
}

func (sv *searchResultsView) RowCount() int {
	return len(sv.model.results)
}

func (sv *searchResultsView) ResultAt(row int) (search.Result, bool) {
	return sv.resultAt(row)
}

func (sv *searchResultsView) resultAt(row int) (search.Result, bool) {
	if row < 0 || row >= len(sv.model.results) {
		return search.Result{}, false
	}
	return sv.model.results[row], true
}

func (sv *searchResultsView) activateIndex(idx *qtcore.QModelIndex) {
	if idx == nil || !idx.IsValid() || sv.onActivate == nil {
		return
	}
	if r, ok := sv.resultAt(idx.Row()); ok {
		sv.onActivate(r)
	}
}

func (sv *searchResultsView) FocusFirstItem() {
	sv.view.SetFocus()
	if len(sv.model.results) == 0 {
		return
	}
	first := sv.model.Index(0, 0)
	if first == nil || !first.IsValid() {
		if first != nil {
			first.Delete()
		}
		return
	}
	defer first.Delete()
	if sel := sv.view.SelectionModel(); sel != nil {
		sel.SetCurrentIndex(first, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
	} else {
		sv.view.SetCurrentIndex(first)
	}
}

func (sv *searchResultsView) SelectedResults() []search.Result {
	sel := sv.view.SelectionModel()
	if sel == nil {
		return nil
	}
	rows := sel.SelectedRows()
	if len(rows) == 0 {
		return nil
	}
	out := make([]search.Result, 0, len(rows))
	for _, row := range rows {
		if r, ok := sv.resultAt(row.Row()); ok {
			out = append(out, r)
		}
	}
	return out
}

func (sv *searchResultsView) SelectedURLs() []string {
	sel := sv.SelectedResults()
	if len(sel) == 0 {
		return nil
	}
	urls := make([]string, 0, len(sel))
	for _, r := range sel {
		urls = append(urls, r.URL)
	}
	return urls
}

func (sv *searchResultsView) SelectedKFileItems() []*kiocore.KFileItem {
	sel := sv.SelectedResults()
	if len(sel) == 0 {
		return nil
	}
	items := make([]*kiocore.KFileItem, 0, len(sel))
	for _, r := range sel {
		if it := kiocore.NewKFileItemWithUrl(r.URL); it != nil && !it.IsNull() {
			items = append(items, it)
		}
	}
	return items
}

func (sv *searchResultsView) statusSummary(p search.Progress, sizeFmt string) string {
	sel := sv.SelectedResults()
	if len(sel) == 1 && sel[0].Name != "" {
		return sel[0].Name
	}

	var b strings.Builder
	switch {
	case !p.Done && p.TotalHits == 0:
		b.WriteString("Searching…")
	case !p.Done:
		fmt.Fprintf(&b, "Searching… (%d matches)", p.TotalHits)
	case p.Truncated:
		fmt.Fprintf(&b, "%d+ matches (showing top %d)", p.TotalHits, len(p.Results))
	case len(p.Results) == 1:
		b.WriteString("1 match")
	default:
		fmt.Fprintf(&b, "%d matches", len(p.Results))
	}

	if len(sel) > 0 {
		var files int
		var bytes uint64
		for _, r := range sel {
			if !r.IsDir {
				files++
				bytes += r.Size
			}
		}
		b.WriteString(formatSelectionSuffix(len(sel), files, bytes, sizeFmt))
	}
	return b.String()
}

func formatSelectionSuffix(selectedCount, selectedFiles int, selectedBytes uint64, sizeFmt string) string {
	if selectedCount <= 0 {
		return ""
	}
	if selectedFiles > 0 {
		return fmt.Sprintf(" — %d selected (%s)", selectedCount, config.FormatSize(selectedBytes, sizeFmt))
	}
	return fmt.Sprintf(" — %d selected", selectedCount)
}
