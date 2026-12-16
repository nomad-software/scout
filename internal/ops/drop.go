package ops

import (
	"unsafe"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
)

// Drop runs KIO::drop for a QDropEvent targeting destDirURL, attaching a KIO UI
// delegate and recording any resulting CopyJob in FileUndoManager for Ctrl+Z undo.
func Drop(dropEvent unsafe.Pointer, destDirURL string, parentWindow unsafe.Pointer, onDone func(errMsg string)) *kiowidgets.DropJob {
	if dropEvent == nil || destDirURL == "" {
		return nil
	}
	job := kiowidgets.DropWithDropJobFlag(dropEvent, destDirURL, kiowidgets.ExcludePluginsActions)
	if parentWindow != nil {
		if ui := kiocore.CreateDefaultJobUiDelegateWithFlag(kcoreaddons.KJobUiDelegateAutoHandlingEnabled, parentWindow); ui != nil {
			job.SetUiDelegate(ui)
		}
	}
	job.OnCopyJobStarted(func(copyJob *kiocore.CopyJob) {
		if copyJob != nil && copyJob.Alive() {
			kiowidgets.FileUndoManagerSelf().RecordCopyJob(copyJob)
		}
	})
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 && j.Error() != kjobKilledError {
			onDone(j.ErrorString())
			return
		}
		onDone("")
	})
	return job
}
