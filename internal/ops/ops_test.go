package ops

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nomad-software/gokio"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
)

var attachOnce sync.Once

func attachKIO() {
	attachOnce.Do(func() {
		qtcore.QCoreApplicationSetQuitLockEnabled(false)
		gokio.Attach()
	})
}

func TestMain(m *testing.M) {
	qutetest.TestMain(m)
}

func waitUntil(cond func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		qutetest.Wait(20)
	}
	return cond()
}

func TestCreateRenameAndUndo(t *testing.T) {
	root := t.TempDir()
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		InitUndo(win.Ptr())

		// Invalid names reject immediately without starting a job.
		var badErr string
		if job := CreateFolder(rootURL, "a/b", func(_ string, errMsg string) { badErr = errMsg }); job != nil || badErr == "" {
			t.Errorf("CreateFolder(invalid) = (%v, %q), want (nil, error)", job, badErr)
		}
		badErr = ""
		if job := CreateEmptyFile(rootURL, "..", func(_ string, errMsg string) { badErr = errMsg }); job != nil || badErr == "" {
			t.Errorf("CreateEmptyFile(invalid) = (%v, %q), want (nil, error)", job, badErr)
		}
		badErr = ""
		if job := Rename(rootURL+"/x", "a/b", win.Ptr(), func(_ string, errMsg string) { badErr = errMsg }); job != nil || badErr == "" {
			t.Errorf("Rename(invalid) = (%v, %q), want (nil, error)", job, badErr)
		}

		// CreateFolder succeeds and records undo.
		folderDone := false
		var folderURL, folderErr string
		CreateFolder(rootURL, "newdir", func(u, errMsg string) {
			folderURL, folderErr, folderDone = u, errMsg, true
		})
		if !waitUntil(func() bool { return folderDone }, 5*time.Second) || folderErr != "" {
			t.Fatalf("CreateFolder failed: done=%v err=%q", folderDone, folderErr)
		}
		if fi, err := os.Stat(filepath.Join(root, "newdir")); err != nil || !fi.IsDir() {
			t.Fatalf("newdir not created: %v", err)
		}

		// CreateEmptyFile succeeds.
		fileDone := false
		var fileURL, fileErr string
		CreateEmptyFile(rootURL, "empty.txt", func(u, errMsg string) {
			fileURL, fileErr, fileDone = u, errMsg, true
		})
		if !waitUntil(func() bool { return fileDone }, 5*time.Second) || fileErr != "" {
			t.Fatalf("CreateEmptyFile failed: done=%v err=%q", fileDone, fileErr)
		}
		if _, err := os.Stat(filepath.Join(root, "empty.txt")); err != nil {
			t.Fatalf("empty.txt not created: %v", err)
		}

		// No-op rename to same name returns nil job with no error.
		noopDone := false
		if job := Rename(fileURL, "empty.txt", win.Ptr(), func(_ string, errMsg string) {
			noopDone = errMsg == ""
		}); job != nil || !noopDone {
			t.Errorf("Rename(same name) = (%v, noopDone=%v), want (nil, true)", job, noopDone)
		}

		// Rename empty.txt -> renamed.txt and verify OnUndoFinished fires on Undo.
		renDone := false
		var renErr string
		Rename(fileURL, "renamed.txt", win.Ptr(), func(_ string, errMsg string) {
			renErr, renDone = errMsg, true
		})
		if !waitUntil(func() bool { return renDone }, 5*time.Second) || renErr != "" {
			t.Fatalf("Rename failed: done=%v err=%q", renDone, renErr)
		}
		if _, err := os.Stat(filepath.Join(root, "renamed.txt")); err != nil {
			t.Fatalf("renamed.txt missing: %v", err)
		}
		if !CanUndo() || UndoText() == "" {
			t.Errorf("expected CanUndo=true and non-empty UndoText, got (%v, %q)", CanUndo(), UndoText())
		}

		undoFinished := false
		disconnect := OnUndoFinished(func() { undoFinished = true })
		defer disconnect()

		if !Undo() {
			t.Fatalf("Undo() returned false")
		}
		if !waitUntil(func() bool {
			_, err := os.Stat(filepath.Join(root, "empty.txt"))
			return err == nil && undoFinished
		}, 5*time.Second) {
			t.Errorf("Undo did not restore empty.txt or fire OnUndoFinished (finished=%v)", undoFinished)
		}
		_ = folderURL
	})
}

