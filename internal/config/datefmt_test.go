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
		{"%A %a %B %h %e %-H %k %l %-M %-S %Z %z", "Saturday Sat December Dec  5 19 19  7 8 9 UTC +0000"},
		{"%-e %-k %-l %-%", "5 19 7 %-%"},
		{"%F %T %r %R %q %-q %", "2026-12-05 19:08:09 07:08:09 PM 19:08 %q %-q %"},
		// Standard Qt/Unicode date tokens
		{"yyyy-MM-dd HH:mm:ss", "2026-12-05 19:08:09"},
		{"yyyy-MM-dd 100%", "2026-12-05 100%"},
		{"%q yyyy", "%q 2026"},
		{"dd/MM/yyyy HH:mm", "05/12/2026 19:08"},
		{"DD/MM/YYYY h:mm AP", "05/12/2026 7:08 PM"},
		{"d MMM yyyy hh:mm:ss ap", "5 Dec 2026 07:08:09 pm"},
		{"dddd ddd DDDD DDD MMMM M yy YY D H m s SS A a", "Saturday Sat Saturday Sat December 12 26 26 5 19 8 9 09 PM pm"},
		{"yyyy-MM-dd 'at' HH:mm ''", "2026-12-05 at 19:08 '"},
		{"HH 'o''clock' 'unclosed yyyy", "19 o'clock unclosed yyyy"},
	}
	for _, tc := range tests {
		if got := FormatTime(sample, tc.fmt); got != tc.want {
			t.Errorf("FormatTime(%q) = %q, want %q", tc.fmt, got, tc.want)
		}
	}

	// Single-digit month/hour and midnight/noon edge cases.
	early := time.Date(2026, time.March, 4, 7, 5, 2, 0, time.UTC)
	if got := FormatTime(early, "%-m/%-e %-k:%-M %-l %P"); got != "3/4 7:5 7 am" {
		t.Errorf("early strftime = %q", got)
	}
	midnight := time.Date(2026, time.January, 1, 0, 5, 0, 0, time.UTC)
	if got := FormatTime(midnight, "%l:%M %p"); got != "12:05 AM" {
		t.Errorf("midnight %%l = %q, want %q", got, "12:05 AM")
	}
	noon := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	if got := FormatTime(noon, "%-I:%M %p"); got != "12:00 PM" {
		t.Errorf("noon = %q, want %q", got, "12:00 PM")
	}
}

func TestMigrateLegacyDateFormat(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"02/01/2006 15:04", "%d/%m/%Y %H:%M"},
		{"2006-01-02 15:04:05", "%Y-%m-%d %H:%M:%S"},
		{"2006-1-2 3:04 PM", "%Y-%-m-%-d %-I:%M %p"},
		{"Monday, _2 January 2006 03:04 pm MST -0700", "%A, %e %B %Y %I:%M %P %Z %z"},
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
