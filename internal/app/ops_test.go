package app

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/scout/internal/ops"
	"github.com/nomad-software/scout/internal/search"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
)

func selectRowByName(w *MainWindow, target string) bool {
	tv := w.Tree().Widget()
	model := tv.Model()
	for row := 0; row < model.RowCount(); row++ {
		idx := model.Index(row, 0)
		if name, _ := idx.Data().Value().(string); name == target {
			tv.SelectionModel().SetCurrentIndex(idx, qtcore.QItemSelectionModelClearAndSelect|qtcore.QItemSelectionModelRows)
			return true
		}
	}
	return false
}

func TestCopyCutPasteAndUndo(t *testing.T) {
	root := makeFixtureDir(t)
	betaDir := filepath.Join(root, "beta")
	betaURL := bridge.NormalizeLocationURL(betaDir)
	readmePath := filepath.Join(root, "readme.md")
	copiedPath := filepath.Join(betaDir, "readme.md")
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		mgr := kiowidgets.FileUndoManagerSelf()
		recorded := 0
		undone := 0
		c1 := mgr.OnJobRecordingFinished(func(kiowidgets.FileUndoManagerCommandType) { recorded++ })
		defer c1.Disconnect()
		c2 := mgr.OnUndoJobFinished(func() { undone++ })
		defer c2.Disconnect()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 rows, got %d", w.Tree().RowCount())
			return
		}
		if !selectRowByName(w, "readme.md") {
			t.Errorf("readme.md not found in tree")
			return
		}

		// Copy readme.md and paste into beta/.
		w.CopySelected()
		if !ops.CanPaste() {
			t.Errorf("CanPaste() = false after CopySelected")
			return
		}
		if ops.IsClipboardCut() {
			t.Errorf("IsClipboardCut() = true after CopySelected")
		}
		beforeRec := recorded
		w.PasteInto(betaURL)
		if !waitUntil(func() bool {
			_, err := os.Stat(copiedPath)
			return err == nil && recorded > beforeRec
		}, 5*time.Second) {
			t.Errorf("copied file %s did not appear/record (recorded=%d)", copiedPath, recorded)
			return
		}
		if _, err := os.Stat(readmePath); err != nil {
			t.Errorf("source file missing after copy: %v", err)
		}

		// Undo copy via FileUndoManager.
		if !ops.CanUndo() {
			t.Errorf("CanUndo() = false after Copy+Paste")
			return
		}
		beforeUndo := undone
		if !w.Undo() {
			t.Errorf("Undo() returned false")
			return
		}
		if !waitUntil(func() bool {
			_, err := os.Stat(copiedPath)
			return os.IsNotExist(err) && undone > beforeUndo
		}, 5*time.Second) {
			t.Errorf("copied file %s still exists after Undo (undone=%d)", copiedPath, undone)
			return
		}

		// Cut readme.md and paste into beta/ (move).
		if !selectRowByName(w, "readme.md") {
			t.Errorf("readme.md not selectable for cut")
			return
		}
		w.CutSelected()
		if !ops.IsClipboardCut() {
			t.Errorf("IsClipboardCut() = false after CutSelected")
		}
		beforeRec = recorded
		w.PasteInto(betaURL)
		if !waitUntil(func() bool {
			_, dstErr := os.Stat(copiedPath)
			_, srcErr := os.Stat(readmePath)
			return dstErr == nil && os.IsNotExist(srcErr) && recorded > beforeRec
		}, 5*time.Second) {
			t.Errorf("cut+paste did not move/record readme.md to beta/ (recorded=%d)", recorded)
			return
		}

		// Undo move restores readme.md to root.
		if !ops.CanUndo() {
			t.Errorf("CanUndo() = false after Cut+Paste")
			return
		}
		beforeUndo = undone
		w.Undo()
		if !waitUntil(func() bool {
			_, srcErr := os.Stat(readmePath)
			_, dstErr := os.Stat(copiedPath)
			return srcErr == nil && os.IsNotExist(dstErr) && undone > beforeUndo
		}, 5*time.Second) {
			t.Errorf("Undo after cut+paste did not restore readme.md (undone=%d)", undone)
		}
	})
}

