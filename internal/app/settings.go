package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/desktop"
	"github.com/nomad-software/scout/internal/pathbar"
)

type choice struct {
	box    *qtwidgets.QComboBox
	values []string
}

func newChoice(labels, values []string, current string) choice {
	c := choice{box: qtwidgets.NewQComboBox(nil), values: values}
	for i, l := range labels {
		c.box.AddItem(l)
		if values[i] == current {
			c.box.SetCurrentIndex(i)
		}
	}
	return c
}

func (c choice) value() string {
	if i := c.box.CurrentIndex(); i >= 0 && i < len(c.values) {
		return c.values[i]
	}
	return ""
}

func settingsSection(layout *qtwidgets.QVBoxLayout, title string) (*qtwidgets.QGroupBox, *qtwidgets.QFormLayout) {
	box := qtwidgets.NewQGroupBoxWithTitle(title, nil)
	form := qtwidgets.NewQFormLayout(box)
	form.SetFieldGrowthPolicy(qtwidgets.QFormLayoutAllNonFixedFieldsGrow)
	layout.AddWidget(box)
	return box, form
}

func checkBox(text string, on bool) *qtwidgets.QCheckBox {
	c := qtwidgets.NewQCheckBoxWithText(text, nil)
	c.SetChecked(on)
	return c
}

type columnRow struct {
	shown *qtwidgets.QCheckBox
	align choice
}

type settingsDialog struct {
	dlg              *qtwidgets.QDialog
	tabs             *qtwidgets.QTabWidget
	showHidden       *qtwidgets.QCheckBox
	showFolderSizes  *qtwidgets.QCheckBox
	sizeFormat       *qtwidgets.QComboBox
	dateFormatInput  *qtwidgets.QLineEdit
	searchMaxDepth   *qtwidgets.QSpinBox
	columns          map[string]columnRow
	actionsTable     *qtwidgets.QTableWidget
	customActions    []config.CustomAction
	refreshActions   func(selectRow int)
	viewsTable       *qtwidgets.QTableWidget
	savedViews       []config.SavedView
	refreshViews     func(selectRow int)
	theme             *qtwidgets.QComboBox
	showToolbar       *qtwidgets.QCheckBox
	shortcutEdits     map[string]*qtwidgets.QKeySequenceEdit
	viewShortcutEdits map[string]*qtwidgets.QKeySequenceEdit
	syncViewShortcuts func()
	restoreShortcuts  *qtwidgets.QPushButton
	apply             func() bool
}

func selectedTableRow(table *qtwidgets.QTableWidget, count int) int {
	if sel := table.SelectionModel(); sel != nil {
		rows := sel.SelectedRows()
		if len(rows) > 0 {
			if r := rows[0].Row(); r >= 0 && r < count {
				return r
			}
		}
		return -1
	}
	if r := table.CurrentRow(); r >= 0 && r < count {
		return r
	}
	return -1
}

func formatViewLocations(v config.SavedView) string {
	left := pathbar.EditableText(v.LeftURL)
	if !v.Split {
		return left
	}
	right := pathbar.EditableText(v.RightURL)
	if right == "" {
		right = left
	}
	return left + "  |  " + right
}

func customActionTargetLabel(target string) string {
	switch target {
	case config.CustomActionFiles:
		return "Files only"
	case config.CustomActionFolders:
		return "Folders only"
	default:
		return "Files and folders"
	}
}

