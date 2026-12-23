package config

import (
	"fmt"
	"strings"
	"time"
)

// DefaultDateFormat is the default absolute timestamp format (24-hour ISO).
const DefaultDateFormat = "%Y-%m-%d %H:%M:%S"

// DateFormatOption describes one selectable absolute date/time preset in Settings.
type DateFormatOption struct {
	Label  string
	Format string
}

// DateFormatOptions lists the built-in 24-hour and 12-hour absolute formats (never relative).
var DateFormatOptions = []DateFormatOption{
	{Label: "2026-12-15 19:45:30  (24h ISO)", Format: "%Y-%m-%d %H:%M:%S"},
	{Label: "2026-12-15 19:45  (24h ISO, no seconds)", Format: "%Y-%m-%d %H:%M"},
	{Label: "2026-12-15 07:45:30 pm  (12h ISO)", Format: "%Y-%m-%d %I:%M:%S %P"},
	{Label: "2026-12-15 7:45 pm  (12h ISO, no seconds)", Format: "%Y-%m-%d %-I:%M %P"},
	{Label: "15/12/2026 19:45:30  (24h DD/MM/YYYY)", Format: "%d/%m/%Y %H:%M:%S"},
	{Label: "15/12/2026 19:45  (24h DD/MM/YYYY)", Format: "%d/%m/%Y %H:%M"},
	{Label: "15/12/2026 7:45:30 pm  (12h DD/MM/YYYY)", Format: "%d/%m/%Y %-I:%M:%S %P"},
	{Label: "15/12/2026 7:45 pm  (12h DD/MM/YYYY)", Format: "%d/%m/%Y %-I:%M %P"},
	{Label: "15 Dec 2026 19:45:30  (24h)", Format: "%d %b %Y %H:%M:%S"},
	{Label: "15 Dec 2026 19:45  (24h)", Format: "%d %b %Y %H:%M"},
	{Label: "15 Dec 2026 7:45:30 pm  (12h)", Format: "%d %b %Y %-I:%M:%S %P"},
	{Label: "15 Dec 2026 7:45 pm  (12h)", Format: "%d %b %Y %-I:%M %P"},
	{Label: "12/15/2026 19:45:30  (24h MM/DD/YYYY)", Format: "%m/%d/%Y %H:%M:%S"},
	{Label: "12/15/2026 7:45:30 pm  (12h MM/DD/YYYY)", Format: "%m/%d/%Y %-I:%M:%S %P"},
	{Label: "12/15/2026 7:45 pm  (12h MM/DD/YYYY)", Format: "%m/%d/%Y %-I:%M %P"},
	{Label: "2026-12-15  (Date only)", Format: "%Y-%m-%d"},
}

// MigrateLegacyDateFormat upgrades any legacy Go reference-date layout saved by
// an earlier build (e.g. "02/01/2006 15:04") into standard strftime format.
func MigrateLegacyDateFormat(format string) string {
	if format == "" || hasStrftimeDirective(format) || !strings.Contains(format, "2006") {
		return format
	}
	r := strings.NewReplacer(
		"January", "%B",
		"Jan", "%b",
		"Monday", "%A",
		"Mon", "%a",
		"2006", "%Y",
		"Z07:00", "%z",
		"-0700", "%z",
		"15", "%H",
		"03", "%I",
		"04", "%M",
		"05", "%S",
		"02", "%d",
		"_2", "%e",
		"01", "%m",
		"06", "%y",
		"1", "%-m",
		"2", "%-d",
		"3", "%-I",
		"PM", "%p",
		"pm", "%P",
		"MST", "%Z",
	)
	return r.Replace(format)
}

// FormatTime formats t using standard date/time formatting (never Go magic dates):
//   - strftime format when a '%' directive is present: %Y, %y, %m, %-m, %b, %h,
//     %B, %d, %-d, %e, %-e, %a, %A, %H, %-H, %k, %-k, %I, %-I, %l, %-l,
//     %M, %-M, %S, %-S, %p, %P, %Z, %z, %F, %T, %r, %R, %%
//   - Unicode/Qt token format otherwise: yyyy/YYYY, yy/YY, MMMM, MMM, MM, M,
//     dddd, ddd, dd/DD, d/D, HH, H, hh, h, mm, m, ss/SS, s, AP/A, ap/a
func FormatTime(t time.Time, format string) string {
	if format == "" {
		format = DefaultDateFormat
	}
	if hasStrftimeDirective(format) {
		return formatStrftime(t, format)
	}
	return formatTokens(t, format)
}

func isStrftimeSpec(b byte) bool {
	switch b {
	case '%', 'Y', 'y', 'm', 'b', 'h', 'B', 'd', 'e', 'a', 'A',
		'H', 'k', 'I', 'l', 'M', 'S', 'p', 'P', 'Z', 'z', 'F', 'T', 'r', 'R':
		return true
	default:
		return false
	}
}

func hasStrftimeDirective(format string) bool {
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 >= len(format) {
			continue
		}
		j := i + 1
		if format[j] == '-' && j+1 < len(format) && format[j+1] != '%' {
			j++
		}
		if isStrftimeSpec(format[j]) {
			return true
		}
	}
	return false
}

