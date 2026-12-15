package bridge

import (
	"fmt"
	"net/url"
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
// virtual folders that fml intentionally does not support.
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

// IsExcludedScheme reports whether urlStr uses a scheme intentionally unsupported by fml (such as recentlyused:/).
func IsExcludedScheme(urlStr string) bool {
	u, err := url.Parse(urlStr)
	if err != nil {
		return false
	}
	return excludedSchemes[strings.ToLower(u.Scheme)]
}

// NormalizeLocationURL turns a user-provided path or KIO URL into a canonical URL string.
// Local paths (relative or absolute) become file:// URLs; existing KIO URLs (e.g. trash:/, sftp://...) are preserved.
// Trailing slashes on non-root paths are trimmed so URLs compare consistently.
func NormalizeLocationURL(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	if strings.Contains(s, ":/") && !strings.HasPrefix(s, "/") {
		return trimTrailingPathSlash(s)
	}
	abs, err := filepath.Abs(s)
	if err != nil {
		abs = filepath.Clean(s)
	}
	return trimTrailingPathSlash((&url.URL{Scheme: "file", Path: abs}).String())
}

func trimTrailingPathSlash(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	if len(u.Path) > 1 && strings.HasSuffix(u.Path, "/") {
		u.Path = strings.TrimRight(u.Path, "/")
		if u.Path == "" {
			u.Path = "/"
		}
		return u.String()
	}
	return rawURL
}

// URLForIndex extracts the KIO URL for a single QModelIndex from a QAbstractItemModel
// (typically KDirSortFilterProxyModel wrapping KDirModel).
func URLForIndex(model *qtcore.QAbstractItemModel, idx *qtcore.QModelIndex) string {
	if model == nil || idx == nil || !idx.IsValid() {
		return ""
	}
	col0 := idx
	if idx.Column() != 0 {
		col0 = idx.SiblingAtColumn(0)
	}
	md := model.MimeData([]*qtcore.QModelIndex{col0})
	if md == nil {
		return ""
	}
	defer md.DeleteLater()
	urls := md.Urls()
	if len(urls) == 0 {
		return ""
	}
	return urls[0].ToString()
}

// URLsForIndexes extracts the KIO URLs for a slice of QModelIndexes.
func URLsForIndexes(model *qtcore.QAbstractItemModel, indexes []*qtcore.QModelIndex) []string {
	if model == nil || len(indexes) == 0 {
		return nil
	}
	col0 := make([]*qtcore.QModelIndex, 0, len(indexes))
	for _, idx := range indexes {
		if idx == nil || !idx.IsValid() {
			continue
		}
		if idx.Column() != 0 {
			col0 = append(col0, idx.SiblingAtColumn(0))
		} else {
			col0 = append(col0, idx)
		}
	}
	if len(col0) == 0 {
		return nil
	}
	md := model.MimeData(col0)
	if md == nil {
		return nil
	}
	defer md.DeleteLater()
	urls := md.Urls()
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if s := u.ToString(); s != "" {
			out = append(out, s)
		}
	}
	return out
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

// FormatBytes formats a byte count using binary IEC units (B, KiB, MiB, GiB, TiB).
func FormatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	suffixes := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	return fmt.Sprintf("%.1f %s", float64(b)/float64(div), suffixes[exp])
}