func promptCustomAction(parent qtwidgets.QWidgetLike, title string, initial config.CustomAction) (config.CustomAction, bool) {
	dlg := qtwidgets.NewQDialog(parent)
	defer func() {
		if dlg.Alive() {
			dlg.DeleteLater()
		}
	}()
	dlg.SetWindowTitle(title)
	dlg.SetMinimumWidth(460)

	lay := qtwidgets.NewQVBoxLayout(dlg)
	form := qtwidgets.NewQFormLayout(nil)
	form.SetFieldGrowthPolicy(qtwidgets.QFormLayoutAllNonFixedFieldsGrow)

	nameEdit := qtwidgets.NewQLineEdit(nil)
	nameEdit.SetObjectName("customActionName")
	nameEdit.SetText(initial.Name)
	nameEdit.SetPlaceholderText("e.g. Open in VS Code")
	form.AddRowText("Name:", nameEdit)

	cmdEdit := qtwidgets.NewQLineEdit(nil)
	cmdEdit.SetObjectName("customActionCommand")
	cmdEdit.SetText(initial.Command)
	cmdEdit.SetPlaceholderText("e.g. code  or  bash -c 'echo \"$@\"'")
	form.AddRowText("Command:", cmdEdit)

	cmdHelp := qtwidgets.NewQLabelWithText(
		"Selected file paths are appended as arguments automatically (e.g. code or myscript.sh).\n"+
			"Placeholders: %f first path, %F all paths, %u first URL, %U all URLs, %d folder, or $@ in a shell command.",
		nil,
	)
	cmdHelp.SetObjectName("customActionHelp")
	cmdHelp.SetWordWrap(true)
	cmdHelp.SetEnabled(false)
	form.AddRowText("", cmdHelp)

	target := initial.Target
	if target == "" {
		target = config.CustomActionAll
	}
	targetChoice := newChoice(
		[]string{"Files and folders", "Files only", "Folders only"},
		[]string{config.CustomActionAll, config.CustomActionFiles, config.CustomActionFolders},
		target,
	)
	targetChoice.box.SetObjectName("customActionTarget")
	form.AddRowText("Applies to:", targetChoice.box)

	lay.AddLayout(form)

	buttons := qtwidgets.NewQDialogButtonBoxWithStandardButton(
		qtwidgets.QDialogButtonBoxOk|qtwidgets.QDialogButtonBoxCancel,
		dlg,
	)
	okBtn := buttons.Button(qtwidgets.QDialogButtonBoxOk)
	updateOK := func(string) {
		okBtn.SetEnabled(strings.TrimSpace(nameEdit.Text()) != "" && strings.TrimSpace(cmdEdit.Text()) != "")
	}
	updateOK("")
	nameEdit.OnTextChanged(updateOK)
	cmdEdit.OnTextChanged(updateOK)
	buttons.OnAccepted(func() { dlg.Accept() })
	buttons.OnRejected(dlg.Reject)
	lay.AddWidget(buttons)

	dlg.Resize(460, dlg.SizeHint().Height)
	nameEdit.SetFocus()

	if dlg.Exec() != int(qtwidgets.QDialogAccepted) || !nameEdit.Alive() {
		return config.CustomAction{}, false
	}
	return config.CustomAction{
		Name:    strings.TrimSpace(nameEdit.Text()),
		Command: strings.TrimSpace(cmdEdit.Text()),
		Target:  targetChoice.value(),
	}, true
}

