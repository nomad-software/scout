package ops

import (
	"net/url"
	"path"
	"strings"
	"unsafe"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/scout/internal/bridge"
)

// jobError returns j's error string if j failed for a reason other than user cancellation.
func jobError(j *kcoreaddons.KJob) string {
	if j.Error() != 0 && j.Error() != int(kcoreaddons.KJobKilledJobError) {
		return j.ErrorString()
	}
	return ""
}

// attachUiDelegate binds KDE's default auto-handling UI delegate to job so
// overwrite/conflict/launch dialogs and drop popup menus are associated with
// parentWindow (including KJobWidgets::setWindow for Wayland transient parents).
func attachUiDelegate(job interface {
	SetUiDelegate(kcoreaddons.KJobUiDelegateLike)
}, parentWindow unsafe.Pointer) {
	if parentWindow == nil {
		return
	}
	if ui := kiocore.CreateDefaultJobUiDelegateWithFlag(kcoreaddons.KJobUiDelegateAutoHandlingEnabled, parentWindow); ui != nil {
		job.SetUiDelegate(ui)
		// KDialogJobUiDelegate's constructor stores window before a job is attached,
		// and setJob() does not call KJobWidgets::setWindow(). Re-calling SetWindow()
		// after SetUiDelegate() populates KJobWidgets::window(job) so KIO::DropJob
		// sets the popup menu's transientParent and maps drop coordinates accurately.
		if wui := kiowidgets.JobUiDelegateCast(ui.Ptr()); wui != nil {
			wui.SetWindow(parentWindow)
		}
	}
}

// JoinChildURL appends name as a child segment of dirURL.
func JoinChildURL(dirURL, name string) string {
	u, err := url.Parse(dirURL)
	if err != nil {
		return strings.TrimRight(dirURL, "/") + "/" + url.PathEscape(name)
	}
	base := u.Path
	if strings.EqualFold(u.Scheme, "file") && base == "" {
		base = "/"
	}
	u.Path = path.Join(base, name)
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return bridge.FormatURL(u)
}

// IsValidFileName reports whether name is a valid single-segment file or folder name.
func IsValidFileName(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed != "" && trimmed != "." && trimmed != ".." && !strings.ContainsAny(name, "/\x00")
}

// CreateFolder creates a new directory named name inside dirURL via KIO::mkdir
// and records the operation in KIO::FileUndoManager.
func CreateFolder(dirURL, name string, onDone func(childURL string, errMsg string)) *kiocore.MkdirJob {
	clean := strings.TrimSpace(name)
	if !IsValidFileName(clean) {
		if onDone != nil {
			onDone("", "Invalid folder name")
		}
		return nil
	}
	target := JoinChildURL(dirURL, clean)
	job := kiocore.Mkdir(target)
	kiowidgets.FileUndoManagerSelf().RecordJob(kiowidgets.FileUndoManagerMkdir, nil, target, job)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			onDone("", jobError(j))
			return
		}
		onDone(target, "")
	})
	return job
}

// CreateEmptyFile creates an empty file named name inside dirURL via KIO::storedPut
// and records the operation in KIO::FileUndoManager.
func CreateEmptyFile(dirURL, name string, onDone func(childURL string, errMsg string)) *kiocore.StoredTransferJob {
	clean := strings.TrimSpace(name)
	if !IsValidFileName(clean) {
		if onDone != nil {
			onDone("", "Invalid file name")
		}
		return nil
	}
	target := JoinChildURL(dirURL, clean)
	job := kiocore.StoredPut([]byte{}, target, -1)
	kiowidgets.FileUndoManagerSelf().RecordJob(kiowidgets.FileUndoManagerPut, nil, target, job)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			onDone("", jobError(j))
			return
		}
		onDone(target, "")
	})
	return job
}

// Rename renames oldURL to newName within its parent directory using KIO::moveAs
// and records the rename in KIO::FileUndoManager.
func Rename(oldURL, newName string, parentWindow unsafe.Pointer, onDone func(newURL string, errMsg string)) *kiocore.CopyJob {
	return renameURL(oldURL, strings.TrimSpace(newName), parentWindow, onDone)
}

func renameURL(oldURL, newName string, parentWindow unsafe.Pointer, onDone func(newURL string, errMsg string)) *kiocore.CopyJob {
	if !IsValidFileName(newName) {
		if onDone != nil {
			onDone("", "Invalid file name")
		}
		return nil
	}
	parent := kiocore.UpUrl(oldURL)
	if parent == "" {
		if onDone != nil {
			onDone("", "Cannot determine parent folder")
		}
		return nil
	}
	target := JoinChildURL(parent, newName)
	if bridge.NormalizeLocationURL(target) == bridge.NormalizeLocationURL(oldURL) {
		if onDone != nil {
			onDone(target, "")
		}
		return nil
	}
	job := kiocore.MoveAs(oldURL, target)
	attachUiDelegate(job, parentWindow)
	kiowidgets.FileUndoManagerSelf().RecordJob(kiowidgets.FileUndoManagerRename, []string{oldURL}, target, job)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			onDone("", jobError(j))
			return
		}
		onDone(target, "")
	})
	return job
}
