package ops

import (
	"unsafe"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
)

// Drop runs KIO::drop for a QDropEvent targeting destDirURL, attaching a KIO UI
// delegate associated with dropWidget (the widget whose coordinate space
// dropEvent's position is in, e.g. a view's viewport) and recording any
// resulting CopyJob in FileUndoManager for Ctrl+Z undo.
func Drop(dropEvent unsafe.Pointer, destDirURL string, dropWidget unsafe.Pointer, onDone func(errMsg string)) *kiowidgets.DropJob {
	if dropEvent == nil || destDirURL == "" {
		return nil
	}
	job := kiowidgets.DropWithDropJobFlag(dropEvent, destDirURL, kiowidgets.ExcludePluginsActions)
	attachUiDelegate(job, dropWidget)
	job.OnCopyJobStarted(func(copyJob *kiocore.CopyJob) {
		if copyJob != nil && copyJob.Alive() {
			kiowidgets.FileUndoManagerSelf().RecordCopyJob(copyJob)
		}
	})
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone != nil {
			onDone(jobError(j))
		}
	})
	return job
}