func (w *MainWindow) newSettingsDialog() *settingsDialog {
	w.captureSettings()
	cfg := w.cfg

	s := &settingsDialog{}
	dlg := qtwidgets.NewQDialog(w.win)
	s.dlg = dlg
	dlg.SetObjectName("scoutSettingsDialog")
	dlg.SetWindowTitle("Settings")

	root := qtwidgets.NewQVBoxLayout(dlg)
	s.tabs = qtwidgets.NewQTabWidget(dlg)
	s.tabs.SetUsesScrollButtons(false)

	// ---- General tab
	general := qtwidgets.NewQWidget(nil)
	gl := qtwidgets.NewQVBoxLayout(general)

	_, vf := settingsSection(gl, "File List")
	showHidden := checkBox("Show hidden files", cfg.View.ShowHidden)
	showHidden.SetObjectName("settingsShowHidden")
	s.showHidden = showHidden
	vf.AddRowText("", showHidden)

	foldersFirst := checkBox("Show folders before files", cfg.View.FoldersFirst)
	foldersFirst.SetObjectName("settingsFoldersFirst")
	vf.AddRowText("", foldersFirst)

	showFolderSizes := checkBox("Show folder sizes", cfg.View.ShowFolderSizes)
	showFolderSizes.SetObjectName("settingsShowFolderSizes")
	s.showFolderSizes = showFolderSizes
	vf.AddRowText("", showFolderSizes)

	sizeLabels := make([]string, len(config.SizeFormatOptions))
	sizeValues := make([]string, len(config.SizeFormatOptions))
	for i, opt := range config.SizeFormatOptions {
		sizeLabels[i] = opt.Label
		sizeValues[i] = opt.Format
	}
	sizeFmt := newChoice(sizeLabels, sizeValues, cfg.View.SizeFormat)
	sizeFmt.box.SetObjectName("settingsSizeFormat")
	s.sizeFormat = sizeFmt.box
	vf.AddRowText("Size format:", sizeFmt.box)

	// ---- Date & Time section
	_, df := settingsSection(gl, "Date && Time")
	presetBox := qtwidgets.NewQComboBox(nil)
	presetBox.SetObjectName("settingsDatePreset")
	customIdx := len(config.DateFormatOptions)
	matchedIdx := customIdx
	for i, opt := range config.DateFormatOptions {
		presetBox.AddItem(opt.Label)
		if opt.Format == cfg.View.DateFormat {
			matchedIdx = i
		}
	}
	presetBox.AddItem("Custom")
	presetBox.SetCurrentIndex(matchedIdx)
	df.AddRowText("Preset:", presetBox)

	fmtInput := qtwidgets.NewQLineEdit(nil)
	fmtInput.SetText(cfg.View.DateFormat)
	fmtInput.SetObjectName("settingsDateFormat")
	fmtInput.SetPlaceholderText("%Y-%m-%d %H:%M:%S")
	fmtInput.SetToolTip("Standard strftime (%Y-%m-%d %H:%M:%S, %-I:%M %P) or token (yyyy-MM-dd HH:mm:ss, dd/MM/yyyy h:mm ap) format")
	s.dateFormatInput = fmtInput
	df.AddRowText("Format:", fmtInput)

	previewSample := time.Now().Local()
	preview := qtwidgets.NewQLabelWithText(config.FormatTime(previewSample, cfg.View.DateFormat), nil)
	preview.SetObjectName("settingsDatePreview")
	df.AddRowText("Preview:", preview)

	syncingDate := false
	presetBox.OnCurrentIndexChanged(func(idx int) {
		if syncingDate || idx < 0 || idx >= len(config.DateFormatOptions) {
			return
		}
		syncingDate = true
		f := config.DateFormatOptions[idx].Format
		fmtInput.SetText(f)
		preview.SetText(config.FormatTime(previewSample, f))
		syncingDate = false
	})
	fmtInput.OnTextChanged(func(text string) {
		trimmed := strings.TrimSpace(text)
		preview.SetText(config.FormatTime(previewSample, trimmed))
		if syncingDate {
			return
		}
		syncingDate = true
		found := customIdx
		for i, opt := range config.DateFormatOptions {
			if opt.Format == trimmed {
				found = i
				break
			}
		}
		presetBox.SetCurrentIndex(found)
		syncingDate = false
	})

	// ---- Search section
	_, sf := settingsSection(gl, "Search")
	searchMaxDepth := qtwidgets.NewQSpinBox(nil)
	searchMaxDepth.SetObjectName("settingsSearchMaxDepth")
	searchMaxDepth.SetRange(config.MinSearchDepth, config.MaxSearchDepth)
	searchMaxDepth.SetSuffix(" levels")
	searchMaxDepth.SetValue(cfg.Search.MaxDepth)
	s.searchMaxDepth = searchMaxDepth
	sf.AddRowText("Max depth:", searchMaxDepth)

	gl.AddStretch()

	s.tabs.AddTab(general, "General")

	// ---- User interface tab
	uiPage := qtwidgets.NewQWidget(nil)
	ul := qtwidgets.NewQVBoxLayout(uiPage)

	_, wf := settingsSection(ul, "Window")
	themeLabels := make([]string, len(themes))
	themeValues := make([]string, len(themes))
	for i, t := range themes {
		themeLabels[i] = t.label
		themeValues[i] = t.name
	}
	themeChoice := newChoice(themeLabels, themeValues, cfg.UI.Theme)
	themeChoice.box.SetObjectName("settingsTheme")
	s.theme = themeChoice.box
	wf.AddRowText("Theme:", themeChoice.box)

	showToolbar := checkBox("Show the toolbar", cfg.UI.ShowToolbar)
	showToolbar.SetObjectName("settingsShowToolbar")
	s.showToolbar = showToolbar
	wf.AddRowText("", showToolbar)

	ul.AddStretch()

	s.tabs.AddTab(uiPage, "User interface")

	// ---- Columns tab
	colsPage := qtwidgets.NewQWidget(nil)
	cl := qtwidgets.NewQVBoxLayout(colsPage)

	colsTable := qtwidgets.NewQTableWidgetWithRows(0, 3, nil)
	colsTable.SetObjectName("settingsColumnsTable")
	colsTable.SetHorizontalHeaderLabels([]string{"Column", "Shown", "Alignment"})
	colsTable.VerticalHeader().SetVisible(false)
	colsTable.VerticalHeader().SetSectionResizeModeAll(qtwidgets.QHeaderViewResizeToContents)
	colsTable.SetSelectionMode(qtwidgets.QAbstractItemViewNoSelection)
	colsTable.SetEditTriggers(qtwidgets.QAbstractItemViewNoEditTriggers)
	colsTable.SetFocusPolicy(qtcore.NoFocus)
	colsTable.SetHorizontalScrollBarPolicy(qtcore.ScrollBarAlwaysOff)
	colsHdr := colsTable.HorizontalHeader()
	colsHdr.SetSectionResizeMode(0, qtwidgets.QHeaderViewStretch)
	colsHdr.SetSectionResizeMode(1, qtwidgets.QHeaderViewResizeToContents)
	colsHdr.SetSectionResizeMode(2, qtwidgets.QHeaderViewResizeToContents)

	s.columns = make(map[string]columnRow, 4)

	columnSpecs := []struct {
		key      string
		label    string
		required bool
	}{
		{key: "name", label: "Name", required: true},
		{key: "size", label: "Size"},
		{key: "modified", label: "Modified"},
		{key: "permissions", label: "Permissions"},
	}

	for _, spec := range columnSpecs {
		rowIdx := colsTable.RowCount()
		colsTable.InsertRow(rowIdx)

		nameItem := qtwidgets.NewQTableWidgetItemWithText(spec.label)
		nameItem.SetFlags(qtcore.ItemIsEnabled)
		colsTable.SetItem(rowIdx, 0, nameItem)

		isShown := spec.required || slices.Contains(cfg.View.Columns, spec.key)
		chk := qtwidgets.NewQCheckBox(nil)
		chk.SetObjectName("settingsColShown_" + spec.key)
		chk.SetChecked(isShown)
		if spec.required {
			chk.SetEnabled(false)
		}
		chkCell := qtwidgets.NewQWidget(nil)
		chkLay := qtwidgets.NewQHBoxLayout(chkCell)
		chkLay.SetContentsMargins(qtcore.QMargins{Left: 12, Top: 3, Right: 12, Bottom: 3})
		chkLay.AddStretch()
		chkLay.AddWidget(chk)
		chkLay.AddStretch()
		colsTable.SetCellWidget(rowIdx, 1, chkCell)

		alignVal := config.AlignLeft
		if !spec.required {
			alignVal = cfg.View.ColumnAlignment(spec.key)
		}
		alignChoice := newChoice(
			[]string{"Left", "Right"},
			[]string{config.AlignLeft, config.AlignRight},
			alignVal,
		)
		alignChoice.box.SetObjectName("settingsColAlign_" + spec.key)
		alignChoice.box.SetMinimumWidth(110)
		if spec.required {
			alignChoice.box.SetEnabled(false)
		} else {
			alignChoice.box.SetEnabled(isShown)
			box := alignChoice.box
			chk.OnToggled(func(checked bool) {
				box.SetEnabled(checked)
			})
		}
		alignCell := qtwidgets.NewQWidget(nil)
		alignLay := qtwidgets.NewQHBoxLayout(alignCell)
		alignLay.SetContentsMargins(qtcore.QMargins{Left: 6, Top: 3, Right: 6, Bottom: 3})
		alignLay.AddWidget(alignChoice.box)
		colsTable.SetCellWidget(rowIdx, 2, alignCell)

		s.columns[spec.key] = columnRow{shown: chk, align: alignChoice}
	}

	cl.AddWidgetFull(colsTable, 1, 0)
	s.tabs.AddTab(colsPage, "Columns")

	// ---- Actions tab (custom context menu commands)
	actionsPage := qtwidgets.NewQWidget(nil)
	al := qtwidgets.NewQVBoxLayout(actionsPage)

	s.customActions = slices.Clone(cfg.CustomActions)
	actionsTable := qtwidgets.NewQTableWidgetWithRows(0, 3, nil)
	actionsTable.SetObjectName("settingsActionsTable")
	actionsTable.SetHorizontalHeaderLabels([]string{"Name", "Applies to", "Command"})
	actionsTable.VerticalHeader().SetVisible(false)
	actionsTable.SetSelectionBehavior(qtwidgets.QAbstractItemViewSelectRows)
	actionsTable.SetSelectionMode(qtwidgets.QAbstractItemViewSingleSelection)
	actionsTable.SetEditTriggers(qtwidgets.QAbstractItemViewNoEditTriggers)
	actionsHdr := actionsTable.HorizontalHeader()
	actionsHdr.SetSectionResizeMode(0, qtwidgets.QHeaderViewResizeToContents)
	actionsHdr.SetSectionResizeMode(1, qtwidgets.QHeaderViewResizeToContents)
	actionsHdr.SetSectionResizeMode(2, qtwidgets.QHeaderViewStretch)
	s.actionsTable = actionsTable
	al.AddWidgetFull(actionsTable, 1, 0)

	actionsHelp := qtwidgets.NewQLabelWithText(
		"Selected file paths are passed as arguments automatically, or use placeholders: "+
			"%f (first path), %F (all paths), %u / %U (URLs), %d (folder), or $@.",
		nil,
	)
	actionsHelp.SetObjectName("settingsActionsHelp")
	actionsHelp.SetWordWrap(true)
	actionsHelp.SetEnabled(false)
	al.AddWidget(actionsHelp)

	actBtnRow := qtwidgets.NewQHBoxLayout(nil)
	addActBtn := qtwidgets.NewQPushButtonWithText("Add…", nil)
	addActBtn.SetObjectName("settingsActionAdd")
	editActBtn := qtwidgets.NewQPushButtonWithText("Edit…", nil)
	editActBtn.SetObjectName("settingsActionEdit")
	removeActBtn := qtwidgets.NewQPushButtonWithText("Remove", nil)
	removeActBtn.SetObjectName("settingsActionRemove")
	upActBtn := qtwidgets.NewQPushButtonWithText("Move Up", nil)
	upActBtn.SetObjectName("settingsActionUp")
	downActBtn := qtwidgets.NewQPushButtonWithText("Move Down", nil)
	downActBtn.SetObjectName("settingsActionDown")
	actBtnRow.AddWidget(addActBtn)
	actBtnRow.AddWidget(editActBtn)
	actBtnRow.AddWidget(removeActBtn)
	actBtnRow.AddStretch()
	actBtnRow.AddWidget(upActBtn)
	actBtnRow.AddWidget(downActBtn)
	al.AddLayout(actBtnRow)

	selectedActionRow := func() int {
		return selectedTableRow(actionsTable, len(s.customActions))
	}

	updateActButtons := func() {
		row := selectedActionRow()
		valid := row >= 0 && row < len(s.customActions)
		editActBtn.SetEnabled(valid)
		removeActBtn.SetEnabled(valid)
		upActBtn.SetEnabled(valid && row > 0)
		downActBtn.SetEnabled(valid && row < len(s.customActions)-1)
	}

	s.refreshActions = func(selectRow int) {
		actionsTable.SetRowCount(0)
		for _, act := range s.customActions {
			r := actionsTable.RowCount()
			actionsTable.InsertRow(r)
			actionsTable.SetItem(r, 0, qtwidgets.NewQTableWidgetItemWithText(act.Name))
			actionsTable.SetItem(r, 1, qtwidgets.NewQTableWidgetItemWithText(customActionTargetLabel(act.Target)))
			actionsTable.SetItem(r, 2, qtwidgets.NewQTableWidgetItemWithText(act.Command))
		}
		if selectRow >= 0 && selectRow < len(s.customActions) {
			actionsTable.SetCurrentCell(selectRow, 0)
			actionsTable.SelectRow(selectRow)
		} else {
			actionsTable.ClearSelection()
			actionsTable.SetCurrentCell(-1, -1)
		}
		updateActButtons()
	}
	s.refreshActions(-1)

	actionsTable.OnItemSelectionChanged(updateActButtons)
	editSelectedAction := func() {
		row := selectedActionRow()
		if row < 0 || row >= len(s.customActions) {
			return
		}
		if updated, ok := promptCustomAction(dlg, "Edit Action", s.customActions[row]); ok {
			s.customActions[row] = updated
			s.refreshActions(row)
		}
	}
	actionsTable.OnCellDoubleClicked(func(int, int) { editSelectedAction() })
	addActBtn.OnClicked(func(bool) {
		if created, ok := promptCustomAction(dlg, "Add Action", config.CustomAction{Target: config.CustomActionAll}); ok {
			s.customActions = append(s.customActions, created)
			s.refreshActions(len(s.customActions) - 1)
		}
	})
	editActBtn.OnClicked(func(bool) { editSelectedAction() })
	removeActBtn.OnClicked(func(bool) {
		row := selectedActionRow()
		if row < 0 || row >= len(s.customActions) {
			return
		}
		s.customActions = slices.Delete(s.customActions, row, row+1)
		next := row
		if next >= len(s.customActions) {
			next = len(s.customActions) - 1
		}
		s.refreshActions(next)
	})
	upActBtn.OnClicked(func(bool) {
		row := selectedActionRow()
		if row <= 0 || row >= len(s.customActions) {
			return
		}
		s.customActions[row-1], s.customActions[row] = s.customActions[row], s.customActions[row-1]
		s.refreshActions(row - 1)
	})
	downActBtn.OnClicked(func(bool) {
		row := selectedActionRow()
		if row < 0 || row >= len(s.customActions)-1 {
			return
		}
		s.customActions[row+1], s.customActions[row] = s.customActions[row], s.customActions[row+1]
		s.refreshActions(row + 1)
	})

	s.tabs.AddTab(actionsPage, "Actions")

	// ---- Views tab (saved window layouts)
	viewsPage := qtwidgets.NewQWidget(nil)
	vl := qtwidgets.NewQVBoxLayout(viewsPage)

	s.savedViews = slices.Clone(cfg.SavedViews)
	viewsTable := qtwidgets.NewQTableWidgetWithRows(0, 4, nil)
	viewsTable.SetObjectName("settingsViewsTable")
	viewsTable.SetHorizontalHeaderLabels([]string{"Name", "Layout", "Size", "Locations"})
	viewsTable.VerticalHeader().SetVisible(false)
	viewsTable.SetSelectionBehavior(qtwidgets.QAbstractItemViewSelectRows)
	viewsTable.SetSelectionMode(qtwidgets.QAbstractItemViewSingleSelection)
	viewsTable.SetEditTriggers(qtwidgets.QAbstractItemViewNoEditTriggers)
	viewsTable.SetTextElideMode(qtcore.ElideMiddle)
	viewsHdr := viewsTable.HorizontalHeader()
	viewsHdr.SetSectionResizeMode(0, qtwidgets.QHeaderViewResizeToContents)
	viewsHdr.SetSectionResizeMode(1, qtwidgets.QHeaderViewResizeToContents)
	viewsHdr.SetSectionResizeMode(2, qtwidgets.QHeaderViewResizeToContents)
	viewsHdr.SetSectionResizeMode(3, qtwidgets.QHeaderViewStretch)
	s.viewsTable = viewsTable
	vl.AddWidgetFull(viewsTable, 1, 0)

	viewsHelp := qtwidgets.NewQLabelWithText(
		"Saved views capture the current window size, split mode, and open folder(s).",
		nil,
	)
	viewsHelp.SetObjectName("settingsViewsHelp")
	viewsHelp.SetWordWrap(true)
	viewsHelp.SetEnabled(false)
	vl.AddWidget(viewsHelp)

	viewBtnRow := qtwidgets.NewQHBoxLayout(nil)
	saveViewBtn := qtwidgets.NewQPushButtonWithText("Save Current…", nil)
	saveViewBtn.SetObjectName("settingsViewSave")
	deleteViewBtn := qtwidgets.NewQPushButtonWithText("Delete", nil)
	deleteViewBtn.SetObjectName("settingsViewDelete")
	upViewBtn := qtwidgets.NewQPushButtonWithText("Move Up", nil)
	upViewBtn.SetObjectName("settingsViewUp")
	downViewBtn := qtwidgets.NewQPushButtonWithText("Move Down", nil)
	downViewBtn.SetObjectName("settingsViewDown")
	viewBtnRow.AddWidget(saveViewBtn)
	viewBtnRow.AddWidget(deleteViewBtn)
	viewBtnRow.AddStretch()
	viewBtnRow.AddWidget(upViewBtn)
	viewBtnRow.AddWidget(downViewBtn)
	vl.AddLayout(viewBtnRow)

	selectedViewRow := func() int {
		return selectedTableRow(viewsTable, len(s.savedViews))
	}

	updateViewButtons := func() {
		row := selectedViewRow()
		valid := row >= 0 && row < len(s.savedViews)
		deleteViewBtn.SetEnabled(valid)
		upViewBtn.SetEnabled(valid && row > 0)
		downViewBtn.SetEnabled(valid && row < len(s.savedViews)-1)
	}

	s.refreshViews = func(selectRow int) {
		viewsTable.SetRowCount(0)
		for _, v := range s.savedViews {
			r := viewsTable.RowCount()
			viewsTable.InsertRow(r)
			layoutLabel := "Single"
			if v.Split {
				layoutLabel = "Split"
			}
			viewsTable.SetItem(r, 0, qtwidgets.NewQTableWidgetItemWithText(v.Name))
			viewsTable.SetItem(r, 1, qtwidgets.NewQTableWidgetItemWithText(layoutLabel))
			viewsTable.SetItem(r, 2, qtwidgets.NewQTableWidgetItemWithText(fmt.Sprintf("%d×%d", v.Width, v.Height)))
			locs := formatViewLocations(v)
			locItem := qtwidgets.NewQTableWidgetItemWithText(locs)
			locItem.SetToolTip(locs)
			viewsTable.SetItem(r, 3, locItem)
		}
		if selectRow >= 0 && selectRow < len(s.savedViews) {
			viewsTable.SetCurrentCell(selectRow, 0)
			viewsTable.SelectRow(selectRow)
		} else {
			viewsTable.ClearSelection()
			viewsTable.SetCurrentCell(-1, -1)
		}
		updateViewButtons()
		if s.syncViewShortcuts != nil {
			s.syncViewShortcuts()
		}
	}
	s.refreshViews(-1)

	viewsTable.OnItemSelectionChanged(updateViewButtons)
	saveViewBtn.OnClicked(func(bool) {
		if name, ok := promptViewName(dlg); ok && name != "" {
			var idx int
			s.savedViews, idx = upsertSavedView(s.savedViews, w.captureCurrentView(name))
			s.refreshViews(idx)
		}
	})
	deleteViewBtn.OnClicked(func(bool) {
		row := selectedViewRow()
		if row < 0 || row >= len(s.savedViews) {
			return
		}
		s.savedViews = slices.Delete(s.savedViews, row, row+1)
		next := row
		if next >= len(s.savedViews) {
			next = len(s.savedViews) - 1
		}
		s.refreshViews(next)
	})
	upViewBtn.OnClicked(func(bool) {
		row := selectedViewRow()
		if row <= 0 || row >= len(s.savedViews) {
			return
		}
		s.savedViews[row-1], s.savedViews[row] = s.savedViews[row], s.savedViews[row-1]
		s.refreshViews(row - 1)
	})
	downViewBtn.OnClicked(func(bool) {
		row := selectedViewRow()
		if row < 0 || row >= len(s.savedViews)-1 {
			return
		}
		s.savedViews[row+1], s.savedViews[row] = s.savedViews[row], s.savedViews[row+1]
		s.refreshViews(row + 1)
	})

	s.tabs.AddTab(viewsPage, "Views")

	// ---- Keyboard Shortcuts tab
	keysPage, readKeys := w.shortcutsTab(s)
	s.tabs.AddTab(keysPage, "Keyboard Shortcuts")

	root.AddWidget(s.tabs)

	buttons := qtwidgets.NewQDialogButtonBoxWithStandardButton(
		qtwidgets.QDialogButtonBoxOk|qtwidgets.QDialogButtonBoxCancel|qtwidgets.QDialogButtonBoxApply,
		nil,
	)
	root.AddWidget(buttons)

	s.apply = func() bool {
		bindings, viewKeys, clashes := readKeys()
		if len(clashes) > 0 {
			s.tabs.SetCurrentWidget(keysPage)
			qtwidgets.QMessageBoxWarning(dlg, desktop.DisplayName, "These shortcuts are used by more than one action:\n\n"+
				strings.Join(clashes, "\n")+"\n\nChange or clear them, then try again.")
			return false
		}

		dfmt := strings.TrimSpace(fmtInput.Text())
		if dfmt == "" {
			dfmt = config.DefaultDateFormat
			fmtInput.SetText(dfmt)
		}

		w.captureSettings()
		nextCfg := w.cfg
		hiddenChanged := nextCfg.View.ShowHidden != showHidden.IsChecked()
		depthChanged := nextCfg.Search.MaxDepth != searchMaxDepth.Value()
		nextCfg.View.ShowHidden = showHidden.IsChecked()
		nextCfg.View.ShowFolderSizes = showFolderSizes.IsChecked()
		nextCfg.View.SizeFormat = sizeFmt.value()
		nextCfg.View.DateFormat = dfmt
		nextCfg.View.FoldersFirst = foldersFirst.IsChecked()
		nextCfg.Search.MaxDepth = searchMaxDepth.Value()

		managedSet := map[string]bool{"name": true}
		shownSet := map[string]bool{"name": true}
		aligns := make(map[string]string, len(config.AlignedColumns))
		for _, key := range config.AlignedColumns {
			managedSet[key] = true
			row := s.columns[key]
			if row.shown.IsChecked() {
				shownSet[key] = true
			}
			aligns[key] = row.align.value()
		}
		cols := []string{"name"}
		added := map[string]bool{"name": true}
		for _, key := range nextCfg.View.Columns {
			if (!managedSet[key] || shownSet[key]) && !added[key] {
				cols = append(cols, key)
				added[key] = true
			}
		}
		for _, key := range config.AlignedColumns {
			if shownSet[key] && !added[key] {
				cols = append(cols, key)
				added[key] = true
			}
		}
		nextCfg.View.Columns = cols
		nextCfg.View.ColumnAlignments = aligns
		nextViews := slices.Clone(s.savedViews)
		for i := range nextViews {
			if i < len(viewKeys) {
				nextViews[i].Shortcut = viewKeys[i]
			}
		}
		nextCfg.SavedViews = slices.Clone(nextViews)
		nextCfg.CustomActions = slices.Clone(s.customActions)
		nextCfg.Keybindings = bindings

		themeChanged := nextCfg.UI.Theme != themeChoice.value()
		nextCfg.UI.Theme = themeChoice.value()
		nextCfg.UI.ShowToolbar = showToolbar.IsChecked()

		// Persist before mutating live state so a save failure leaves in-memory settings intact.
		if w.cfgPath != "" {
			if err := config.SaveTo(w.cfgPath, nextCfg); err != nil {
				qtwidgets.QMessageBoxWarning(dlg, desktop.DisplayName, "The settings could not be saved:\n"+err.Error())
				return false
			}
		}
		s.savedViews = nextViews
		w.cfgLoadFailed = false
		w.cfg = nextCfg

		if themeChanged {
			w.applyTheme()
		}
		if w.toolbar != nil {
			w.toolbar.SetVisible(w.cfg.UI.ShowToolbar)
		}

		w.applyShortcuts()
		w.rebuildViewsMenu()
		w.forEachPane(func(p *filePane) {
			p.fileTree.ApplyViewPrefs(w.cfg.View)
			if p.searchView != nil {
				p.searchView.ApplyViewPrefs(w.cfg.View)
			}
			if p.searchActive {
				if depthChanged || hiddenChanged {
					p.startRecursiveSearch()
				} else if p == w.activePane {
					w.updateSearchStatus(p)
				}
			} else if p == w.activePane {
				w.updateStatus(p, p.fileTree.Status())
			}
		})
		w.updateFreeSpaceLabel(w.activePane)

		// Re-capture any column width adjustments triggered by ApplyViewPrefs.
		_ = w.SaveSettings()
		return true
	}

	buttons.OnAccepted(func() {
		if s.apply() {
			dlg.Accept()
		}
	})
	buttons.OnRejected(dlg.Reject)
	buttons.Button(qtwidgets.QDialogButtonBoxApply).OnClicked(func(bool) {
		s.apply()
	})

	return s
}

