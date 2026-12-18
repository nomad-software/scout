package ops

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/qute"
)

// CustomActionMatches reports whether act should be shown for items.
// When items is empty (context menu on directory background), actions targeting
// "all" or "folders" match the current directory.
func CustomActionMatches(act config.CustomAction, items []*kiocore.KFileItem) bool {
	if strings.TrimSpace(act.Name) == "" || strings.TrimSpace(act.Command) == "" {
		return false
	}
	target := act.Target
	if target == "" {
		target = config.CustomActionAll
	}
	if len(items) == 0 {
		return target == config.CustomActionAll || target == config.CustomActionFolders
	}
	switch target {
	case config.CustomActionFiles:
		for _, it := range items {
			if it == nil || it.IsNull() || it.IsDir() {
				return false
			}
		}
		return true
	case config.CustomActionFolders:
		for _, it := range items {
			if it == nil || it.IsNull() || !it.IsDir() {
				return false
			}
		}
		return true
	default:
		return true
	}
}

// BuildCustomCommand prepares a shell executable and arguments for running a
// user-defined custom action against paths/urls in dirPath.
//
// Supported forms:
//   - Placeholders (%f first path, %F all paths, %u first URL, %U all URLs,
//     %d target directory path): substituted with single-quote shell escaping.
//   - Shell positional parameters ($@, $*, $1, ${1...}): passed directly as
//     positional arguments after "--" without appending an extra "$@".
//   - Plain commands/scripts (e.g. "code", "meld", "~/bin/tool.sh"): executed
//     as `<command> "$@"` with paths passed as positional arguments after "--".
func BuildCustomCommand(command string, paths, urls []string, dirPath string) (string, []string) {
	shell := "bash"
	if _, err := exec.LookPath(shell); err != nil {
		shell = "sh"
	}
	cmd := strings.TrimSpace(command)
	if hasPlaceholder(cmd) {
		firstPath := ""
		if len(paths) > 0 {
			firstPath = paths[0]
		}
		firstURL := ""
		if len(urls) > 0 {
			firstURL = urls[0]
		}
		expanded := expandPlaceholders(cmd, firstPath, paths, firstURL, urls, dirPath)
		if usesPositionalArgs(cmd) {
			args := make([]string, 0, 3+len(paths))
			args = append(args, "-c", expanded, "--")
			args = append(args, paths...)
			return shell, args
		}
		return shell, []string{"-c", expanded}
	}

	args := make([]string, 0, 3+len(paths))
	if usesPositionalArgs(cmd) {
		args = append(args, "-c", cmd, "--")
	} else {
		args = append(args, "-c", cmd+` "$@"`, "--")
	}
	args = append(args, paths...)
	return shell, args
}

// RunCustomAction executes act asynchronously against items (or dirURL when
// items is empty) with working directory set to the target directory.
func RunCustomAction(act config.CustomAction, items []*kiocore.KFileItem, dirURL string, onError func(string)) {
	var paths, urls []string
	for _, it := range items {
		if it == nil || it.IsNull() {
			continue
		}
		u := it.Url()
		urls = append(urls, u)
		if p := it.LocalPath(); p != "" {
			paths = append(paths, p)
		} else if p, ok := bridge.LocalPath(u); ok {
			paths = append(paths, p)
		} else {
			paths = append(paths, u)
		}
	}
	dirPath, _ := bridge.LocalPath(dirURL)
	if len(items) == 0 && dirURL != "" {
		urls = []string{dirURL}
		if dirPath != "" {
			paths = []string{dirPath}
		} else {
			paths = []string{dirURL}
		}
	} else if len(items) == 1 && items[0] != nil && !items[0].IsNull() {
		p := items[0].LocalPath()
		if p == "" {
			p, _ = bridge.LocalPath(items[0].Url())
		}
		if p != "" {
			if items[0].IsDir() {
				dirPath = p
			} else {
				dirPath = filepath.Dir(p)
			}
		}
	}

	shell, argv := BuildCustomCommand(act.Command, paths, urls, dirPath)
	go func() {
		c := exec.Command(shell, argv...)
		if dirPath != "" {
			c.Dir = dirPath
		}
		if err := c.Start(); err != nil {
			if onError != nil {
				msg := err.Error()
				qute.Post(func() { onError(act.Name + ": " + msg) })
			}
			return
		}
		_ = c.Wait()
	}()
}

func hasPlaceholder(cmd string) bool {
	for _, ph := range []string{"%f", "%F", "%u", "%U", "%d"} {
		if strings.Contains(cmd, ph) {
			return true
		}
	}
	return false
}

func usesPositionalArgs(cmd string) bool {
	for _, tok := range []string{"$@", "$*", "$1", "${1", "${@"} {
		if strings.Contains(cmd, tok) {
			return true
		}
	}
	return false
}

func expandPlaceholders(cmd, firstPath string, paths []string, firstURL string, urls []string, dirPath string) string {
	var b strings.Builder
	b.Grow(len(cmd) + 64)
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
			i++
		case 'F':
			b.WriteString(shellQuoteAll(paths))
			i++
		case 'u':
			b.WriteString(shellQuote(firstURL))
			i++
		case 'U':
			b.WriteString(shellQuoteAll(urls))
			i++
		case 'd':
			b.WriteString(shellQuote(dirPath))
			i++
		default:
			b.WriteByte(cmd[i])
		}
	}
	return b.String()
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func shellQuoteAll(list []string) string {
	if len(list) == 0 {
		return ""
	}
	quoted := make([]string, len(list))
	for i, s := range list {
		quoted[i] = shellQuote(s)
	}
	return strings.Join(quoted, " ")
}