func TestClipboardPasteAndTrash(t *testing.T) {
	fakeHome := t.TempDir()
	xdgData := filepath.Join(fakeHome, ".local", "share")
	if err := os.MkdirAll(xdgData, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_DATA_HOME", xdgData)

	root := t.TempDir()
	dstDir := filepath.Join(root, "dst")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(root, "note.txt")
	if err := os.WriteFile(srcFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcURL := bridge.NormalizeLocationURL(srcFile)
	dstURL := bridge.NormalizeLocationURL(dstDir)

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		InitUndo(win.Ptr())

		// Empty clipboard / empty input edge cases.
		CopyToClipboard(nil, false)
		CopyToClipboard([]string{""}, false)
		qtgui.QGuiApplicationClipboard().Clear()
		if CanPaste() {
			t.Errorf("CanPaste() = true on cleared clipboard")
		}
		if IsClipboardCut() {
			t.Errorf("IsClipboardCut() = true on cleared clipboard")
		}
		if job := Paste("", win.Ptr(), nil); job != nil {
			t.Errorf("Paste with empty dest returned non-nil job")
		}
		if job := Paste(dstURL, win.Ptr(), nil); job != nil {
			t.Errorf("Paste on cleared clipboard returned non-nil job")
		}
		if job := Trash(nil, win.Ptr(), kiocore.AskUserActionInterfaceForceConfirmation, nil); job != nil {
			t.Errorf("Trash(nil) returned non-nil job")
		}
		if job := Drop(nil, dstURL, win.Ptr(), nil); job != nil {
			t.Errorf("Drop(nil) returned non-nil job")
		}

		// Copy -> PasteLabel -> Paste into dst/.
		CopyToClipboard([]string{srcURL}, false)
		if !CanPaste() || IsClipboardCut() {
			t.Errorf("after Copy: CanPaste=%v IsCut=%v, want true/false", CanPaste(), IsClipboardCut())
		}
		label, ok := PasteLabel(dstURL)
		if !ok || label == "" {
			t.Errorf("PasteLabel = (%q, %v), want non-empty & true", label, ok)
		}

		pasted := false
		var pasteErr string
		Paste(dstURL, win.Ptr(), func(errMsg string) {
			pasteErr, pasted = errMsg, true
		})
		if !waitUntil(func() bool { return pasted }, 5*time.Second) || pasteErr != "" {
			t.Fatalf("Paste failed: done=%v err=%q", pasted, pasteErr)
		}
		copiedPath := filepath.Join(dstDir, "note.txt")
		if _, err := os.Stat(copiedPath); err != nil {
			t.Fatalf("pasted file missing: %v", err)
		}

		// Cut flag marks clipboard as cut.
		CopyToClipboard([]string{copiedPath}, true)
		if !IsClipboardCut() {
			t.Errorf("IsClipboardCut() = false after cut")
		}

		// Trash the copied file and confirm KDE's confirmation modal if shown.
		qutetest.WhenModal(t, func(m *qtwidgets.QWidget) {
			var visit func(o *qtcore.QObject) bool
			visit = func(o *qtcore.QObject) bool {
				if box := qtwidgets.QDialogButtonBoxCast(o); box != nil {
					for _, std := range []qtwidgets.QDialogButtonBoxStandardButton{
						qtwidgets.QDialogButtonBoxYes,
						qtwidgets.QDialogButtonBoxOk,
					} {
						if btn := box.Button(std); btn != nil {
							qutetest.Click(btn)
							return true
						}
					}
				}
				if btn := qtwidgets.QPushButtonCast(o); btn != nil {
					txt := strings.ReplaceAll(strings.ToLower(btn.Text()), "&", "")
					if strings.Contains(txt, "trash") || strings.Contains(txt, "wastebin") || strings.Contains(txt, "move") || txt == "yes" {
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
			visit(m.AsQObject())
		})
		trashed := false
		var trashErr string
		Trash([]string{bridge.NormalizeLocationURL(copiedPath)}, win.Ptr(), kiocore.AskUserActionInterfaceForceConfirmation, func(errMsg string) {
			trashErr, trashed = errMsg, true
		})
		if !waitUntil(func() bool { return trashed }, 5*time.Second) || trashErr != "" {
			t.Fatalf("Trash failed: done=%v err=%q", trashed, trashErr)
		}
		if _, err := os.Stat(copiedPath); !os.IsNotExist(err) {
			t.Errorf("trashed file still exists: %v", err)
		}
		// Undo trash to keep user's trash clean.
		mgr := kiowidgets.FileUndoManagerSelf()
		undone := false
		c := mgr.OnUndoJobFinished(func() { undone = true })
		defer c.Disconnect()
		if Undo() {
			waitUntil(func() bool { return undone }, 5*time.Second)
		}
	})
}

func TestQueryFreeSpace(t *testing.T) {
	root := t.TempDir()
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()
		done := false
		var avail, total uint64
		var ok bool
		QueryFreeSpace(rootURL, func(a, tot uint64, good bool) {
			avail, total, ok, done = a, tot, good, true
		})
		if !waitUntil(func() bool { return done }, 5*time.Second) {
			t.Fatalf("QueryFreeSpace timed out")
		}
		if !ok || total == 0 || avail > total {
			t.Errorf("QueryFreeSpace = (avail=%d, total=%d, ok=%v)", avail, total, ok)
		}
	})
}

func TestCustomActionMatchesAndRun(t *testing.T) {
	root := t.TempDir()
	subDir := filepath.Join(root, "folder")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "doc.txt")
	if err := os.WriteFile(filePath, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "ran.txt")

	qutetest.Run(t, func() {
		attachKIO()
		fileItem := kiocore.NewKFileItemWithUrl(bridge.NormalizeLocationURL(filePath))
		defer fileItem.Delete()
		dirItem := kiocore.NewKFileItemWithUrl(bridge.NormalizeLocationURL(subDir))
		defer dirItem.Delete()

		allAct := config.CustomAction{Name: "All", Command: "true", Target: config.CustomActionAll}
		fileAct := config.CustomAction{Name: "Files", Command: "true", Target: config.CustomActionFiles}
		dirAct := config.CustomAction{Name: "Dirs", Command: "true", Target: config.CustomActionFolders}
		emptyAct := config.CustomAction{Name: "", Command: "true"}

		if CustomActionMatches(emptyAct, []*kiocore.KFileItem{fileItem}) {
			t.Errorf("empty name action should not match")
		}
		// Empty selection (directory background): all + folders match, files does not.
		if !CustomActionMatches(allAct, nil) || !CustomActionMatches(dirAct, nil) || CustomActionMatches(fileAct, nil) {
			t.Errorf("empty-selection matching unexpected")
		}
		// Single file: all + files match, folders does not.
		if !CustomActionMatches(allAct, []*kiocore.KFileItem{fileItem}) ||
			!CustomActionMatches(fileAct, []*kiocore.KFileItem{fileItem}) ||
			CustomActionMatches(dirAct, []*kiocore.KFileItem{fileItem}) {
			t.Errorf("file-selection matching unexpected")
		}
		// Single folder: all + folders match, files does not.
		if !CustomActionMatches(allAct, []*kiocore.KFileItem{dirItem}) ||
			!CustomActionMatches(dirAct, []*kiocore.KFileItem{dirItem}) ||
			CustomActionMatches(fileAct, []*kiocore.KFileItem{dirItem}) {
			t.Errorf("folder-selection matching unexpected")
		}
		// Mixed file + folder: only all matches.
		mixed := []*kiocore.KFileItem{fileItem, dirItem}
		if !CustomActionMatches(allAct, mixed) || CustomActionMatches(fileAct, mixed) || CustomActionMatches(dirAct, mixed) {
			t.Errorf("mixed-selection matching unexpected")
		}

		// RunCustomAction writes cwd and file path to marker file.
		runAct := config.CustomAction{
			Name:    "WriteMarker",
			Command: `printf '%s|%s' "$PWD" %f > ` + shellQuote(marker),
			Target:  config.CustomActionFiles,
		}
		RunCustomAction(runAct, []*kiocore.KFileItem{fileItem}, bridge.NormalizeLocationURL(root), func(errMsg string) {
			t.Errorf("unexpected RunCustomAction error: %s", errMsg)
		})
		if !waitUntil(func() bool {
			data, err := os.ReadFile(marker)
			return err == nil && len(data) > 0
		}, 5*time.Second) {
			t.Fatalf("RunCustomAction did not produce marker file")
		}
		got, _ := os.ReadFile(marker)
		want := root + "|" + filePath
		if strings.TrimSpace(string(got)) != want {
			t.Errorf("marker content = %q, want %q", string(got), want)
		}

		// Empty selection (directory background) runs with dirURL as both cwd and %f.
		bgMarker := filepath.Join(root, "bg.txt")
		bgAct := config.CustomAction{
			Name:    "WriteBg",
			Command: `printf '%s|%s' "$PWD" %f > ` + shellQuote(bgMarker),
			Target:  config.CustomActionFolders,
		}
		RunCustomAction(bgAct, nil, bridge.NormalizeLocationURL(subDir), func(errMsg string) {
			t.Errorf("unexpected RunCustomAction(bg) error: %s", errMsg)
		})
		if !waitUntil(func() bool {
			data, err := os.ReadFile(bgMarker)
			return err == nil && len(data) > 0
		}, 5*time.Second) {
			t.Fatalf("RunCustomAction(bg) did not produce marker file")
		}
		bgGot, _ := os.ReadFile(bgMarker)
		if strings.TrimSpace(string(bgGot)) != subDir+"|"+subDir {
			t.Errorf("bg marker content = %q, want %q", string(bgGot), subDir+"|"+subDir)
		}

		// Single folder selection runs with that folder as cwd.
		dirMarker := filepath.Join(root, "dir.txt")
		dirRunAct := config.CustomAction{
			Name:    "WriteDir",
			Command: `printf '%s|%s' "$PWD" %d > ` + shellQuote(dirMarker),
			Target:  config.CustomActionFolders,
		}
		RunCustomAction(dirRunAct, []*kiocore.KFileItem{dirItem}, bridge.NormalizeLocationURL(root), func(errMsg string) {
			t.Errorf("unexpected RunCustomAction(dir) error: %s", errMsg)
		})
		if !waitUntil(func() bool {
			data, err := os.ReadFile(dirMarker)
			return err == nil && len(data) > 0
		}, 5*time.Second) {
			t.Fatalf("RunCustomAction(dir) did not produce marker file")
		}
		dirGot, _ := os.ReadFile(dirMarker)
		if strings.TrimSpace(string(dirGot)) != subDir+"|"+subDir {
			t.Errorf("dir marker content = %q, want %q", string(dirGot), subDir+"|"+subDir)
		}
	})
}

