package bridge

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"github.com/nomad-software/gokio/kiocore"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtwidgets"
)

// Widget wraps a C++ QWidget* created by gokio (already parented to a Qt widget)
// as a Borrowed qute *QWidget so it can be placed into qute layouts and splitters.
func Widget(p unsafe.Pointer) *qtwidgets.QWidget {
	return qtwidgets.QWidgetFromPtr(p, qtcore.Borrowed)
}

// Model wraps a C++ QAbstractItemModel* created by gokio as a Borrowed qute handle.
func Model(p unsafe.Pointer) *qtcore.QAbstractItemModel {
	return qtcore.QAbstractItemModelFromPtr(p, qtcore.Borrowed)
}

// SortFilterProxy wraps a C++ QSortFilterProxyModel* (such as KDirSortFilterProxyModel)
// created by gokio as a Borrowed qute handle.
func SortFilterProxy(p unsafe.Pointer) *qtcore.QSortFilterProxyModel {
	return qtcore.QSortFilterProxyModelFromPtr(p, qtcore.Borrowed)
}

// excludedSchemes lists KIO schemes that represent recent items or desktop search
// virtual folders that scout intentionally does not support.
var excludedSchemes = map[string]bool{
	"recentlyused":    true,
	"recentdocuments": true,
	"timeline":        true,
	"baloosearch":     true,
	"tags":            true,
	"search":          true,
}

// builtinKIOSchemes lists common KIO device, virtual, and remote protocols that
// may appear in opaque (non-slash) URLs such as "mtp:udi=/org/kde/solid/..." or
// "mtp:host=...". "file" is intentionally omitted so relative filenames like
// "file:1" are not misclassified as URLs ("file:/..." is handled by the ":/" check).
var builtinKIOSchemes = map[string]bool{
	"mtp":             true,
	"afc":             true,
	"camera":          true,
	"gphoto2":         true,
	"ptp":             true,
	"audiocd":         true,
	"videodvd":        true,
	"kdeconnect":      true,
	"bluetooth":       true,
	"obexftp":         true,
	"trash":           true,
	"sftp":            true,
	"smb":             true,
	"ftp":             true,
	"fish":            true,
	"nfs":             true,
	"webdav":          true,
	"webdavs":         true,
	"remote":          true,
	"network":         true,
	"admin":           true,
	"tar":             true,
	"zip":             true,
	"sevenz":          true,
	"ar":              true,
	"krarc":           true,
	"recentlyused":    true,
	"recentdocuments": true,
	"timeline":        true,
	"baloosearch":     true,
	"tags":            true,
	"search":          true,
}

var (
	discoveredSchemesMu sync.RWMutex
	discoveredSchemes   = map[string]bool{}
)

func recordDiscoveredSchemes(protocols []string) {
	discoveredSchemesMu.Lock()
	for _, p := range protocols {
		lp := strings.ToLower(p)
		if lp != "" && lp != "file" {
			discoveredSchemes[lp] = true
		}
	}
	discoveredSchemesMu.Unlock()
}

func isKnownKIOProtocol(scheme string) bool {
	if builtinKIOSchemes[scheme] {
		return true
	}
	discoveredSchemesMu.RLock()
	ok := discoveredSchemes[scheme]
	discoveredSchemesMu.RUnlock()
	return ok
}

// SupportedSchemes returns all known KIO protocols except recent/search schemes.
// Passing this to KFilePlacesModel.SetSupportedSchemes hides Recent entries in
// memory without mutating KDE's shared user-places.xbel file.
func SupportedSchemes() []string {
	protocols := kiocore.KProtocolInfoProtocols()
	recordDiscoveredSchemes(protocols)
	out := make([]string, 0, len(protocols)+8)
	seen := make(map[string]bool, len(protocols)+8)
	for _, p := range protocols {
		lp := strings.ToLower(p)
		if excludedSchemes[lp] || seen[lp] {
			continue
		}
		seen[lp] = true
		out = append(out, lp)
	}
	for _, required := range []string{"file", "trash", "sftp", "smb", "remote", "network", "mtp", "afc", "camera", "audiocd", "kdeconnect"} {
		if !seen[required] {
			seen[required] = true
			out = append(out, required)
		}
	}
	return out
}

// IsExcludedScheme reports whether urlStr uses a scheme intentionally unsupported by scout (such as recentlyused:/).
func IsExcludedScheme(urlStr string) bool {
	u, err := url.Parse(urlStr)
	if err != nil {
		return false
	}
	return excludedSchemes[strings.ToLower(u.Scheme)]
}

func isValidScheme(scheme string) bool {
	if len(scheme) == 0 {
		return false
	}
	for i := 0; i < len(scheme); i++ {
		c := scheme[i]
		if i == 0 {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
				return false
			}
		} else {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.') {
				return false
			}
		}
	}
	return true
}

