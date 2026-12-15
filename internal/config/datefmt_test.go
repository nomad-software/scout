package config

import (
	"testing"
	"time"
)

func TestFormatTime(t *testing.T) {
	sample := time.Date(2026, time.December, 5, 19, 8, 9, 0, time.UTC)
	tests := []struct {
		fmt  string
		want string
	}{
		{"", "2026-12-05 19:08:09"},
		// Standard strftime
		{"%Y-%m-%d %H:%M:%S", "2026-12-05 19:08:09"},
		{"%Y-%m-%d %I:%M:%S %p", "2026-12-05 07:08:09 PM"},
		{"%Y-%m-%d %-I:%M %p", "2026-12-05 7:08 PM"},
		{"%d %b %Y %-I:%M %P", "05 Dec 2026 7:08 pm"},
		{"%-d/%-m/%y %H:%M %%", "5/12/26 19:08 %"},
		// Standard Qt/Unicode date tokens
		{"yyyy-MM-dd HH:mm:ss", "2026-12-05 19:08:09"},
		{"dd/MM/yyyy HH:mm", "05/12/2026 19:08"},
		{"DD/MM/YYYY h:mm AP", "05/12/2026 7:08 PM"},
		{"d MMM yyyy hh:mm:ss ap", "5 Dec 2026 07:08:09 pm"},
	}
	for _, tc := range tests {
		if got := FormatTime(sample, tc.fmt); got != tc.want {
			t.Errorf("FormatTime(%q) = %q, want %q", tc.fmt, got, tc.want)
		}
	}
}

func TestMigrateLegacyDateFormat(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"02/01/2006 15:04", "%d/%m/%Y %H:%M"},
		{"2006-01-02 15:04:05", "%Y-%m-%d %H:%M:%S"},
		{"02 Jan 2006 03:04 PM", "%d %b %Y %I:%M %p"},
		{"%Y-%m-%d %H:%M:%S", "%Y-%m-%d %H:%M:%S"},
		{"dd/MM/yyyy HH:mm", "dd/MM/yyyy HH:mm"},
	}
	for _, tc := range tests {
		if got := MigrateLegacyDateFormat(tc.in); got != tc.want {
			t.Errorf("MigrateLegacyDateFormat(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