func TestInlineRenameAndUndo(t *testing.T) {
	root := makeFixtureDir(t)
	oldPath := filepath.Join(root, "readme.md")
	newPath := filepath.Join(root, "notes.md")
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 rows, got %d", w.Tree().RowCount())
			return
		}
		if !selectRowByName(w, "readme.md") {
			t.Errorf("readme.md not found")
			return
		}

		if !w.RenameSelected() {
			t.Errorf("RenameSelected() returned false")
			return
		}
		qutetest.Wait(40)

		// Find the active inline QLineEdit inside the tree viewport and verify framing,
		// stem selection, and cleared row highlight during rename.
		var editor *qtwidgets.QLineEdit
		for _, child := range w.Tree().Widget().Viewport().Children() {
			if le := qtwidgets.QLineEditCast(child); le != nil && le.IsVisible() {
				editor = le
				break
			}
		}
		if editor == nil {
			t.Errorf("inline rename QLineEdit not found")
			return
		}
		if !editor.HasFrame() {
			t.Errorf("inline rename editor HasFrame() = false, want true")
		}
		if sel := w.Tree().Widget().SelectionModel(); sel != nil && sel.HasSelection() {
			t.Errorf("row selection should be cleared while inline rename is active")
		}
		if got := editor.SelectedText(); got != "readme" {
			t.Errorf("selected stem = %q, want %q", got, "readme")
		}

		mgr := kiowidgets.FileUndoManagerSelf()
		recorded := 0
		undone := 0
		c1 := mgr.OnJobRecordingFinished(func(kiowidgets.FileUndoManagerCommandType) { recorded++ })
		defer c1.Disconnect()
		c2 := mgr.OnUndoJobFinished(func() { undone++ })
		defer c2.Disconnect()

		beforeRec := recorded
		editor.SetText("notes.md")
		qutetest.Key(editor, qtcore.Key_Return, 0)

		if !waitUntil(func() bool {
			_, newErr := os.Stat(newPath)
			_, oldErr := os.Stat(oldPath)
			return newErr == nil && os.IsNotExist(oldErr) && recorded > beforeRec
		}, 5*time.Second) {
			t.Errorf("inline rename did not rename/record readme.md -> notes.md (recorded=%d)", recorded)
			return
		}
		if sel := w.Tree().Widget().SelectionModel(); sel == nil || len(sel.SelectedRows()) != 1 {
			t.Errorf("row highlight was not restored after inline rename commit")
		}

		// Undo rename restores readme.md.
		if !ops.CanUndo() {
			t.Errorf("CanUndo() = false after Rename")
			return
		}
		beforeUndo := undone
		w.Undo()
		if !waitUntil(func() bool {
			_, oldErr := os.Stat(oldPath)
			_, newErr := os.Stat(newPath)
			return oldErr == nil && os.IsNotExist(newErr) && undone > beforeUndo
		}, 5*time.Second) {
			t.Errorf("Undo after rename did not restore readme.md (undone=%d)", undone)
		}
	})
}