// hasURLScheme reports whether s starts with a valid RFC 3986 URI scheme
// followed by ":/" (e.g. "file:///", "trash:/", "sftp://", "mtp:/") or by ":"
// for opaque KIO device/protocol URLs (e.g. "mtp:udi=/org/kde/solid/...").
// This avoids misclassifying local paths like "~/a:/b", "./foo:/bar",
// "sub/a:/b", or relative filenames containing colons as URLs.
func hasURLScheme(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return false
	}
	scheme := s[:colon]
	if !isValidScheme(scheme) {
		return false
	}
	rest := s[colon+1:]
	if strings.HasPrefix(rest, "/") {
		return true
	}
	if rest == "" {
		return false
	}
	if strings.HasPrefix(rest, "udi=/") {
		return true
	}
	return isKnownKIOProtocol(strings.ToLower(scheme))
}

// NormalizeLocationURL turns a user-provided path or KIO URL into a canonical URL string.
// Local paths (including leading "~", relative, or absolute) become file:// URLs;
// existing KIO URLs (e.g. trash:/, sftp://...) are preserved.
// Trailing slashes on non-root paths are trimmed so URLs compare consistently.
func NormalizeLocationURL(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	if hasURLScheme(s) {
		return canonicalizeURL(s)
	}
	if s == "~" || strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if s == "~" {
				s = home
			} else {
				s = filepath.Join(home, s[2:])
			}
		}
	}
	abs, err := filepath.Abs(s)
	if err != nil {
		abs = filepath.Clean(s)
	}
	return canonicalizeURL((&url.URL{Scheme: "file", Path: abs}).String())
}

// LocalPath extracts a clean local filesystem path from a file:// URL.
// Non-local file:// URLs with a remote host return ("", false).
func LocalPath(rawURL string) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", false
	}
	if u.Path == "" {
		return "/", true
	}
	return filepath.Clean(u.Path), true
}

var pathSubDelimUnescaper = strings.NewReplacer(
	"%21", "!",
	"%27", "'",
	"%28", "(",
	"%29", ")",
	"%2A", "*",
)

// FormatURL serializes u while keeping RFC 3986 path sub-delims (! ' ( ) *)
// unescaped so paths match Qt's QUrl and KIO's KFileItem::url(). Go's net/url
// percent-encodes those five sub-delims in paths, which causes QUrl equality
// checks in KIO::CopyJob and KCoreDirLister to treat the same directory as two
// different URLs (causing renamed items to disappear until KDirWatch re-lists).
func FormatURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	cp := *u
	cp.RawPath = ""
	if cp.Path != "" {
		escaped := cp.EscapedPath()
		if raw := pathSubDelimUnescaper.Replace(escaped); raw != escaped {
			cp.RawPath = raw
		}
	}
	return cp.String()
}

func canonicalizeURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme == "file" {
		if u.Host == "" || strings.EqualFold(u.Host, "localhost") {
			u.Host = ""
			u.OmitHost = false
		}
		if u.Path == "" {
			u.Path = "/"
		} else {
			cleaned := path.Clean(u.Path)
			if !strings.HasPrefix(cleaned, "/") {
				cleaned = "/" + cleaned
			}
			u.Path = cleaned
		}
		u.RawPath = ""
		return FormatURL(u)
	}
	if len(u.Path) > 1 && strings.HasSuffix(u.Path, "/") {
		u.Path = strings.TrimRight(u.Path, "/")
		if u.Path == "" {
			u.Path = "/"
		}
		u.RawPath = ""
	}
	return FormatURL(u)
}

// ColumnKey maps a KDirModel column index to its config JSON key.
func ColumnKey(col int) string {
	switch kiowidgets.KDirModelModelColumns(col) {
	case kiowidgets.KDirModelName:
		return "name"
	case kiowidgets.KDirModelSize:
		return "size"
	case kiowidgets.KDirModelModifiedTime:
		return "modified"
	case kiowidgets.KDirModelPermissions:
		return "permissions"
	case kiowidgets.KDirModelOwner:
		return "owner"
	case kiowidgets.KDirModelGroup:
		return "group"
	case kiowidgets.KDirModelType:
		return "type"
	default:
		return "name"
	}
}

// ColumnIndex maps a config JSON column key to its KDirModel column index.
func ColumnIndex(key string) int {
	switch strings.ToLower(key) {
	case "name":
		return int(kiowidgets.KDirModelName)
	case "size":
		return int(kiowidgets.KDirModelSize)
	case "modified":
		return int(kiowidgets.KDirModelModifiedTime)
	case "permissions":
		return int(kiowidgets.KDirModelPermissions)
	case "owner":
		return int(kiowidgets.KDirModelOwner)
	case "group":
		return int(kiowidgets.KDirModelGroup)
	case "type":
		return int(kiowidgets.KDirModelType)
	default:
		return int(kiowidgets.KDirModelName)
	}
}
