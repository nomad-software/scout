package config

import (
	"math"
	"testing"
)

func TestFormatSize(t *testing.T) {
	tests := []struct {
		bytes  uint64
		format string
		want   string
	}{
		// IEC (binary, base 1024)
		{0, SizeFormatIEC, "0 B"},
		{999, SizeFormatIEC, "999 B"},
		{1000, SizeFormatIEC, "1000 B"},
		{1023, SizeFormatIEC, "1023 B"},
		{1024, SizeFormatIEC, "1.0 KiB"},
		{1536, SizeFormatIEC, "1.5 KiB"},
		{1024 * 1024, SizeFormatIEC, "1.0 MiB"},
		{1024*1024 - 1, SizeFormatIEC, "1.0 MiB"},
		{1500 * 1000, SizeFormatIEC, "1.4 MiB"},
		{2 * 1024 * 1024 * 1024, SizeFormatIEC, "2.0 GiB"},
		{1 << 40, SizeFormatIEC, "1.0 TiB"},
		{1 << 50, SizeFormatIEC, "1.0 PiB"},
		{math.MaxUint64, SizeFormatIEC, "16.0 EiB"},

		// SI (decimal, base 1000)
		{0, SizeFormatSI, "0 B"},
		{999, SizeFormatSI, "999 B"},
		{1000, SizeFormatSI, "1.0 kB"},
		{1500, SizeFormatSI, "1.5 kB"},
		{999999, SizeFormatSI, "1.0 MB"},
		{1000 * 1000, SizeFormatSI, "1.0 MB"},
		{1500 * 1000, SizeFormatSI, "1.5 MB"},
		{2 * 1000 * 1000 * 1000, SizeFormatSI, "2.0 GB"},
		{1_000_000_000_000, SizeFormatSI, "1.0 TB"},
		{math.MaxUint64, SizeFormatSI, "18.4 EB"},

		// JEDEC (binary, base 1024 with KB/MB/GB labels)
		{0, SizeFormatJEDEC, "0 B"},
		{1000, SizeFormatJEDEC, "1000 B"},
		{1024, SizeFormatJEDEC, "1.0 KB"},
		{1536, SizeFormatJEDEC, "1.5 KB"},
		{1024*1024 - 1, SizeFormatJEDEC, "1.0 MB"},
		{1024 * 1024, SizeFormatJEDEC, "1.0 MB"},
		{1500 * 1000, SizeFormatJEDEC, "1.4 MB"},
		{2 * 1024 * 1024 * 1024, SizeFormatJEDEC, "2.0 GB"},
		{math.MaxUint64, SizeFormatJEDEC, "16.0 EB"},

		// Exact bytes
		{0, SizeFormatBytes, "0 B"},
		{512, SizeFormatBytes, "512 B"},
		{1000, SizeFormatBytes, "1,000 B"},
		{1024, SizeFormatBytes, "1,024 B"},
		{100000, SizeFormatBytes, "100,000 B"},
		{1048576, SizeFormatBytes, "1,048,576 B"},
		{1500000, SizeFormatBytes, "1,500,000 B"},
		{math.MaxUint64, SizeFormatBytes, "18,446,744,073,709,551,615 B"},

		// Empty / unknown falls back to IEC
		{1024 * 1024, "", "1.0 MiB"},
		{1024 * 1024, "unknown", "1.0 MiB"},
	}

	for _, tc := range tests {
		if got := FormatSize(tc.bytes, tc.format); got != tc.want {
			t.Errorf("FormatSize(%d, %q) = %q, want %q", tc.bytes, tc.format, got, tc.want)
		}
	}
}
