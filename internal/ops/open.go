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
	if url == "" {
		return nil
	}
	job := kiogui.NewOpenUrlJobWithUrl(url, parentWindow)
	if parentWindow == nil {
		job.Keep()
	}
	attachUiDelegate(job, parentWindow)
	job.SetRunExecutables(true)
	job.SetShowOpenOrExecuteDialog(true)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if parentWindow == nil {
			job.Unkeep()
		}
		if errMsg := jobError(j); errMsg != "" && onError != nil {
			onError(errMsg)
		}
	})
	job.Start()
	return job
}

// QueryFreeSpace asynchronously queries filesystem free and total space for url.
func QueryFreeSpace(url string, cb func(avail, total uint64, ok bool)) *kiocore.FileSystemFreeSpaceJob {
	if url == "" {
		if cb != nil {
			cb(0, 0, false)
		}
		return nil
	}
	job := kiocore.FileSystemFreeSpace(url)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if cb == nil {
			return
		}
		if j.Error() != 0 {
			cb(0, 0, false)
			return
		}
		cb(job.AvailableSize(), job.Size(), true)
	})
	return job
}
