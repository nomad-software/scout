package bridge

import (
	"strings"
	"testing"
)

func TestNormalizeLocationURL(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"/tmp/hello world", "file:///tmp/hello%20world"},
		{"file:///etc/hosts", "file:///etc/hosts"},
		{"trash:/", "trash:/"},
		{"sftp://user@host/home", "sftp://user@host/home"},
		{"", ""},
	}
	for _, tc := range tests {
		got := NormalizeLocationURL(tc.in)
		if got != tc.want {
			t.Errorf("NormalizeLocationURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsExcludedScheme(t *testing.T) {
	for _, u := range []string{"recentlyused:/files", "recentdocuments:/", "timeline:/today", "baloosearch:/?query=foo"} {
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

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		in   uint64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{2 * 1024 * 1024 * 1024, "2.0 GiB"},
	}
	for _, tc := range tests {
		if got := FormatBytes(tc.in); got != tc.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tc.in, got, tc.want)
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
	if !strings.HasPrefix(NormalizeLocationURL("."), "file:///") {
		t.Errorf("relative path did not normalize to file:/// URL")
	}
}