func TestTrashConfirmationAndUndo(t *testing.T) {
	// Point HOME and XDG_DATA_HOME at a temp dir on the same filesystem as root
	// so kio_trash uses an isolated home trash instead of the user's real Trash
	// (and works even when /tmp is a separate tmpfs mount).
	fakeHome := t.TempDir()
	xdgData := filepath.Join(fakeHome, ".local", "share")
	if err := os.MkdirAll(xdgData, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_DATA_HOME", xdgData)

	root := t.TempDir()
	victim := filepath.Join(root, "trashme.txt")
	if err := os.WriteFile(victim, []byte("bye"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		mgr := kiowidgets.FileUndoManagerSelf()
		recorded := 0
		undone := 0
		c1 := mgr.OnJobRecordingFinished(func(kiowidgets.FileUndoManagerCommandType) { recorded++ })
		defer c1.Disconnect()
		c2 := mgr.OnUndoJobFinished(func() { undone++ })
		defer c2.Disconnect()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 1 }, 5*time.Second) {
			t.Errorf("expected 1 row, got %d", w.Tree().RowCount())
			return
		}
		if !selectRowByName(w, "trashme.txt") {
			t.Errorf("trashme.txt not found")
			return
		}

		clickModalButton := func(wantTrash bool) {
			timer := qtcore.NewQTimer(w.win)
			timer.SetSingleShot(true)
			timer.SetInterval(60)
			timer.OnTimeout(func() {
				top := qtwidgets.QApplicationActiveModalWidget()
				if top == nil {
					return
				}
				var visit func(o *qtcore.QObject) bool
				visit = func(o *qtcore.QObject) bool {
					if box := qtwidgets.QDialogButtonBoxCast(o); box != nil {
						if wantTrash {
							for _, std := range []qtwidgets.QDialogButtonBoxStandardButton{
								qtwidgets.QDialogButtonBoxYes,
								qtwidgets.QDialogButtonBoxOk,
							} {
								if btn := box.Button(std); btn != nil {
									qutetest.Click(btn)
									return true
								}
							}
						} else if btn := box.Button(qtwidgets.QDialogButtonBoxCancel); btn != nil {
							qutetest.Click(btn)
							return true
						}
					}
					if btn := qtwidgets.QPushButtonCast(o); btn != nil {
						txt := strings.ReplaceAll(strings.ToLower(btn.Text()), "&", "")
						if wantTrash && (strings.Contains(txt, "trash") || strings.Contains(txt, "wastebin") || strings.Contains(txt, "move") || txt == "yes") {
							qutetest.Click(btn)
							return true
						}
						if !wantTrash && (txt == "cancel" || txt == "no") {
							qutetest.Click(btn)
							return true
						}
					}
					for _, c := range o.Children() {
						if visit(c) {
							return true
						}
					}
					return false
				}
				visit(top.AsQObject())
			})
			timer.Start()
		}

		// Cancel Move to Trash -> file stays intact.
		cancelDone := false
		clickModalButton(false)
		ops.Trash(w.activePane.fileTree.SelectedURLs(), w.win.Ptr(), kiocore.AskUserActionInterfaceForceConfirmation, func(errMsg string) {
			if errMsg != "" {
				t.Errorf("unexpected error on cancelled Trash: %s", errMsg)
			}
			cancelDone = true
		})
		if !waitUntil(func() bool { return cancelDone }, 5*time.Second) {
			t.Errorf("cancelled Trash job did not finish")
			return
		}
		if _, err := os.Stat(victim); err != nil {
			t.Errorf("file removed despite cancelling Trash confirmation: %v", err)
			return
		}

		// Confirm Move to Trash -> file is trashed, then Undo restores it cleanly.
		beforeRec := recorded
		confirmDone := false
		clickModalButton(true)
		ops.Trash(w.activePane.fileTree.SelectedURLs(), w.win.Ptr(), kiocore.AskUserActionInterfaceForceConfirmation, func(errMsg string) {
			if errMsg != "" {
				t.Errorf("unexpected error on confirmed Trash: %s", errMsg)
			}
			confirmDone = true
		})
		if !waitUntil(func() bool {
			_, err := os.Stat(victim)
			return confirmDone && os.IsNotExist(err) && recorded > beforeRec
		}, 5*time.Second) {
			t.Errorf("file %s still exists after confirming Trash (confirmDone=%v, recorded=%d)", victim, confirmDone, recorded)
			return
		}

		beforeUndo := undone
		w.Undo()
		if !waitUntil(func() bool {
			_, err := os.Stat(victim)
			return err == nil && undone > beforeUndo
		}, 5*time.Second) {
			t.Errorf("Undo did not restore trashed file %s (undone=%d)", victim, undone)
			return
		}

		// Also cover MainWindow.TrashSelected (empty selection no-op + trashing selected file).
		w.Tree().Widget().ClearSelection()
		w.TrashSelected()
		if !waitUntil(func() bool { return selectRowByName(w, "trashme.txt") }, 5*time.Second) {
			t.Errorf("restored trashme.txt not listed")
			return
		}
		clickModalButton(true)
		w.TrashSelected()
		if !waitUntil(func() bool {
			_, err := os.Stat(victim)
			return os.IsNotExist(err)
		}, 5*time.Second) {
			t.Errorf("TrashSelected did not move %s to trash", victim)
		}
	})
}

