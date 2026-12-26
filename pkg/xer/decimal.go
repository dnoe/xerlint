package xer

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

var (
	ErrInvalidDecimal  = errors.New("invalid decimal number")
	ErrDecimalOverflow = errors.New("decimal value exceeds int64 bounds")
)

// ParseScaledInt64 parses a base-10 decimal string into a fixed-point int64 scaled by 10^scale
// (e.g. scale=4 turns "8.50" into 85000) without ever using float32/float64 arithmetic.
// Trailing digits beyond scale are rounded half-up.
func ParseScaledInt64(raw string, scale int) (int64, error) {
	if scale < 0 || scale > 9 {
		return 0, fmt.Errorf("%w: unsupported scale %d", ErrInvalidDecimal, scale)
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	neg := false
	switch s[0] {
	case '-':
		neg = true
		s = s[1:]
	case '+':
		s = s[1:]
	}
	if s == "" {
		return 0, ErrInvalidDecimal
	}
	// Allow single locale decimal comma when no dot is present (e.g. EU P6 "8,5"),
	// but strip US thousands separator when formatted as D{1,3},DDD (e.g. "1,000").
	// Reject multiple separators, scientific notation, NaN, Inf.
	if strings.IndexByte(s, '.') < 0 && strings.Count(s, ",") == 1 {
		comma := strings.IndexByte(s, ',')
		intP, fracP := s[:comma], s[comma+1:]
		allDigits := func(p string) bool {
			if p == "" {
				return false
			}
			for i := 0; i < len(p); i++ {
				if p[i] < '0' || p[i] > '9' {
					return false
				}
			}
			return true
		}
		if len(intP) >= 1 && len(intP) <= 3 && intP[0] != '0' && len(fracP) == 3 && allDigits(intP) && allDigits(fracP) {
			s = intP + fracP
		} else {
			s = intP + "." + fracP
		}
	}
	dotIdx := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if dotIdx >= 0 {
				return 0, ErrInvalidDecimal
			}
			dotIdx = i
			continue
		}
		if c < '0' || c > '9' {
			return 0, ErrInvalidDecimal
		}
	}

	intPart := s
	fracPart := ""
	if dotIdx >= 0 {
		intPart = s[:dotIdx]
		fracPart = s[dotIdx+1:]
	}
	if intPart == "" && fracPart == "" {
		return 0, ErrInvalidDecimal
	}

	var whole uint64
	for i := 0; i < len(intPart); i++ {
		d := uint64(intPart[i] - '0')
		if whole > (math.MaxInt64-d)/10 {
			return 0, ErrDecimalOverflow
		}
		whole = whole*10 + d
	}

	pow10 := uint64(1)
	for i := 0; i < scale; i++ {
		pow10 *= 10
	}
	if whole > uint64(math.MaxInt64)/pow10 {
		return 0, ErrDecimalOverflow
	}
	val := whole * pow10

	var frac uint64
	for i := 0; i < scale; i++ {
		frac *= 10
		if i < len(fracPart) {
			frac += uint64(fracPart[i] - '0')
		}
	}
	// Half-up round if extra fractional digits exist.
	if len(fracPart) > scale && fracPart[scale] >= '5' {
		frac++
	}
	if val > uint64(math.MaxInt64)-frac {
		return 0, ErrDecimalOverflow
	}
	val += frac

	if neg {
		return -int64(val), nil
	}
	return int64(val), nil
}

// FormatScaledInt64 formats an int64 scaled by 10^scale as a base-10 decimal string.
func FormatScaledInt64(v int64, scale int) string {
	if scale <= 0 {
		return fmt.Sprintf("%d", v)
	}
	if scale > 18 {
		scale = 18
	}
	neg := v < 0
	var u uint64
	if neg {
		u = uint64(-(v + 1)) + 1
	} else {
		u = uint64(v)
	}
	pow10 := uint64(1)
	for i := 0; i < scale; i++ {
		pow10 *= 10
	}
	whole := u / pow10
	frac := u % pow10
	if neg {
		return fmt.Sprintf("-%d.%0*d", whole, scale, frac)
	}
	return fmt.Sprintf("%d.%0*d", whole, scale, frac)
}

// HoursE4ToMinutes converts hours scaled by 1e4 (e.g. 8.0000h = 80000) to rounded integer minutes.
// Saturates on extreme int64 bounds instead of overflowing.
func HoursE4ToMinutes(hoursE4 int64) int64 {
	if hoursE4 == 0 {
		return 0
	}
	if hoursE4 == math.MinInt64 {
		return (math.MinInt64 / 500) * 3
	}
	// hoursE4 * 60 / 10000 = hoursE4 * 3 / 500
	neg := hoursE4 < 0
	if neg {
		hoursE4 = -hoursE4
	}
	const maxSafe = (math.MaxInt64 - 250) / 3
	var mins int64
	if hoursE4 > maxSafe {
		q, r := hoursE4/500, hoursE4%500
		if q > math.MaxInt64/3 {
			mins = math.MaxInt64
		} else {
			mins = q*3 + (r*3+250)/500
		}
	} else {
		mins = (hoursE4*3 + 250) / 500
	}
	if neg {
		return -mins
	}
	return mins
}

// MinutesToHoursE4 converts integer minutes to hours scaled by 1e4 (exact for multiples of 6 min; rounded otherwise).
// Saturates on extreme int64 bounds instead of overflowing.
func MinutesToHoursE4(mins int64) int64 {
	if mins == 0 {
		return 0
	}
	if mins == math.MinInt64 {
		return math.MinInt64
	}
	neg := mins < 0
	if neg {
		mins = -mins
	}
	const maxSafe = (math.MaxInt64 - 1) / 500
	var h int64
	if mins > maxSafe {
		h = math.MaxInt64
	} else {
		h = (mins*500 + 1) / 3
	}
	if neg {
		return -h
	}
	return h
}
