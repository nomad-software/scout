package app

import (
	"fmt"
	"strings"

	"github.com/nomad-software/scout/internal/ops"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
)

type batchRenameDialog struct {
	dlg           *qtwidgets.QDialog
	searchEdit    *qtwidgets.QLineEdit
	replaceEdit   *qtwidgets.QLineEdit
	regexCheck    *qtwidgets.QCheckBox
	caseCheck     *qtwidgets.QCheckBox
	allCheck      *qtwidgets.QCheckBox
	statusLabel   *qtwidgets.QLabel
	previewTable  *qtwidgets.QTableWidget
	renameBtn     *qtwidgets.QPushButton
	items         []ops.BatchRenameItem
	newNameItems  []*qtwidgets.QTableWidgetItem
	plan          ops.BatchRenamePlan
	normalFont    *qtgui.QFont
	boldFont      *qtgui.QFont
	normalBrush   *qtgui.QBrush
	mutedBrush    *qtgui.QBrush
	errorBrush    *qtgui.QBrush
	errorStyleCSS string
}

func batchItemsFromKFileItems(items []*kiocore.KFileItem) []ops.BatchRenameItem {
	out := make([]ops.BatchRenameItem, 0, len(items))
	for _, it := range items {
		if it == nil || it.IsNull() {
			continue
		}
		u := it.Url()
		name := it.Name()
		if u == "" || name == "" {
			continue
		}
		out = append(out, ops.BatchRenameItem{
			URL:       u,
			ParentURL: kiocore.UpUrl(u),
			Name:      name,
			IsDir:     it.IsDir(),
		})
	}
	return out
}