func TestContextMenuAndCustomActions(t *testing.T) {
	root := makeFixtureDir(t)
	outFile := filepath.Join(t.TempDir(), "custom_action_out.txt")
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	shotDir := os.Getenv("SCOUT_TEST_SHOT_DIR")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 rows, got %d", w.Tree().RowCount())
			return
		}

		// Configure custom actions via the Settings dialog Actions tab and persist.
		s := w.newSettingsDialog()
		defer s.dlg.Delete()
		if s.tabs.TabText(3) != "Actions" {
			t.Errorf("tab 3 = %q, want %q", s.tabs.TabText(3), "Actions")
		}
		s.customActions = []config.CustomAction{
			{
				Name:    "Record Selected",
				Command: `printf '%s\n' "$@" > ` + "'" + outFile + "'",
				Target:  config.CustomActionFiles,
			},
			{
				Name:    "Open Terminal Here",
				Command: "konsole --workdir %d",
				Target:  config.CustomActionFolders,
			},
		}
		s.refreshActions(0)
		if s.actionsTable.RowCount() != 2 {
			t.Errorf("actionsTable rows = %d, want 2", s.actionsTable.RowCount())
		}
		if !s.apply() {
			t.Errorf("settings apply() failed")
			return
		}
		if shotDir != "" {
			s.tabs.SetCurrentIndex(3)
			s.dlg.Show()
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(s.dlg, filepath.Join(shotDir, "settings_actions.png"))
			s.dlg.Hide()
		}

		saved, err := config.LoadFrom(cfgPath)
		if err != nil || len(saved.CustomActions) != 2 || saved.CustomActions[0].Name != "Record Selected" {
			t.Errorf("saved custom actions = %+v (err=%v)", saved.CustomActions, err)
		}

		// Build context menu for a selected file (readme.md).
		if !selectRowByName(w, "readme.md") {
			t.Errorf("readme.md not found")
			return
		}
		fileItems := w.activePane.fileTree.SelectedItems()
		menu := w.buildContextMenu(w.activePane, fileItems)
		defer menu.Delete()

		findAction := func(m *qtwidgets.QMenu, label string) *qtgui.QAction {
			for _, a := range m.Actions() {
				clean := strings.ReplaceAll(a.Text(), "&", "")
				if clean == label {
					return a
				}
			}
			return nil
		}

		for _, want := range []string{"Open With", "Cut", "Copy", "Rename", "Move to Trash", "Record Selected", "Properties"} {
			if findAction(menu, want) == nil {
				t.Errorf("file context menu missing action %q", want)
			}
		}
		if findAction(menu, "Delete Permanently") != nil {
			t.Errorf("file context menu unexpectedly contains Delete Permanently")
		}
		// Top-level "Open" and "Open with <App>" must NOT appear; only the "Open With" submenu.
		if findAction(menu, "Open") != nil {
			t.Errorf("file context menu unexpectedly contains top-level Open action")
		}
		for _, a := range menu.Actions() {
			clean := strings.ReplaceAll(a.Text(), "&", "")
			if strings.HasPrefix(clean, "Open with ") {
				t.Errorf("file context menu unexpectedly contains top-level %q", clean)
			}
		}
		// Verify Open With has a submenu containing applications/Other Application.
		var openWithSub *qtwidgets.QMenu
		for _, child := range menu.Children() {
			if sub := qtwidgets.QMenuCast(child); sub != nil {
				openWithSub = sub
				break
			}
		}
		if openWithSub == nil || len(openWithSub.Actions()) == 0 {
			t.Errorf("Open With submenu missing or empty")
		}
		// KDE service menus and file item action plugins must NOT appear.
		for _, unwanted := range []string{"Compress", "Extract", "Share", "Assign Tags", "Activities", "Hide"} {
			if findAction(menu, unwanted) != nil {
				t.Errorf("file context menu unexpectedly contains KDE plugin/service action %q", unwanted)
			}
		}
		// Folder-only action must NOT appear for a file selection.
		if findAction(menu, "Open Terminal Here") != nil {
			t.Errorf("folder-only action unexpectedly shown for file selection")
		}

		// Trigger custom action and verify it received readme.md as argument.
		customAct := findAction(menu, "Record Selected")
		if customAct != nil {
			customAct.Trigger()
			if !waitUntil(func() bool {
				data, err := os.ReadFile(outFile)
				return err == nil && strings.TrimSpace(string(data)) == filepath.Join(root, "readme.md")
			}, 5*time.Second) {
				data, _ := os.ReadFile(outFile)
				t.Errorf("custom action output = %q, want %q", strings.TrimSpace(string(data)), filepath.Join(root, "readme.md"))
			}
		}

		// Build empty-space context menu and verify folder custom action + New Folder + Undo + Properties.
		emptyMenu := w.buildContextMenu(w.activePane, nil)
		defer emptyMenu.Delete()
		for _, want := range []string{"New Folder…", "New Empty File…", "Open Terminal Here", "Properties"} {
			if findAction(emptyMenu, want) == nil {
				t.Errorf("empty-space context menu missing action %q", want)
			}
		}
		if findAction(emptyMenu, "Record Selected") != nil {
			t.Errorf("file-only action unexpectedly shown for empty space")
		}
	})
}

