package ops

import (
	"unsafe"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
)

// Trash moves urls to the desktop trash via KIO::DeleteOrTrashJob.
func Trash(urls []string, parentWindow unsafe.Pointer, confirm kiocore.AskUserActionInterfaceConfirmationType, onDone func(errMsg string)) *kiowidgets.DeleteOrTrashJob {
	if len(urls) == 0 {
		return nil
	}
	job := kiowidgets.NewDeleteOrTrashJobWithUrls(urls, kiocore.AskUserActionInterfaceTrash, confirm, parentWindow)
	if parentWindow != nil {
		if ui := kiocore.CreateDefaultJobUiDelegateWithFlag(kcoreaddons.KJobUiDelegateAutoHandlingEnabled, parentWindow); ui != nil {
			job.SetUiDelegate(ui)
		}
	}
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
	job.Start()
	return job
}
