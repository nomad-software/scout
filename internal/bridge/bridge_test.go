package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
		{"file://", "file:///"},
		{"trash:/", "trash:/"},
		{"sftp://user@host/home/", "sftp://user@host/home"},
		{"", ""},
		{"   ", ""},
	}
	for _, tc := range tests {
		got := NormalizeLocationURL(tc.in)
		if got != tc.want {
			t.Errorf("NormalizeLocationURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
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
	for _, req := range []string{"file", "trash", "sftp", "smb", "remote", "network"} {
		if !seen[req] {
			t.Errorf("SupportedSchemes missing required scheme %q", req)
		}
	}
}