func TestDefaultCompressCustomAction(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 rows, got %d", w.Tree().RowCount())
			return
		}

		findAction := func(m *qtwidgets.QMenu, label string) *qtgui.QAction {
			for _, a := range m.Actions() {
				if strings.ReplaceAll(a.Text(), "&", "") == label {
					return a
				}
			}
			return nil
		}

		// File selection menu contains Compress to ZIP.
		if !selectRowByName(w, "readme.md") {
			t.Errorf("readme.md not found")
			return
		}
		fileMenu := w.buildContextMenu(w.activePane, w.activePane.fileTree.SelectedItems())
		defer fileMenu.Delete()
		fileCompress := findAction(fileMenu, "Compress to ZIP")
		if fileCompress == nil {
			t.Errorf("file context menu missing default Compress to ZIP action")
			return
		}

		// Folder selection menu contains Compress to ZIP.
		if !selectRowByName(w, "beta") {
			t.Errorf("beta folder not found")
			return
		}
		dirMenu := w.buildContextMenu(w.activePane, w.activePane.fileTree.SelectedItems())
		defer dirMenu.Delete()
		// Verify submenu arrow has comfortable horizontal breathing room past the label.
		var folderOpenSub *qtwidgets.QMenu
		for _, child := range dirMenu.Children() {
			if sub := qtwidgets.QMenuCast(child); sub != nil {
				folderOpenSub = sub
				break
			}
		}
		if folderOpenSub != nil {
			fm := dirMenu.FontMetrics()
			labelW := fm.HorizontalAdvance(strings.ReplaceAll(folderOpenSub.Title(), "&", ""))
			minW := dirMenu.MinimumWidth()
			hintW := dirMenu.SizeHint().Width
			effectiveW := max(minW, hintW)
			if effectiveW < labelW+60 {
				t.Errorf("folder context menu too narrow for submenu arrow: width=%d, label=%q (%dpx)", effectiveW, folderOpenSub.Title(), labelW)
			}
			fm.Delete()
		}
		dirCompress := findAction(dirMenu, "Compress to ZIP")
		if dirCompress == nil {
			t.Errorf("folder context menu missing default Compress to ZIP action")
			return
		}

		if _, err := exec.LookPath("ark"); err != nil {
			return
		}

		// Trigger Compress to ZIP on readme.md and beta/ and verify valid .zip archives.
		fileCompress.Trigger()
		fileZip := filepath.Join(root, "readme.zip")
		if !waitUntil(func() bool {
			r, err := zip.OpenReader(fileZip)
			if err != nil {
				return false
			}
			defer r.Close()
			for _, f := range r.File {
				if f.Name == "readme.md" {
					return true
				}
			}
			return false
		}, 10*time.Second) {
			t.Errorf("Compress to ZIP did not produce valid archive %s containing readme.md", fileZip)
		}

		dirCompress.Trigger()
		dirZip := filepath.Join(root, "beta.zip")
		if !waitUntil(func() bool {
			r, err := zip.OpenReader(dirZip)
			if err != nil {
				return false
			}
			defer r.Close()
			for _, f := range r.File {
				if strings.HasPrefix(f.Name, "beta/") {
					return true
				}
			}
			return false
		}, 10*time.Second) {
			t.Errorf("Compress to ZIP did not produce valid archive %s containing beta/", dirZip)
		}
	})
}

