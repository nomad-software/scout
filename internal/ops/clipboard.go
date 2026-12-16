package ops

import (
	"unsafe"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
)

// CopyToClipboard places urls on the system clipboard as a URI list and marks
// whether the operation is a cut (move on paste) via KIO::setClipboardDataCut.
func CopyToClipboard(urls []string, cut bool) {
	if len(urls) == 0 {
		return
	}
	md := qtcore.NewQMimeData()
	qurls := make([]*qtcore.QUrl, 0, len(urls))
	for _, raw := range urls {
		if raw == "" {
			continue
		}
		qurls = append(qurls, qtcore.NewQUrlWithUrl(raw))
	}
	if len(qurls) == 0 {
		md.Delete()
		return
	}
	md.SetUrls(qurls)
	for _, u := range qurls {
		u.Delete()
	}
	kiowidgets.SetClipboardDataCut(md.Ptr(), cut)
	qtgui.QGuiApplicationClipboard().SetMimeData(md)
}

// CanPaste reports whether the current clipboard contents can be pasted via KIO.
func CanPaste() bool {
	md := qtgui.QGuiApplicationClipboard().MimeData()
	if md == nil || !md.Alive() {
		return false
	}
	return kiowidgets.CanPasteMimeData(md.Ptr())
}

// IsClipboardCut reports whether the current clipboard holds cut URLs.
func IsClipboardCut() bool {
	md := qtgui.QGuiApplicationClipboard().MimeData()
	if md == nil || !md.Alive() {
		return false
	}
	return kiowidgets.IsClipboardDataCut(md.Ptr())
}

// PasteLabel returns KIO's contextual label for pasting into destDirURL (e.g.
// "Paste One File", "Paste 3 Items") and whether pasting is currently possible.
func PasteLabel(destDirURL string) (string, bool) {
	md := qtgui.QGuiApplicationClipboard().MimeData()
	if md == nil || !md.Alive() {
		return "Paste", false
	}
	destItem := kiocore.NewKFileItemWithUrl(destDirURL)
	defer destItem.Delete()
	text, ok := kiowidgets.PasteActionText(md.Ptr(), destItem)
	if text == "" {
		text = "Paste"
	}
	return text, ok
}

// Paste runs KIO::paste from the current clipboard into destDirURL and records
// the underlying CopyJob in KIO::FileUndoManager for Ctrl+Z undo.
func Paste(destDirURL string, parentWindow unsafe.Pointer, onDone func(errMsg string)) *kiowidgets.PasteJob {
	if destDirURL == "" {
		return nil
	}
	md := qtgui.QGuiApplicationClipboard().MimeData()
	if md == nil || !md.Alive() || !kiowidgets.CanPasteMimeData(md.Ptr()) {
		return nil
	}
	job := kiowidgets.Paste(md.Ptr(), destDirURL)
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
