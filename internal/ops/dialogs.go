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
	defer func() {
		if !kDlg.Alive() {
			return
		}
		if parentWindow == nil {
			kDlg.Delete()
		} else {
			qDlg.DeleteLater()
		}
	}()

	if qDlg.Exec() != int(qtwidgets.QDialogAccepted) || !kDlg.Alive() {
		return
	}
	cmd := strings.TrimSpace(kDlg.Text())
	if cmd == "" {
		return
	}
	fullCmd := buildOpenWithCommand(cmd, urls)
	job := kiogui.NewCommandLauncherJobWithCommand(fullCmd, parentWindow)
	if parentWindow == nil {
		job.Keep()
	}
	attachUiDelegate(job, parentWindow)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if parentWindow == nil {
			job.Unkeep()
		}
		if errMsg := jobError(j); errMsg != "" && onError != nil {
			onError(errMsg)
		}
	})
	job.Start()
}

// buildOpenWithCommand expands desktop Exec field codes (%f, %F, %u, %U) in cmd
// (stripping unused metadata codes %i, %c, %k) or appends shell-quoted file
// paths/URLs when no file field code is present.
func buildOpenWithCommand(cmd string, urls []string) string {
	paths := make([]string, 0, len(urls))
	for _, u := range urls {
		if p, ok := bridge.LocalPath(u); ok {
			paths = append(paths, p)
		} else {
			paths = append(paths, u)
		}
	}
	firstPath, firstURL := "", ""
	if len(paths) > 0 {
		firstPath = paths[0]
	}
	if len(urls) > 0 {
		firstURL = urls[0]
	}

	var b strings.Builder
	b.Grow(len(cmd) + 64)
	usedTarget := false
	for i := 0; i < len(cmd); i++ {
		if cmd[i] != '%' || i+1 >= len(cmd) {
			b.WriteByte(cmd[i])
			continue
		}
		switch cmd[i+1] {
		case '%':
			b.WriteByte('%')
			i++
		case 'f':
			b.WriteString(shellQuote(firstPath))
			usedTarget = true
			i++
		case 'F':
			b.WriteString(shellQuoteAll(paths))
			usedTarget = true
			i++
		case 'u':
			b.WriteString(shellQuote(firstURL))
			usedTarget = true
			i++
		case 'U':
			b.WriteString(shellQuoteAll(urls))
			usedTarget = true
			i++
		case 'i', 'c', 'k':
			// Desktop-entry metadata field codes not applicable to raw command lines.
			i++
		default:
			b.WriteByte(cmd[i])
		}
	}
	out := strings.TrimSpace(b.String())
	if !usedTarget && len(paths) > 0 {
		out += " " + shellQuoteAll(paths)
	}
	return out
}