func (w *MainWindow) newBatchRenameDialog(kitems []*kiocore.KFileItem) *batchRenameDialog {
	items := batchItemsFromKFileItems(kitems)

	dlg := qtwidgets.NewQDialog(w.win)
	dlg.SetObjectName("batchRenameDialog")
	dlg.SetWindowTitle("Batch Rename")
	dlg.SetMinimumSize(480, 340)
	dlg.Resize(640, 440)

	pal := dlg.Palette()
	baseCol := pal.Color(qtgui.QPaletteBase)
	textCol := pal.Color(qtgui.QPaletteText)
	mutedCol := pal.Color(qtgui.QPalettePlaceholderText)
	pal.Delete()

	isDark := (299*int(baseCol.R)+587*int(baseCol.G)+114*int(baseCol.B))/1000 < 128
	errCol := qtgui.RGB(200, 40, 40)
	errHex := "#c82828"
	if isDark {
		errCol = qtgui.RGB(240, 108, 108)
		errHex = "#f06c6c"
	}

	normalFont := dlg.Font()
	boldFont := dlg.Font()
	boldFont.SetBold(true)

	d := &batchRenameDialog{
		dlg:           dlg,
		items:         items,
		normalFont:    normalFont,
		boldFont:      boldFont,
		normalBrush:   qtgui.NewQBrushWithColor(textCol),
		mutedBrush:    qtgui.NewQBrushWithColor(mutedCol),
		errorBrush:    qtgui.NewQBrushWithColor(errCol),
		errorStyleCSS: "color: " + errHex + ";",
	}

	root := qtwidgets.NewQVBoxLayout(dlg)
	root.SetContentsMargins(qtcore.QMargins{Left: 14, Top: 14, Right: 14, Bottom: 14})
	root.SetSpacing(10)

	form := qtwidgets.NewQFormLayout(nil)
	form.SetFieldGrowthPolicy(qtwidgets.QFormLayoutAllNonFixedFieldsGrow)

	d.searchEdit = qtwidgets.NewQLineEdit(dlg)
	d.searchEdit.SetObjectName("batchRenameSearch")
	d.searchEdit.SetClearButtonEnabled(true)
	form.AddRowText("Search:", d.searchEdit)

	d.replaceEdit = qtwidgets.NewQLineEdit(dlg)
	d.replaceEdit.SetObjectName("batchRenameReplace")
	d.replaceEdit.SetClearButtonEnabled(true)
	form.AddRowText("Replace:", d.replaceEdit)

	optsRow := qtwidgets.NewQHBoxLayout(nil)
	optsRow.SetSpacing(14)
	d.regexCheck = checkBox("Regular expression", true)
	d.regexCheck.SetObjectName("batchRenameRegex")
	d.caseCheck = checkBox("Match case", true)
	d.caseCheck.SetObjectName("batchRenameCase")
	d.allCheck = checkBox("Replace all", true)
	d.allCheck.SetObjectName("batchRenameAll")
	optsRow.AddWidget(d.regexCheck)
	optsRow.AddWidget(d.caseCheck)
	optsRow.AddWidget(d.allCheck)
	optsRow.AddStretch()
	form.AddRowTextLayout("", optsRow)

	root.AddLayout(form)

	d.statusLabel = qtwidgets.NewQLabel(dlg)
	d.statusLabel.SetObjectName("batchRenameStatus")
	d.statusLabel.SetWordWrap(true)
	root.AddWidget(d.statusLabel)

	table := qtwidgets.NewQTableWidgetWithRows(len(items), 2, dlg)
	table.SetObjectName("batchRenamePreview")
	table.SetHorizontalHeaderLabels([]string{"Current Name", "New Name"})
	table.VerticalHeader().SetVisible(false)
	table.SetSelectionMode(qtwidgets.QAbstractItemViewNoSelection)
	table.SetEditTriggers(qtwidgets.QAbstractItemViewNoEditTriggers)
	table.SetFocusPolicy(qtcore.NoFocus)
	table.SetAlternatingRowColors(false)
	hdr := table.HorizontalHeader()
	hdr.SetSectionResizeMode(0, qtwidgets.QHeaderViewStretch)
	hdr.SetSectionResizeMode(1, qtwidgets.QHeaderViewStretch)

	suppressTooltips(table, table, table.Viewport(), hdr, hdr.Viewport())

	d.previewTable = table
	d.newNameItems = make([]*qtwidgets.QTableWidgetItem, len(items))
	for i, it := range items {
		cur := qtwidgets.NewQTableWidgetItemWithText(it.Name)
		cur.SetFlags(qtcore.ItemIsEnabled)
		table.SetItem(i, 0, cur)

		nxt := qtwidgets.NewQTableWidgetItemWithText(it.Name)
		nxt.SetFlags(qtcore.ItemIsEnabled)
		table.SetItem(i, 1, nxt)
		d.newNameItems[i] = nxt
	}
	root.AddWidgetFull(table, 1, 0)

	buttons := qtwidgets.NewQDialogButtonBoxWithStandardButton(
		qtwidgets.QDialogButtonBoxOk|qtwidgets.QDialogButtonBoxCancel,
		dlg,
	)
	d.renameBtn = buttons.Button(qtwidgets.QDialogButtonBoxOk)
	d.renameBtn.SetObjectName("batchRenameConfirm")
	d.renameBtn.SetText("Rename")
	buttons.OnAccepted(func() {
		if d.canApply() {
			dlg.Accept()
		}
	})
	buttons.OnRejected(dlg.Reject)
	root.AddWidget(buttons)

	updatePlaceholders := func() {
		if d.regexCheck.IsChecked() {
			d.searchEdit.SetPlaceholderText(`Regex pattern (e.g. ^IMG_(\d+)\.jpg$)`)
			d.replaceEdit.SetPlaceholderText(`Replacement (use $1, $2 for capture groups)`)
		} else {
			d.searchEdit.SetPlaceholderText("Text to search for")
			d.replaceEdit.SetPlaceholderText("Replacement text")
		}
	}
	updatePlaceholders()

	d.searchEdit.OnTextChanged(func(string) { d.refreshPreview() })
	d.replaceEdit.OnTextChanged(func(string) { d.refreshPreview() })
	d.regexCheck.OnToggled(func(bool) {
		updatePlaceholders()
		d.refreshPreview()
	})
	d.caseCheck.OnToggled(func(bool) { d.refreshPreview() })
	d.allCheck.OnToggled(func(bool) { d.refreshPreview() })

	d.refreshPreview()
	d.searchEdit.SetFocus()
	return d
}

func (d *batchRenameDialog) canApply() bool {
	return d.plan.PatternError == "" && d.plan.ErrorCount == 0 && d.plan.ChangedCount > 0
}