func TestBatchRenameF2AndLivePreview(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "IMG_003"), 0o755))
	must(os.WriteFile(filepath.Join(root, "IMG_001.txt"), []byte("one"), 0o644))
	must(os.WriteFile(filepath.Join(root, "IMG_002.txt"), []byte("two"), 0o644))
	must(os.WriteFile(filepath.Join(root, "notes.md"), []byte("notes"), 0o644))
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()
		w.QMainWindow().ActivateWindow()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 4 }, 5*time.Second) {
			t.Errorf("expected 4 rows, got %d", w.Tree().RowCount())
			return
		}

		tv := w.Tree().Widget()
		model := tv.Model()
		sel := tv.SelectionModel()
		for row := 0; row < model.RowCount(); row++ {
			sel.Select(model.Index(row, 0), qtcore.QItemSelectionModelSelect|qtcore.QItemSelectionModelRows)
		}
		qutetest.Wait(20)

		selected := w.activePane.fileTree.SelectedItems()
		if len(selected) != 4 {
			t.Fatalf("selected count = %d, want 4", len(selected))
		}

		// Context menu should offer enabled "Batch Rename…" when multiple items are selected.
		menu := w.buildContextMenu(w.activePane, selected)
		foundBatch := false
		for _, a := range menu.Actions() {
			if strings.ReplaceAll(a.Text(), "&", "") == "Batch Rename…" && a.IsEnabled() {
				foundBatch = true
				break
			}
		}
		menu.Delete()
		if !foundBatch {
			t.Errorf("multi-select context menu missing enabled 'Batch Rename…' action")
		}

		// Inspect live preview, validation, and capture groups directly in the dialog.
		d := w.newBatchRenameDialog(selected)
		if d.renameBtn.IsEnabled() {
			t.Errorf("Rename button should be disabled when search is empty")
		}

		d.searchEdit.SetText("[unclosed")
		if d.renameBtn.IsEnabled() || !strings.Contains(d.statusLabel.Text(), "Invalid regular expression") {
			t.Errorf("invalid regex should disable Rename and report error (enabled=%v status=%q)", d.renameBtn.IsEnabled(), d.statusLabel.Text())
		}

		d.searchEdit.SetText(`^IMG_.*`)
		d.replaceEdit.SetText("same")
		if d.renameBtn.IsEnabled() || !strings.Contains(d.statusLabel.Text(), "conflict") {
			t.Errorf("duplicate target should disable Rename and report conflict (enabled=%v status=%q)", d.renameBtn.IsEnabled(), d.statusLabel.Text())
		}

		d.searchEdit.SetText(`^IMG_(\d+)(\.txt)?$`)
		d.replaceEdit.SetText(`photo_$1$2`)
		if !d.renameBtn.IsEnabled() {
			t.Errorf("Rename button should be enabled for valid regex with capture groups (status=%q)", d.statusLabel.Text())
		}
		gotPreview := map[string]string{}
		for r := 0; r < d.previewTable.RowCount(); r++ {
			gotPreview[d.previewTable.Item(r, 0).Text()] = d.previewTable.Item(r, 1).Text()
		}
		wantPreview := map[string]string{
			"IMG_001.txt": "photo_001.txt",
			"IMG_002.txt": "photo_002.txt",
			"IMG_003":     "photo_003",
			"notes.md":    "notes.md",
		}
		for k, want := range wantPreview {
			if gotPreview[k] != want {
				t.Errorf("preview[%q] = %q, want %q", k, gotPreview[k], want)
			}
		}
		if shot := os.Getenv("SCOUT_BATCH_RENAME_SHOT"); shot != "" {
			d.dlg.Show()
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(d.dlg, shot)
			d.dlg.Hide()
		}
		d.cleanup()
		d.dlg.Delete()

		// Pressing F2 with multiple items selected opens the modal Batch Rename dialog and executes the renames.
		var findChild func(obj *qtcore.QObject, name string) *qtcore.QObject
		findChild = func(obj *qtcore.QObject, name string) *qtcore.QObject {
			if obj.ObjectName() == name {
				return obj
			}
			for _, ch := range obj.Children() {
				if found := findChild(ch, name); found != nil {
					return found
				}
			}
			return nil
		}

		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			if m.ObjectName() != "batchRenameDialog" {
				t.Errorf("modal objectName = %q, want batchRenameDialog", m.ObjectName())
				return
			}
			searchEd := qtwidgets.QLineEditCast(findChild(m.AsQObject(), "batchRenameSearch"))
			replaceEd := qtwidgets.QLineEditCast(findChild(m.AsQObject(), "batchRenameReplace"))
			confirmBtn := qtwidgets.QPushButtonCast(findChild(m.AsQObject(), "batchRenameConfirm"))
			if searchEd == nil || replaceEd == nil || confirmBtn == nil {
				t.Errorf("missing batch rename dialog controls")
				return
			}
			searchEd.SetText(`^IMG_(\d+)(\.txt)?$`)
			replaceEd.SetText(`photo_$1$2`)
			qutetest.Click(confirmBtn)
		})

		w.QMainWindow().ActivateWindow()
		tv.SetFocus()
		qutetest.Wait(20)
		qutetest.Key(tv, qtcore.Key_F2, 0)

		if !waitUntil(func() bool {
			for _, name := range []string{"photo_001.txt", "photo_002.txt", "photo_003", "notes.md"} {
				if _, err := os.Stat(filepath.Join(root, name)); err != nil {
					return false
				}
			}
			for _, old := range []string{"IMG_001.txt", "IMG_002.txt", "IMG_003"} {
				if _, err := os.Stat(filepath.Join(root, old)); !os.IsNotExist(err) {
					return false
				}
			}
			return true
		}, 5*time.Second) {
			entries, _ := os.ReadDir(root)
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Errorf("batch rename via F2 did not rename expected files; directory now has %v", names)
		}
	})
}

