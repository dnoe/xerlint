package xer

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// cp1252Map maps Windows-1252 bytes 0x80..0x9F to Unicode code points.
var cp1252Map = [32]rune{
	0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD,
	0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178,
}

// cp1252Latin1Fallback maps 0xA0..0xFF 1-to-1 to Unicode Latin-1 when bytes are non-UTF-8.
func StripBOM(b []byte) ([]byte, bool) {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:], true
	}
	return b, false
}

func HasUTF16BOM(b []byte) bool {
	if len(b) < 2 {
		return false
	}
	return (b[0] == 0xFF && b[1] == 0xFE) || (b[0] == 0xFE && b[1] == 0xFF)
}

// ScanAndRepairEncoding detects invalid UTF-8 / Windows-1252 bytes (common in older P6 exports)
// and repairs them cleanly to UTF-8 when repair is true.
func ScanAndRepairEncoding(raw []byte, repair bool) ([]byte, []Diagnostic, bool, []string) {
	if utf8.Valid(raw) {
		return raw, nil, false, nil
	}
	var diags []Diagnostic
	diags = append(diags, Diagnostic{
		Severity: SeverityWarning,
		Code:     "WARN_CP1252_ENCODING",
		Message:  "input contains non-UTF-8 Windows-1252/Latin-1 bytes (common in Primavera P6 exports); pass --repair mojibake to normalize to UTF-8",
	})
	if !repair {
		// Still decode non-UTF-8 lines losslessly into valid UTF-8 for internal parsing if needed,
		// while reporting the encoding warning.
		return decodeCP1252(raw), diags, true, nil
	}
	return decodeCP1252(raw), diags, true, []string{"repaired Windows-1252/Latin-1 bytes to UTF-8"}
}

func decodeCP1252(raw []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(raw) + 64)
	for i := 0; i < len(raw); {
		if raw[i] < 0x80 {
			out.WriteByte(raw[i])
			i++
			continue
		}
		r, width := utf8.DecodeRune(raw[i:])
		if r != utf8.RuneError || width > 1 {
			out.Write(raw[i : i+width])
			i += width
			continue
		}
		b := raw[i]
		if b >= 0x80 && b <= 0x9F {
			mapped := cp1252Map[b-0x80]
			if mapped == 0xFFFD {
				out.WriteByte(' ')
			} else {
				out.WriteRune(mapped)
			}
		} else {
			out.WriteRune(rune(b))
		}
		i++
	}
	return out.Bytes()
}

// DecodeP6Cell decodes Primavera P6's escaped newline markers (\x7f\x7f or \x7f) inside %R fields.
func DecodeP6Cell(s string) string {
	if strings.IndexByte(s, 0x7f) < 0 {
		return s
	}
	s = strings.ReplaceAll(s, "\x7f\x7f", "\n")
	return strings.ReplaceAll(s, "\x7f", "\n")
}

// EncodeP6Cell escapes newlines/tabs/CRs safely for P6 %R serialization.
func EncodeP6Cell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\x7f\x7f")
	s = strings.ReplaceAll(s, "\n", "\x7f\x7f")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\t", " ")
	return s
}