func (d *batchRenameDialog) refreshPreview() {
	opts := ops.BatchRenameOptions{
		Search:        d.searchEdit.Text(),
		Replace:       d.replaceEdit.Text(),
		UseRegex:      d.regexCheck.IsChecked(),
		CaseSensitive: d.caseCheck.IsChecked(),
		ReplaceAll:    d.allCheck.IsChecked(),
	}
	d.plan = ops.PlanBatchRename(d.items, opts)

	for i, entry := range d.plan.Entries {
		cell := d.newNameItems[i]
		switch {
		case entry.Error != "":
			label := entry.NewName
			if strings.TrimSpace(label) == "" {
				label = "(" + entry.Error + ")"
			} else {
				label = fmt.Sprintf("%s (%s)", entry.NewName, entry.Error)
			}
			cell.SetText(label)
			cell.SetFont(d.boldFont)
			cell.SetForeground(d.errorBrush)
		case entry.Changed:
			cell.SetText(entry.NewName)
			cell.SetFont(d.boldFont)
			cell.SetForeground(d.normalBrush)
		default:
			cell.SetText(entry.NewName)
			cell.SetFont(d.normalFont)
			cell.SetForeground(d.mutedBrush)
		}
	}

	switch {
	case d.plan.PatternError != "":
		d.statusLabel.SetStyleSheet(d.errorStyleCSS)
		d.statusLabel.SetText("Invalid regular expression: " + d.plan.PatternError)
	case d.plan.ErrorCount > 0:
		d.statusLabel.SetStyleSheet(d.errorStyleCSS)
		hasConflict := false
		for _, entry := range d.plan.Entries {
			if entry.Error == "Duplicate name" || entry.Error == "Already exists" {
				hasConflict = true
				break
			}
		}
		if hasConflict {
			if d.plan.ErrorCount == 1 {
				d.statusLabel.SetText("1 conflict — resolve before renaming.")
			} else {
				d.statusLabel.SetText(fmt.Sprintf("%d conflicts — resolve before renaming.", d.plan.ErrorCount))
			}
		} else {
			if d.plan.ErrorCount == 1 {
				d.statusLabel.SetText("1 invalid name — resolve before renaming.")
			} else {
				d.statusLabel.SetText(fmt.Sprintf("%d invalid names — resolve before renaming.", d.plan.ErrorCount))
			}
		}
	case opts.Search == "":
		d.statusLabel.SetStyleSheet("")
		d.statusLabel.SetText(fmt.Sprintf("Enter a search pattern to preview changes across %d items.", len(d.items)))
	case d.plan.ChangedCount == 0:
		d.statusLabel.SetStyleSheet("")
		d.statusLabel.SetText("No matching items.")
	default:
		d.statusLabel.SetStyleSheet("")
		d.statusLabel.SetText(fmt.Sprintf("%d of %d items will be renamed.", d.plan.ChangedCount, len(d.items)))
	}

	d.renameBtn.SetEnabled(d.canApply())
}

func (d *batchRenameDialog) cleanup() {
	if d.normalFont != nil {
		d.normalFont.Delete()
		d.normalFont = nil
	}
	if d.boldFont != nil {
		d.boldFont.Delete()
		d.boldFont = nil
	}
	if d.normalBrush != nil {
		d.normalBrush.Delete()
		d.normalBrush = nil
	}
	if d.mutedBrush != nil {
		d.mutedBrush.Delete()
		d.mutedBrush = nil
	}
	if d.errorBrush != nil {
		d.errorBrush.Delete()
		d.errorBrush = nil
	}
}

func (w *MainWindow) showBatchRename(items []*kiocore.KFileItem) bool {
	if len(batchItemsFromKFileItems(items)) < 2 {
		return false
	}
	d := w.newBatchRenameDialog(items)
	defer func() {
		d.cleanup()
		if d.dlg.Alive() {
			d.dlg.DeleteLater()
		}
		w.focusActiveView()
	}()

	if d.dlg.Exec() != int(qtwidgets.QDialogAccepted) || !d.canApply() {
		return false
	}
	plan := d.plan
	ops.BatchRename(plan, w.win.Ptr(), func(_ int, errMsg string) {
		if errMsg != "" {
			w.showError(errMsg)
		}
		if w.searchActive && w.win.Alive() {
			w.startRecursiveSearch()
		}
	})
	return true
}