func TestBatchRenameCycleExecutionAndStagingFailure(t *testing.T) {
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
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()

		// Empty plan finishes synchronously with 0 renamed and no error.
		emptyCalled := false
		BatchRename(BatchRenamePlan{}, win.Ptr(), func(n int, errMsg string) {
			if n == 0 && errMsg == "" {
				emptyCalled = true
			}
		})
		if !emptyCalled {
			t.Errorf("empty BatchRename did not call onDone(0, \"\")")
		}

		// Swap cycle a.txt <-> b.txt must swap file contents cleanly.
		cyclePlan := BatchRenamePlan{
			Entries: []BatchRenamePreview{
				{Item: BatchRenameItem{URL: rootURL + "/a.txt", ParentURL: rootURL, Name: "a.txt"}, NewName: "b.txt", Changed: true},
				{Item: BatchRenameItem{URL: rootURL + "/b.txt", ParentURL: rootURL, Name: "b.txt"}, NewName: "a.txt", Changed: true},
			},
			ChangedCount: 2,
		}
		done := false
		var renamed int
		var errMsg string
		BatchRename(cyclePlan, win.Ptr(), func(n int, e string) {
			renamed, errMsg, done = n, e, true
		})
		if !waitUntil(func() bool { return done }, 5*time.Second) || errMsg != "" || renamed != 2 {
			t.Fatalf("cycle BatchRename: done=%v renamed=%d err=%q", done, renamed, errMsg)
		}
		gotA, _ := os.ReadFile(aPath)
		gotB, _ := os.ReadFile(bPath)
		if string(gotA) != "from-b" || string(gotB) != "from-a" {
			t.Errorf("swapped contents: a=%q b=%q, want from-b / from-a", string(gotA), string(gotB))
		}

		// Staging failure: cycle where first source does not exist must abort
		// instead of continuing and renaming the second file onto the missing one.
		badCycle := BatchRenamePlan{
			Entries: []BatchRenamePreview{
				{Item: BatchRenameItem{URL: rootURL + "/missing.txt", ParentURL: rootURL, Name: "missing.txt"}, NewName: "b.txt", Changed: true},
				{Item: BatchRenameItem{URL: rootURL + "/b.txt", ParentURL: rootURL, Name: "b.txt"}, NewName: "missing.txt", Changed: true},
			},
			ChangedCount: 2,
		}
		done = false
		renamed = 0
		errMsg = ""
		BatchRename(badCycle, nil, func(n int, e string) {
			renamed, errMsg, done = n, e, true
		})
		if !waitUntil(func() bool { return done }, 5*time.Second) {
			t.Fatalf("badCycle BatchRename timed out")
		}
		if errMsg == "" || renamed != 0 {
			t.Errorf("badCycle expected error and 0 renamed, got renamed=%d err=%q", renamed, errMsg)
		}
		if _, err := os.Stat(bPath); err != nil {
			t.Errorf("b.txt should remain untouched when cycle staging fails: %v", err)
		}
	})
}