func formatStrftime(t time.Time, format string) string {
	var b strings.Builder
	b.Grow(len(format) + 16)
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 >= len(format) {
			b.WriteByte(format[i])
			continue
		}
		i++
		noPad := false
		if format[i] == '-' && i+1 < len(format) {
			noPad = true
			i++
		}
		switch format[i] {
		case '%':
			if noPad {
				b.WriteString("%-%")
			} else {
				b.WriteByte('%')
			}
		case 'Y':
			b.WriteString(t.Format("2006"))
		case 'y':
			b.WriteString(t.Format("06"))
		case 'm':
			if noPad {
				b.WriteString(t.Format("1"))
			} else {
				b.WriteString(t.Format("01"))
			}
		case 'b', 'h':
			b.WriteString(t.Format("Jan"))
		case 'B':
			b.WriteString(t.Format("January"))
		case 'd':
			if noPad {
				b.WriteString(t.Format("2"))
			} else {
				b.WriteString(t.Format("02"))
			}
		case 'e':
			if noPad {
				b.WriteString(t.Format("2"))
			} else {
				b.WriteString(t.Format("_2"))
			}
		case 'a':
			b.WriteString(t.Format("Mon"))
		case 'A':
			b.WriteString(t.Format("Monday"))
		case 'H':
			if noPad {
				fmt.Fprintf(&b, "%d", t.Hour())
			} else {
				b.WriteString(t.Format("15"))
			}
		case 'k':
			if noPad {
				fmt.Fprintf(&b, "%d", t.Hour())
			} else {
				fmt.Fprintf(&b, "%2d", t.Hour())
			}
		case 'I':
			if noPad {
				b.WriteString(t.Format("3"))
			} else {
				b.WriteString(t.Format("03"))
			}
		case 'l':
			hr := t.Hour() % 12
			if hr == 0 {
				hr = 12
			}
			if noPad {
				fmt.Fprintf(&b, "%d", hr)
			} else {
				fmt.Fprintf(&b, "%2d", hr)
			}
		case 'M':
			if noPad {
				b.WriteString(t.Format("4"))
			} else {
				b.WriteString(t.Format("04"))
			}
		case 'S':
			if noPad {
				b.WriteString(t.Format("5"))
			} else {
				b.WriteString(t.Format("05"))
			}
		case 'p':
			b.WriteString(t.Format("PM"))
		case 'P':
			b.WriteString(t.Format("pm"))
		case 'Z':
			b.WriteString(t.Format("MST"))
		case 'z':
			b.WriteString(t.Format("-0700"))
		case 'F':
			b.WriteString(t.Format("2006-01-02"))
		case 'T':
			b.WriteString(t.Format("15:04:05"))
		case 'r':
			b.WriteString(t.Format("03:04:05 PM"))
		case 'R':
			b.WriteString(t.Format("15:04"))
		default:
			b.WriteByte('%')
			if noPad {
				b.WriteByte('-')
			}
			b.WriteByte(format[i])
		}
	}
	return b.String()
}

type tokenSpec struct {
	tok string
	fn  func(time.Time) string
}

var dateTokens = []tokenSpec{
	{"YYYY", func(t time.Time) string { return t.Format("2006") }},
	{"yyyy", func(t time.Time) string { return t.Format("2006") }},
	{"YY", func(t time.Time) string { return t.Format("06") }},
	{"yy", func(t time.Time) string { return t.Format("06") }},
	{"MMMM", func(t time.Time) string { return t.Format("January") }},
	{"MMM", func(t time.Time) string { return t.Format("Jan") }},
	{"MM", func(t time.Time) string { return t.Format("01") }},
	{"M", func(t time.Time) string { return t.Format("1") }},
	{"dddd", func(t time.Time) string { return t.Format("Monday") }},
	{"DDDD", func(t time.Time) string { return t.Format("Monday") }},
	{"ddd", func(t time.Time) string { return t.Format("Mon") }},
	{"DDD", func(t time.Time) string { return t.Format("Mon") }},
	{"dd", func(t time.Time) string { return t.Format("02") }},
	{"DD", func(t time.Time) string { return t.Format("02") }},
	{"d", func(t time.Time) string { return t.Format("2") }},
	{"D", func(t time.Time) string { return t.Format("2") }},
	{"HH", func(t time.Time) string { return t.Format("15") }},
	{"H", func(t time.Time) string { return fmt.Sprintf("%d", t.Hour()) }},
	{"hh", func(t time.Time) string { return t.Format("03") }},
	{"h", func(t time.Time) string { return t.Format("3") }},
	{"mm", func(t time.Time) string { return t.Format("04") }},
	{"m", func(t time.Time) string { return t.Format("4") }},
	{"ss", func(t time.Time) string { return t.Format("05") }},
	{"SS", func(t time.Time) string { return t.Format("05") }},
	{"s", func(t time.Time) string { return t.Format("5") }},
	{"AP", func(t time.Time) string { return t.Format("PM") }},
	{"ap", func(t time.Time) string { return t.Format("pm") }},
	{"A", func(t time.Time) string { return t.Format("PM") }},
	{"a", func(t time.Time) string { return t.Format("pm") }},
}

func formatTokens(t time.Time, format string) string {
	var b strings.Builder
	b.Grow(len(format) + 16)
	for i := 0; i < len(format); {
		if format[i] == '\'' {
			// Two consecutive quotes represent a literal single quote.
			if i+1 < len(format) && format[i+1] == '\'' {
				b.WriteByte('\'')
				i += 2
				continue
			}
			// Consume quoted literal until closing quote (handling '' escapes inside).
			i++
			for i < len(format) {
				if format[i] == '\'' {
					if i+1 < len(format) && format[i+1] == '\'' {
						b.WriteByte('\'')
						i += 2
						continue
					}
					i++
					break
				}
				b.WriteByte(format[i])
				i++
			}
			continue
		}
		matched := false
		rem := format[i:]
		for _, spec := range dateTokens {
			if strings.HasPrefix(rem, spec.tok) {
				b.WriteString(spec.fn(t))
				i += len(spec.tok)
				matched = true
				break
			}
		}
		if !matched {
			b.WriteByte(format[i])
			i++
		}
	}
	return b.String()
}
