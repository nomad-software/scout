package ops

import (
	"net/url"
	"path"
	"strings"
	"unsafe"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
)

// kjobKilledError matches KJob::KilledJobError (user cancelled an operation).
const kjobKilledError = 1

// JoinChildURL appends name as a child segment of dirURL.
func JoinChildURL(dirURL, name string) string {
	u, err := url.Parse(dirURL)
	if err != nil {
		return strings.TrimRight(dirURL, "/") + "/" + url.PathEscape(name)
	}
	u.Path = path.Join(u.Path, name)
	return u.String()
}

// CreateFolder creates a new directory named name inside dirURL via KIO::mkdir
// and records the operation in KIO::FileUndoManager.
func CreateFolder(dirURL, name string, onDone func(childURL string, errMsg string)) *kiocore.MkdirJob {
	target := JoinChildURL(dirURL, name)
	job := kiocore.Mkdir(target)
	kiowidgets.FileUndoManagerSelf().RecordJob(kiowidgets.FileUndoManagerMkdir, nil, target, job)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			if j.Error() == kjobKilledError {
				onDone(target, "")
				return
			}
			onDone(target, j.ErrorString())
			return
		}
		onDone(target, "")
	})
	return job
}

// CreateEmptyFile creates an empty file named name inside dirURL via KIO::storedPut
// and records the operation in KIO::FileUndoManager.
func CreateEmptyFile(dirURL, name string, onDone func(childURL string, errMsg string)) *kiocore.StoredTransferJob {
	target := JoinChildURL(dirURL, name)
	job := kiocore.StoredPut([]byte{}, target, -1)
	kiowidgets.FileUndoManagerSelf().RecordJob(kiowidgets.FileUndoManagerPut, nil, target, job)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			if j.Error() == kjobKilledError {
				onDone(target, "")
				return
			}
			onDone(target, j.ErrorString())
			return
		}
		onDone(target, "")
	})
	return job
}

// Rename renames oldURL to newName within its parent directory using KIO::moveAs
// and records the rename in KIO::FileUndoManager.
func Rename(oldURL, newName string, parentWindow unsafe.Pointer, onDone func(newURL string, errMsg string)) *kiocore.CopyJob {
	clean := strings.TrimSpace(newName)
	if clean == "" || clean == "." || clean == ".." || strings.Contains(clean, "/") {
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
	target := JoinChildURL(parent, clean)
	if target == oldURL {
		if onDone != nil {
			onDone(target, "")
		}
		return nil
	}
	job := kiocore.MoveAs(oldURL, target)
	if parentWindow != nil {
		if ui := kiocore.CreateDefaultJobUiDelegateWithFlag(kcoreaddons.KJobUiDelegateAutoHandlingEnabled, parentWindow); ui != nil {
			job.SetUiDelegate(ui)
		}
	}
	kiowidgets.FileUndoManagerSelf().RecordJob(kiowidgets.FileUndoManagerRename, []string{oldURL}, target, job)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			if j.Error() == kjobKilledError {
				onDone(target, "")
				return
			}
			onDone(target, j.ErrorString())
			return
		}
		onDone(target, "")
	})
	return job
}
