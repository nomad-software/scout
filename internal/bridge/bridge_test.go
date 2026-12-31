package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nomad-software/gokio"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
)

func TestMain(m *testing.M) {
	qutetest.TestMain(m)
}

func TestNormalizeLocationURL(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"/tmp/hello world", "file:///tmp/hello%20world"},
		{"/tmp/trailing/", "file:///tmp/trailing"},
		{"/", "file:///"},
		{"file:///etc/hosts", "file:///etc/hosts"},
		{"file:///etc/hosts/", "file:///etc/hosts"},
		{"file:///tmp/my dir/", "file:///tmp/my%20dir"},
		{"file:///tmp/my dir", "file:///tmp/my%20dir"},
		{"/tmp/dir (1)/gary's! *files*", "file:///tmp/dir%20(1)/gary's!%20*files*"},
		{"file:///tmp/dir%20%281%29/gary%27s%21%20%2Afiles%2A/", "file:///tmp/dir%20(1)/gary's!%20*files*"},
		{"/tmp/literal%28pct%29", "file:///tmp/literal%2528pct%2529"},
		{"file://", "file:///"},
		{"file:/tmp/dir", "file:///tmp/dir"},
		{"file://localhost/tmp/dir/", "file:///tmp/dir"},
		{"file:///tmp/a//b/../c/", "file:///tmp/a/c"},
		{"trash:/", "trash:/"},
		{"TRASH:/", "trash:/"},
		{"sftp://user@host/home/", "sftp://user@host/home"},
		{"sftp://user@host/my dir", "sftp://user@host/my%20dir"},
		{"SFTP://user@host/my%20dir/", "sftp://user@host/my%20dir"},
		{"mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1", "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1"},
		{"MTP:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1", "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1"},
		{"mtp:host=Pixel_8", "mtp:host=Pixel_8"},
		{"mtp:/", "mtp:/"},
		{"mtp:/Pixel 8/", "mtp:/Pixel%208"},
		{"mtp:/Pixel 8/Internal shared storage/", "mtp:/Pixel%208/Internal%20shared%20storage"},
		{"afc://00008110-1234/DCIM/", "afc://00008110-1234/DCIM"},
		{"camera:/", "camera:/"},
		{"audiocd:/?device=/dev/sr0", "audiocd:/?device=/dev/sr0"},
		{"customusb:udi=/org/kde/solid/udev/sys/devices/usb1/1-2", "customusb:udi=/org/kde/solid/udev/sys/devices/usb1/1-2"},
		{"", ""},
		{"   ", ""},
	}
	for _, tc := range tests {
		got := NormalizeLocationURL(tc.in)
		if got != tc.want {
			t.Errorf("NormalizeLocationURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Relative and ~/ paths containing ":/" must NOT be misclassified as URL schemes.
	if got := NormalizeLocationURL("./foo:/bar"); !strings.HasPrefix(got, "file:///") || !strings.HasSuffix(got, "/foo:/bar") {
		t.Errorf("NormalizeLocationURL(./foo:/bar) = %q, want file:///.../foo:/bar", got)
	}
	if got := NormalizeLocationURL("sub/a:/b"); !strings.HasPrefix(got, "file:///") || !strings.HasSuffix(got, "/sub/a:/b") {
		t.Errorf("NormalizeLocationURL(sub/a:/b) = %q, want file:///.../sub/a:/b", got)
	}
	// Relative filenames with colons whose prefix is not a known KIO protocol stay local paths.
	if got := NormalizeLocationURL("notes:2026"); !strings.HasPrefix(got, "file:///") || !strings.HasSuffix(got, "/notes:2026") {
		t.Errorf("NormalizeLocationURL(notes:2026) = %q, want file:///.../notes:2026", got)
	}
	if got := NormalizeLocationURL("file:1"); !strings.HasPrefix(got, "file:///") || !strings.HasSuffix(got, "/file:1") {
		t.Errorf("NormalizeLocationURL(file:1) = %q, want file:///.../file:1", got)
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		wantHome := NormalizeLocationURL(home)
		if got := NormalizeLocationURL("~"); got != wantHome {
			t.Errorf("NormalizeLocationURL(~) = %q, want %q", got, wantHome)
		}
		wantSub := NormalizeLocationURL(filepath.Join(home, "Documents"))
		if got := NormalizeLocationURL("~/Documents"); got != wantSub {
			t.Errorf("NormalizeLocationURL(~/Documents) = %q, want %q", got, wantSub)
		}
		wantColon := NormalizeLocationURL(filepath.Join(home, "a:/b"))
		if got := NormalizeLocationURL("~/a:/b"); got != wantColon {
			t.Errorf("NormalizeLocationURL(~/a:/b) = %q, want %q", got, wantColon)
		}
	}
}

func TestLocalPath(t *testing.T) {
	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"file:///home/gary/src", "/home/gary/src", true},
		{"file:///tmp/hello%20world", "/tmp/hello world", true},
		{"file:///", "/", true},
		{"file://", "/", true},
		{"file://localhost/tmp/dir", "/tmp/dir", true},
		{"file://LOCALHOST/tmp/dir", "/tmp/dir", true},
		{"file://otherhost/tmp/dir", "", false},
		{"trash:/", "", false},
		{"sftp://host/dir", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		got, ok := LocalPath(tc.in)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("LocalPath(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestIsExcludedScheme(t *testing.T) {
	for _, u := range []string{"recentlyused:/files", "recentdocuments:/", "timeline:/today", "baloosearch:/?query=foo", "tags:/work", "search:/foo"} {
		if !IsExcludedScheme(u) {
			t.Errorf("IsExcludedScheme(%q) = false, want true", u)
		}
	}
	for _, u := range []string{"file:///home", "trash:/", "sftp://example/dir"} {
		if IsExcludedScheme(u) {
			t.Errorf("IsExcludedScheme(%q) = true, want false", u)
		}
	}
}

func TestColumnMappingRoundTrip(t *testing.T) {
	keys := []string{"name", "size", "modified", "permissions", "owner", "group", "type"}
	for _, k := range keys {
		idx := ColumnIndex(k)
		if got := ColumnKey(idx); got != k {
			t.Errorf("ColumnKey(ColumnIndex(%q)) = %q", k, got)
		}
	}
	if got := ColumnKey(999); got != "name" {
		t.Errorf("ColumnKey(999) = %q, want name", got)
	}
	if got := ColumnIndex("unknown"); got != ColumnIndex("name") {
		t.Errorf("ColumnIndex(unknown) = %d, want %d", got, ColumnIndex("name"))
	}
	if !strings.HasPrefix(NormalizeLocationURL("."), "file:///") {
		t.Errorf("relative path did not normalize to file:/// URL")
	}
}

func TestSupportedSchemesExcludesRecentAndIncludesRequired(t *testing.T) {
	qutetest.Run(t, func() {
		gokio.Attach()
		schemes := SupportedSchemes()
		seen := make(map[string]bool, len(schemes))
		for _, s := range schemes {
			if excludedSchemes[s] {
				t.Errorf("SupportedSchemes returned excluded scheme %q", s)
			}
			if seen[s] {
				t.Errorf("SupportedSchemes returned duplicate scheme %q", s)
			}
			seen[s] = true
		}
		for _, req := range []string{"file", "trash", "sftp", "smb", "remote", "network", "mtp", "afc", "camera", "audiocd", "kdeconnect"} {
			if !seen[req] {
				t.Errorf("SupportedSchemes missing required scheme %q", req)
			}
		}
	})
}

func TestBridgePointerWrappersAndEdgeCases(t *testing.T) {
	if got := FormatURL(nil); got != "" {
		t.Errorf("FormatURL(nil) = %q, want empty", got)
	}
	if IsExcludedScheme("://invalid-url") {
		t.Errorf("IsExcludedScheme(invalid) = true, want false")
	}
	if isValidScheme("") || isValidScheme("1abc") || isValidScheme("ab_cd") {
		t.Errorf("isValidScheme accepted invalid scheme")
	}
	if !isValidScheme("a+b-c.1") {
		t.Errorf("isValidScheme rejected valid RFC3986 scheme")
	}
	if hasURLScheme("abc:") {
		t.Errorf("hasURLScheme('abc:') = true, want false")
	}
	if got := canonicalizeURL("://bad\x7furl"); got != "://bad\x7furl" {
		t.Errorf("canonicalizeURL(unparseable) = %q", got)
	}
	if got := canonicalizeURL("file://localhost"); got != "file:///" {
		t.Errorf("canonicalizeURL(file://localhost) = %q, want file:///", got)
	}
	if got := canonicalizeURL("sftp://host///"); got != "sftp://host/" {
		t.Errorf("canonicalizeURL(sftp://host///) = %q, want sftp://host/", got)
	}
	if got := NormalizeLocationURL("file:relative"); !strings.HasPrefix(got, "file:///") {
		t.Errorf("NormalizeLocationURL('file:relative') = %q, want file:///...", got)
	}

	recordDiscoveredSchemes([]string{"", "file", "mycustomproto"})
	if !isKnownKIOProtocol("mycustomproto") {
		t.Errorf("expected discovered protocol mycustomproto to be recognized")
	}
	if isKnownKIOProtocol("file") {
		t.Errorf("file must not be recorded as opaque KIO protocol")
	}

	qutetest.Run(t, func() {
		w := qtwidgets.NewQWidget(nil)
		defer w.Delete()
		if bw := Widget(w.Ptr()); bw == nil || bw.Ptr() != w.Ptr() {
			t.Errorf("Widget wrapper mismatch")
		}

		proxy := qtcore.NewQSortFilterProxyModel(nil)
		defer proxy.Delete()
		if bm := Model(proxy.Ptr()); bm == nil || bm.Ptr() != proxy.Ptr() {
			t.Errorf("Model wrapper mismatch")
		}
		if bp := SortFilterProxy(proxy.Ptr()); bp == nil || bp.Ptr() != proxy.Ptr() {
			t.Errorf("SortFilterProxy wrapper mismatch")
		}
	})
}
