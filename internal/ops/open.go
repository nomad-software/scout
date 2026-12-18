package ops

import (
	"unsafe"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiogui"
)

// OpenURL launches url with KDE's default application via KIO::OpenUrlJob.
// Passing parentWindow parents the job to the window so GC never cancels it mid-flight
// while KJob auto-delete frees it once complete.
func OpenURL(url string, parentWindow unsafe.Pointer, onError func(string)) *kiogui.OpenUrlJob {
	job := kiogui.NewOpenUrlJobWithUrl(url, parentWindow)
	if parentWindow != nil {
		if ui := kiocore.CreateDefaultJobUiDelegateWithFlag(kcoreaddons.KJobUiDelegateAutoHandlingEnabled, parentWindow); ui != nil {
			job.SetUiDelegate(ui)
		}
	}
	job.SetRunExecutables(true)
	job.SetShowOpenOrExecuteDialog(true)
	if onError != nil {
		job.OnResult(func(j *kcoreaddons.KJob) {
			if j.Error() != 0 && j.Error() != kjobKilledError {
				onError(j.ErrorString())
			}
		})
	}
	job.Start()
	return job
}

// QueryFreeSpace asynchronously queries filesystem free and total space for url.
func QueryFreeSpace(url string, cb func(avail, total uint64, ok bool)) *kiocore.FileSystemFreeSpaceJob {
	job := kiocore.FileSystemFreeSpace(url)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if j.Error() != 0 {
			cb(0, 0, false)
			return
		}
		cb(job.AvailableSize(), job.Size(), true)
	})
	return job
}