func TestOpenURLQueryFreeSpaceAndCustomActionError(t *testing.T) {
	root := t.TempDir()
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()

		if job := OpenURL("", nil, nil); job != nil {
			t.Errorf("OpenURL(empty) = %v, want nil", job)
		}
		emptyOK := true
		if job := QueryFreeSpace("", func(_, _ uint64, ok bool) { emptyOK = ok }); job != nil || emptyOK {
			t.Errorf("QueryFreeSpace(empty) = (%v, ok=%v), want (nil, false)", job, emptyOK)
		}
		// Nil callback must not panic.
		QueryFreeSpace(rootURL, nil)
		qutetest.Wait(50)

		// Failing custom action reports non-zero exit status to onError.
		var gotErr string
		RunCustomAction(config.CustomAction{
			Name:    "FailTest",
			Command: "exit 42",
			Target:  config.CustomActionAll,
		}, nil, rootURL, func(msg string) {
			gotErr = msg
		})
		if !waitUntil(func() bool { return gotErr != "" }, 5*time.Second) {
			t.Errorf("RunCustomAction(exit 42) did not invoke onError")
		} else if !strings.Contains(gotErr, "FailTest:") {
			t.Errorf("RunCustomAction error = %q, want prefix FailTest:", gotErr)
		}
	})
}