func TestBatchRenameSwapCycleOnDisk(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.txt")
	bPath := filepath.Join(root, "b.txt")
	if err := os.WriteFile(aPath, []byte("from-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte("from-b"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()

		plan := ops.BatchRenamePlan{
			Entries: []ops.BatchRenamePreview{
				{Item: ops.BatchRenameItem{URL: rootURL + "/a.txt", ParentURL: rootURL, Name: "a.txt"}, NewName: "b.txt", Changed: true},
				{Item: ops.BatchRenameItem{URL: rootURL + "/b.txt", ParentURL: rootURL, Name: "b.txt"}, NewName: "a.txt", Changed: true},
			},
			ChangedCount: 2,
		}
		done := false
		var gotRenamed int
		var gotErr string
		ops.BatchRename(plan, nil, func(renamed int, errMsg string) {
			gotRenamed = renamed
			gotErr = errMsg
			done = true
		})
		if !waitUntil(func() bool { return done }, 5*time.Second) {
			t.Fatalf("BatchRename swap cycle timed out")
		}
		if gotErr != "" || gotRenamed != 2 {
			t.Fatalf("BatchRename swap cycle: renamed=%d err=%q", gotRenamed, gotErr)
		}
		aData, err1 := os.ReadFile(aPath)
		bData, err2 := os.ReadFile(bPath)
		if err1 != nil || err2 != nil || string(aData) != "from-b" || string(bData) != "from-a" {
			t.Errorf("swapped contents: a=%q (%v) b=%q (%v)", string(aData), err1, string(bData), err2)
		}
	})
}

func TestOpenExecutable(t *testing.T) {
	// Isolate KDE config so the test is independent of the user's kiorc
	// "BehaviourOnLaunch" setting and never modifies it.
	fakeHome := t.TempDir()
	xdgCfg := filepath.Join(fakeHome, ".config")
	if err := os.MkdirAll(xdgCfg, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", xdgCfg)

	root := t.TempDir()
	marker := filepath.Join(root, "ran.txt")
	scriptPath := filepath.Join(root, "runme.sh")
	script := "#!/bin/sh\necho launched > '" + marker + "'\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 1 }, 5*time.Second) {
			t.Fatalf("expected 1 row, got %d", w.Tree().RowCount())
		}

		// When KDE's ExecutableFileOpenDialog appears, click its Launch/Execute button.
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			var labels []string
			var visit func(o *qtcore.QObject) bool
			visit = func(o *qtcore.QObject) bool {
				if btn := qtwidgets.QPushButtonCast(o); btn != nil {
					txt := strings.ReplaceAll(strings.ToLower(btn.Text()), "&", "")
					labels = append(labels, btn.Text())
					if strings.Contains(txt, "launch") || strings.Contains(txt, "execute") || strings.Contains(txt, "continue") {
						qutetest.Click(btn)
						return true
					}
				}
				for _, c := range o.Children() {
					if visit(c) {
						return true
					}
				}
				return false
			}
			if !visit(m.AsQObject()) {
				t.Errorf("Launch button not found in modal dialog %q (buttons=%v)", m.WindowTitle(), labels)
			}
		})

		var openErr string
		ops.OpenURL(bridge.NormalizeLocationURL(scriptPath), w.win.Ptr(), func(errMsg string) {
			openErr = errMsg
		})

		if !waitUntil(func() bool {
			data, err := os.ReadFile(marker)
			return err == nil && strings.TrimSpace(string(data)) == "launched"
		}, 5*time.Second) {
			t.Errorf("executable did not launch (openErr=%q)", openErr)
		}
		if openErr != "" {
			t.Errorf("unexpected error launching executable: %q", openErr)
		}
	})
}

