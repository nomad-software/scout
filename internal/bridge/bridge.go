package bridge

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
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

// SupportedSchemes returns all known KIO protocols except recent/search schemes.
// Passing this to KFilePlacesModel.SetSupportedSchemes hides Recent entries in
// memory without mutating KDE's shared user-places.xbel file.
func SupportedSchemes() []string {
	protocols := kiocore.KProtocolInfoProtocols()
	out := make([]string, 0, len(protocols)+4)
	seen := make(map[string]bool, len(protocols)+4)
	for _, p := range protocols {
		lp := strings.ToLower(p)
		if excludedSchemes[lp] || seen[lp] {
			continue
		}
		seen[lp] = true
		out = append(out, lp)
	}
	for _, required := range []string{"file", "trash", "sftp", "smb", "remote", "network"} {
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

// hasURLScheme reports whether s starts with a valid RFC 3986 URI scheme
// followed by ":/" (e.g. "file:///", "trash:/", "sftp://"). This avoids
// misclassifying local paths like "~/a:/b" or "./foo:/bar" as URLs.
func hasURLScheme(s string) bool {
	idx := strings.Index(s, ":/")
	if idx <= 0 {
		return false
	}
	for i := 0; i < idx; i++ {
		c := s[i]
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
		return u.String()
	}
	if len(u.Path) > 1 && strings.HasSuffix(u.Path, "/") {
		u.Path = strings.TrimRight(u.Path, "/")
		if u.Path == "" {
			u.Path = "/"
		}
		u.RawPath = ""
	}
	return u.String()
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