// shortcutsTab builds the Settings dialog's Keyboard Shortcuts page. read
// returns the built-in action shortcuts, the saved view shortcuts (aligned
// with s.savedViews), and any shortcuts used by more than one item.
func (w *MainWindow) shortcutsTab(s *settingsDialog) (page *qtwidgets.QWidget, read func() (map[string]string, []string, []string)) {
	page = qtwidgets.NewQWidget(nil)
	outer := qtwidgets.NewQVBoxLayout(page)
	note := qtwidgets.NewQLabelWithText("Click a shortcut and press the new keys. Clear it to leave the action without one.", nil)
	note.SetWordWrap(true)
	outer.AddWidget(note)

	scroll := qtwidgets.NewQScrollArea(page)
	scroll.SetWidgetResizable(true)
	// Prevent the shortcut list from inflating the dialog height beyond the other tabs.
	scroll.OverrideSizeHint(func(func() qtcore.QSize) qtcore.QSize {
		return qtcore.QSize{Width: 320, Height: 200}
	})
	inner := qtwidgets.NewQWidget(nil)
	innerLay := qtwidgets.NewQVBoxLayout(inner)

	actionsBox, form := settingsSection(innerLay, "Actions")
	s.shortcutEdits = make(map[string]*qtwidgets.QKeySequenceEdit, len(shortcutSpecs))
	edits := make([]*qtwidgets.QKeySequenceEdit, len(shortcutSpecs))
	for i, spec := range shortcutSpecs {
		e := qtwidgets.NewQKeySequenceEdit(actionsBox)
		e.SetObjectName("shortcut_" + spec.id)
		e.SetClearButtonEnabled(true)
		ks := keySequence(w.cfg.Keybindings[spec.id])
		e.SetKeySequence(ks)
		ks.Delete()
		// One key combination per action: anything typed after the
		// first is dropped.
		e.SetMaximumSequenceLength(1)
		edits[i] = e
		s.shortcutEdits[spec.id] = e
		form.AddRowText(spec.label+":", e)
	}

	viewsBox, viewsForm := settingsSection(innerLay, "Views")
	viewsBox.SetObjectName("settingsViewShortcutsGroup")
	innerLay.AddStretch()

	var viewEdits []*qtwidgets.QKeySequenceEdit
	s.syncViewShortcuts = func() {
		edited := make(map[string]string, len(s.viewShortcutEdits))
		for name, e := range s.viewShortcutEdits {
			if e.Alive() {
				ks := e.KeySequence()
				edited[name] = ks.ToString()
				ks.Delete()
			}
		}
		for i := range s.savedViews {
			if seq, ok := edited[s.savedViews[i].Name]; ok {
				s.savedViews[i].Shortcut = seq
			}
		}

		for viewsForm.RowCount() > 0 {
			viewsForm.RemoveRow(0)
		}
		viewEdits = viewEdits[:0]
		s.viewShortcutEdits = make(map[string]*qtwidgets.QKeySequenceEdit, len(s.savedViews))

		if len(s.savedViews) == 0 {
			empty := qtwidgets.NewQLabelWithText("No saved views.", viewsBox)
			empty.SetObjectName("settingsViewShortcutsEmpty")
			empty.SetEnabled(false)
			viewsForm.AddRowWidget(empty)
			return
		}

		for i, v := range s.savedViews {
			e := qtwidgets.NewQKeySequenceEdit(viewsBox)
			e.SetObjectName(fmt.Sprintf("shortcut_view_%d", i))
			e.SetClearButtonEnabled(true)
			ks := keySequence(v.Shortcut)
			e.SetKeySequence(ks)
			ks.Delete()
			e.SetMaximumSequenceLength(1)
			viewEdits = append(viewEdits, e)
			s.viewShortcutEdits[v.Name] = e
			label := strings.ReplaceAll(v.Name, "&", "&&") + ":"
			viewsForm.AddRowText(label, e)
		}
	}
	s.syncViewShortcuts()

	scroll.SetWidget(inner)
	outer.AddWidgetFull(scroll, 1, 0)

	defaults := qtwidgets.NewQPushButtonWithText("Restore Defaults", nil)
	defaults.SetObjectName("settingsShortcutsRestoreDefaults")
	defaults.OnClicked(func(bool) {
		for i, spec := range shortcutSpecs {
			ks := keySequence(config.DefaultKeybindings[spec.id])
			edits[i].SetKeySequence(ks)
			ks.Delete()
		}
		for _, e := range viewEdits {
			e.Clear()
		}
	})
	s.restoreShortcuts = defaults
	row := qtwidgets.NewQHBoxLayout(nil)
	row.AddStretch()
	row.AddWidget(defaults)
	outer.AddLayout(row)

	read = func() (map[string]string, []string, []string) {
		out := make(map[string]string, len(shortcutSpecs))
		all := make(map[string]string, len(shortcutSpecs)+len(viewEdits))
		for i, spec := range shortcutSpecs {
			ks := edits[i].KeySequence()
			seq := ks.ToString()
			ks.Delete()
			out[spec.id] = seq
			all[spec.id] = seq
		}
		viewKeys := make([]string, len(viewEdits))
		viewLabels := make(map[string]string, len(viewEdits))
		for i, e := range viewEdits {
			ks := e.KeySequence()
			seq := ks.ToString()
			ks.Delete()
			viewKeys[i] = seq
			id := fmt.Sprintf("view:%d", i)
			all[id] = seq
			if i < len(s.savedViews) {
				viewLabels[id] = "View: " + s.savedViews[i].Name
			}
		}
		var clashes []string
		for _, c := range config.Clashes(all) {
			clashes = append(clashes, labelClash(c, viewLabels))
		}
		return out, viewKeys, clashes
	}
	return page, read
}

// labelClash describes a clash with the actions' labels: "Ctrl+C: Copy, Cut".
func labelClash(clash config.Clash, extraLabels map[string]string) string {
	labels := make([]string, 0, len(clash.Actions))
	for _, id := range clash.Actions {
		label := id
		if extra, ok := extraLabels[id]; ok {
			label = extra
		} else if i := slices.IndexFunc(shortcutSpecs, func(s shortcutSpec) bool { return s.id == id }); i >= 0 {
			label = shortcutSpecs[i].label
		}
		labels = append(labels, label)
	}
	return clash.Key + ": " + strings.Join(labels, ", ")
}

func (w *MainWindow) showSettings() {
	s := w.newSettingsDialog()
	s.dlg.Exec()
	if s.dlg.Alive() {
		s.dlg.DeleteLater()
	}
	w.focusActiveView()
}
