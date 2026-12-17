package ops

import (
	"strings"
	"unsafe"

	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiogui"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtwidgets"
)

// ShowProperties opens KDE's KPropertiesDialog for items, or for dirURL when
// no items are selected.
func ShowProperties(items []*kiocore.KFileItem, dirURL string, parentWindow unsafe.Pointer) {
	if len(items) > 0 {
		kiowidgets.KPropertiesDialogShowDialogKFileItemsFull(items, parentWindow, false)
		return
	}
	if dirURL != "" {
		kiowidgets.KPropertiesDialogShowDialogUrlFull(dirURL, parentWindow, false)
	}
}

// ShowOpenWithDialog opens KDE's KOpenWithDialog for urls and launches the
// chosen application/command via KIO::CommandLauncherJob.
func ShowOpenWithDialog(urls []string, parentWindow unsafe.Pointer, onError func(string)) {
	if len(urls) == 0 {
		return
	}
	kDlg := kiowidgets.NewKOpenWithDialogWithUrls(urls, parentWindow)
	qDlg := qtwidgets.QDialogFromPtr(kDlg.Ptr(), qtcore.Borrowed)
	defer qDlg.DeleteLater()

	if qDlg.Exec() != int(qtwidgets.QDialogAccepted) || !kDlg.Alive() {
		return
	}
	cmd := strings.TrimSpace(kDlg.Text())
	if cmd == "" {
		return
	}
	args := make([]string, 0, len(urls))
	for _, u := range urls {
		if p, ok := bridge.LocalPath(u); ok {
			args = append(args, p)
		} else {
			args = append(args, u)
		}
	}
	job := kiogui.NewCommandLauncherJobWithExecutable(cmd, args, parentWindow)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onError != nil && j.Error() != 0 && j.Error() != kjobKilledError {
			onError(j.ErrorString())
		}
	})
	job.Start()
}
