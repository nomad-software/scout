package ops

import (
	"net/url"
	"path"
	"strings"

	"github.com/nomad-software/gokio/kcoreaddons"
	"github.com/nomad-software/gokio/kiocore"
)

// JoinChildURL appends name as a child segment of dirURL.
func JoinChildURL(dirURL, name string) string {
	u, err := url.Parse(dirURL)
	if err != nil {
		return strings.TrimRight(dirURL, "/") + "/" + url.PathEscape(name)
	}
	u.Path = path.Join(u.Path, name)
	return u.String()
}

// CreateFolder creates a new directory named name inside dirURL via KIO::mkdir.
func CreateFolder(dirURL, name string, onDone func(childURL string, errMsg string)) *kiocore.MkdirJob {
	target := JoinChildURL(dirURL, name)
	job := kiocore.Mkdir(target)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			onDone(target, j.ErrorString())
			return
		}
		onDone(target, "")
	})
	return job
}

// CreateEmptyFile creates an empty file named name inside dirURL via KIO::storedPut.
func CreateEmptyFile(dirURL, name string, onDone func(childURL string, errMsg string)) *kiocore.StoredTransferJob {
	target := JoinChildURL(dirURL, name)
	job := kiocore.StoredPut([]byte{}, target, -1)
	job.OnResult(func(j *kcoreaddons.KJob) {
		if onDone == nil {
			return
		}
		if j.Error() != 0 {
			onDone(target, j.ErrorString())
			return
		}
		onDone(target, "")
	})
	return job
}
