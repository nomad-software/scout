package app

import (
	"strings"
	"time"

	"github.com/nomad-software/fml/internal/config"
	"github.com/nomad-software/qute/qtwidgets"
)

const (
	minDialogWidth  = 380
	minDialogHeight = 260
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

type settingsDialog struct {
	dlg              *qtwidgets.QDialog
	tabs             *qtwidgets.QTabWidget
	showHidden       *qtwidgets.QCheckBox
	showFolderSizes  *qtwidgets.QCheckBox
	sizeFormat       *qtwidgets.QComboBox
	dateFormatPreset *qtwidgets.QComboBox
	dateFormatInput  *qtwidgets.QLineEdit
	datePreview      *qtwidgets.QLabel
	apply            func() bool
}

func (w *MainWindow) newSettingsDialog() *settingsDialog {
	w.captureSettings()
	cfg := w.cfg

	s := &settingsDialog{}
	dlg := qtwidgets.NewQDialog(w.win)
	s.dlg = dlg
	dlg.SetObjectName("fmlSettingsDialog")
	dlg.SetWindowTitle("Settings")
	if cfg.Window.SettingsWidth >= minDialogWidth && cfg.Window.SettingsHeight >= minDialogHeight {
		dlg.Resize(cfg.Window.SettingsWidth, cfg.Window.SettingsHeight)
	} else {
		dlg.Resize(520, 390)
	}

	root := qtwidgets.NewQVBoxLayout(dlg)
	s.tabs = qtwidgets.NewQTabWidget(dlg)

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

	sortCol := newChoice(
		[]string{"Name", "Size", "Modified", "Type"},
		[]string{"name", "size", "modified", "type"},
		cfg.View.SortColumn,
	)
	sortCol.box.SetObjectName("settingsSortColumn")
	vf.AddRowText("Sort by:", sortCol.box)

	sortOrder := newChoice(
		[]string{"Ascending", "Descending"},
		[]string{"asc", "desc"},
		cfg.View.SortOrder,
	)
	sortOrder.box.SetObjectName("settingsSortOrder")
	vf.AddRowText("Order:", sortOrder.box)

	// ---- Date & Time section
	_, df := settingsSection(gl, "Date & Time")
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
	s.dateFormatPreset = presetBox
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
	s.datePreview = preview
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
		preview.SetText(config.FormatTime(previewSample, strings.TrimSpace(text)))
		if syncingDate {
			return
		}
		syncingDate = true
		found := customIdx
		for i, opt := range config.DateFormatOptions {
			if opt.Format == text {
				found = i
				break
			}
		}
		presetBox.SetCurrentIndex(found)
		syncingDate = false
	})

	gl.AddStretch()

	s.tabs.AddTab(general, "General")
	root.AddWidget(s.tabs)

	buttons := qtwidgets.NewQDialogButtonBoxWithStandardButton(
		qtwidgets.QDialogButtonBoxOk|qtwidgets.QDialogButtonBoxCancel|qtwidgets.QDialogButtonBoxApply,
		nil,
	)
	root.AddWidget(buttons)

	s.apply = func() bool {
		dfmt := strings.TrimSpace(fmtInput.Text())
		if dfmt == "" {
			dfmt = config.DefaultDateFormat
		}
		w.cfg.View.ShowHidden = showHidden.IsChecked()
		w.cfg.View.ShowFolderSizes = showFolderSizes.IsChecked()
		w.cfg.View.SizeFormat = sizeFmt.value()
		w.cfg.View.DateFormat = dfmt
		w.cfg.View.FoldersFirst = foldersFirst.IsChecked()
		w.cfg.View.SortColumn = sortCol.value()
		w.cfg.View.SortOrder = sortOrder.value()

		w.fileTree.ApplyViewPrefs(w.cfg.View)
		w.updateStatus(w.fileTree.Status())
		w.updateFreeSpaceLabel()

		if err := w.SaveSettings(); err != nil {
			qtwidgets.QMessageBoxWarning(dlg, "Files", "The settings could not be saved:\n"+err.Error())
			return false
		}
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

func (w *MainWindow) showSettings() {
	s := w.newSettingsDialog()
	s.dlg.Exec()
	if s.dlg.Alive() {
		width, height := s.dlg.Width(), s.dlg.Height()
		if width >= minDialogWidth && height >= minDialogHeight {
			w.cfg.Window.SettingsWidth = width
			w.cfg.Window.SettingsHeight = height
			_ = w.SaveSettings()
		}
		s.dlg.DeleteLater()
	}
	if w.fileTree != nil && w.fileTree.Widget().Alive() {
		w.fileTree.Widget().SetFocus()
	}
}

// Settings returns a copy of the current settings snapshot (used by tests).
func (w *MainWindow) Settings() config.Settings {
	w.captureSettings()
	return w.cfg
}