func TestSearchContextMenuPasteTargetAndUndoRefresh(t *testing.T) {
	root := t.TempDir()
	subDir := filepath.Join(root, "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(subDir, "needle.txt")
	if err := os.WriteFile(targetFile, []byte("find me"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(root, "extra.txt")
	if err := os.WriteFile(srcFile, []byte("copy me"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		if !waitUntil(func() bool { return w.Tree().RowCount() == 2 }, 5*time.Second) {
			t.Fatalf("expected 2 root rows, got %d", w.Tree().RowCount())
		}

		// Trigger recursive search for "needle".
		w.activePane.toggleSearch()
		w.activePane.searchInput.SetText("needle")
		if !waitUntil(func() bool { return w.activePane.searchActive && w.activePane.searchView.RowCount() == 1 }, 5*time.Second) {
			t.Fatalf("search did not find needle.txt (active=%v rows=%d)", w.activePane.searchActive, w.activePane.searchView.RowCount())
		}

		// Copy extra.txt onto clipboard, then open search context menu on needle.txt (in nested/).
		ops.CopyToClipboard([]string{bridge.NormalizeLocationURL(srcFile)}, false)
		res, ok := w.activePane.searchView.ResultAt(0)
		if !ok {
			t.Fatalf("missing search result 0")
		}
		item := kiocore.NewKFileItemWithUrl(res.URL)
		defer item.Delete()

		menu := w.buildSearchContextMenu(w.activePane, []*kiocore.KFileItem{item}, res)
		defer menu.Delete()

		var pasteAct *qtgui.QAction
		for _, a := range menu.Actions() {
			if strings.HasPrefix(a.Text(), "Paste") {
				pasteAct = a
				break
			}
		}
		if pasteAct == nil || !pasteAct.IsEnabled() {
			t.Fatalf("expected enabled Paste action in search context menu")
		}

		// Triggering Paste from search context menu must paste into nested/ (the search item's parent),
		// not into root/ (the hidden file tree's directory).
		pasteAct.Trigger()
		pastedInNested := filepath.Join(subDir, "extra.txt")
		if !waitUntil(func() bool {
			_, err := os.Stat(pastedInNested)
			return err == nil
		}, 5*time.Second) {
			t.Fatalf("Paste from search context menu did not paste into %s", subDir)
		}

		// Now search for "extra", verify 2 matches (root/extra.txt and nested/extra.txt),
		// then Undo the paste and verify OnUndoFinished refreshes search results down to 1 match.
		w.activePane.searchInput.SetText("extra")
		if !waitUntil(func() bool { return w.activePane.searchView.RowCount() == 2 }, 5*time.Second) {
			t.Fatalf("expected 2 'extra' search matches, got %d", w.activePane.searchView.RowCount())
		}
		if !w.Undo() {
			t.Fatalf("Undo() returned false")
		}
		if !waitUntil(func() bool {
			_, err := os.Stat(pastedInNested)
			return os.IsNotExist(err) && w.activePane.searchView.RowCount() == 1
		}, 5*time.Second) {
			t.Errorf("Undo did not remove %s and refresh search results (rows=%d)", pastedInNested, w.activePane.searchView.RowCount())
		}
	})
}

func TestSearchCustomActionNamedRenameAndBatchRenameInvalidStatus(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")

	qutetest.Run(t, func() {
		attachKIO()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w.Delete()
		w.Show()

		// A user custom action literally named "Rename" must stay enabled in search
		// context menu even though built-in single-item "Rename" is disabled.
		w.cfg.CustomActions = []config.CustomAction{
			{Name: "Rename", Command: "echo %f", Target: config.CustomActionAll},
		}
		readmeURL := bridge.NormalizeLocationURL(filepath.Join(root, "readme.md"))
		item := kiocore.NewKFileItemWithUrl(readmeURL)
		defer item.Delete()

		menu := w.buildSearchContextMenu(w.activePane, []*kiocore.KFileItem{item}, search.Result{
			Name: "readme.md",
			URL:  readmeURL,
		})
		defer menu.Delete()

		disabledRename, enabledRename := 0, 0
		for _, a := range menu.Actions() {
			if strings.ReplaceAll(a.Text(), "&", "") == "Rename" {
				if a.IsEnabled() {
					enabledRename++
				} else {
					disabledRename++
				}
			}
		}
		if disabledRename != 1 || enabledRename != 1 {
			t.Errorf("search menu Rename actions: disabled=%d enabled=%d, want 1 built-in disabled and 1 custom enabled",
				disabledRename, enabledRename)
		}

		// BatchRename dialog distinguishes invalid-name errors from conflicts and toggles literal mode.
		item2 := kiocore.NewKFileItemWithUrl(bridge.NormalizeLocationURL(filepath.Join(root, "alpha")))
		defer item2.Delete()
		d := w.newBatchRenameDialog([]*kiocore.KFileItem{item, item2})
		defer func() {
			d.cleanup()
			d.dlg.Delete()
		}()
		d.regexCheck.SetChecked(false)
		d.searchEdit.SetText("readme")
		d.replaceEdit.SetText("bad/name")
		if d.renameBtn.IsEnabled() || !strings.Contains(d.statusLabel.Text(), "invalid name") {
			t.Errorf("invalid name status = %q (enabled=%v), want 'invalid name' & disabled",
				d.statusLabel.Text(), d.renameBtn.IsEnabled())
		}

		// showBatchRename returns false when fewer than 2 valid items are supplied.
		if w.showBatchRename([]*kiocore.KFileItem{item, nil}) {
			t.Errorf("showBatchRename with 1 valid + 1 nil item should return false")
		}
	})
}
