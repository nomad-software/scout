package config

import (
	"fmt"
	"math"
	"strconv"
)

// Size format identifiers persisted in settings.json under view.size_format.
const (
	SizeFormatIEC   = "iec"   // Binary IEC (base 1024): B, KiB, MiB, GiB, TiB, PiB, EiB
	SizeFormatSI    = "si"    // Decimal SI (base 1000): B, kB, MB, GB, TB, PB, EB
	SizeFormatJEDEC = "jedec" // Binary JEDEC (base 1024): B, KB, MB, GB, TB, PB, EB
	SizeFormatBytes = "bytes" // Exact byte count: e.g. 1,048,576 B

	DefaultSizeFormat = SizeFormatIEC
)

// SizeFormatOption describes one selectable size format in Settings.
type SizeFormatOption struct {
	Label  string
	Format string
}

// SizeFormatOptions lists the selectable size formats shown in Settings.
var SizeFormatOptions = []SizeFormatOption{
	{Label: "Binary — KiB, MiB, GiB (1024)", Format: SizeFormatIEC},
	{Label: "Decimal — kB, MB, GB (1000)", Format: SizeFormatSI},
	{Label: "JEDEC — KB, MB, GB (1024)", Format: SizeFormatJEDEC},
	{Label: "Bytes — exact (1,048,576 B)", Format: SizeFormatBytes},
}

var (
	iecSuffixes   = []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	siSuffixes    = []string{"kB", "MB", "GB", "TB", "PB", "EB"}
	jedecSuffixes = []string{"KB", "MB", "GB", "TB", "PB", "EB"}
)

// FormatSize formats a byte count using the given size format (iec, si, jedec, or bytes).
// Unknown or empty formats default to SizeFormatIEC.
func FormatSize(b uint64, format string) string {
	switch format {
	case SizeFormatSI:
		return formatScaled(b, 1000, siSuffixes)
	case SizeFormatJEDEC:
		return formatScaled(b, 1024, jedecSuffixes)
	case SizeFormatBytes:
		return formatExactBytes(b)
	default:
		return formatScaled(b, 1024, iecSuffixes)
	}
}

func formatScaled(b, unit uint64, suffixes []string) string {
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := unit, 0
	for n := b / unit; n >= unit && exp < len(suffixes)-1; n /= unit {
		div *= unit
		exp++
	}
	val := float64(b) / float64(div)
	if math.Round(val*10)/10 >= float64(unit) && exp < len(suffixes)-1 {
		val /= float64(unit)
		exp++
	}
	return fmt.Sprintf("%.1f %s", val, suffixes[exp])
}

func formatExactBytes(b uint64) string {
	s := strconv.FormatUint(b, 10)
	if len(s) <= 3 {
		return s + " B"
	}
	out := make([]byte, 0, len(s)+(len(s)-1)/3+2)
	rem := len(s) % 3
	if rem == 0 {
		rem = 3
	}
	out = append(out, s[:rem]...)
	for i := rem; i < len(s); i += 3 {
		out = append(out, ',')
		out = append(out, s[i:i+3]...)
	}
	out = append(out, ' ', 'B')
	return string(out)
}
