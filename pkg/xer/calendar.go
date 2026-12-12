package xer

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// ParseCalendarData parses P6's clndr_data S-expression string into weekday working minutes
// and holiday/exception dates. P6 stores weekdays 1=Sunday .. 7=Saturday and exceptions as
// Excel serial day offsets relative to 1899-12-30.
func ParseCalendarData(raw string, dayHoursE4 int64) (weekMin [7]int64, workdays [7]bool, holidays map[string]bool, workOverrides map[string]bool) {
	holidays = make(map[string]bool)
	workOverrides = make(map[string]bool)

	defaultMin := HoursE4ToMinutes(dayHoursE4)
	if defaultMin <= 0 {
		defaultMin = 480
	}

	if strings.TrimSpace(raw) == "" {
		// Standard Mon-Fri default
		for wd := 1; wd <= 5; wd++ {
			weekMin[wd] = defaultMin
			workdays[wd] = true
		}
		return weekMin, workdays, holidays, workOverrides
	}

	// Parse DaysOfWeek section: look for "(0||1(" .. "(0||7("
	if dowIdx := strings.Index(raw, "DaysOfWeek"); dowIdx >= 0 {
		section := raw[dowIdx:]
		if excIdx := strings.Index(section, "Exceptions"); excIdx >= 0 {
			section = section[:excIdx]
		}
		for p6Day := 1; p6Day <= 7; p6Day++ {
			marker := "(0||" + strconv.Itoa(p6Day) + "("
			pos := strings.Index(section, marker)
			if pos < 0 {
				continue
			}
			block := extractParenBlock(section[pos:])
			mins := sumShiftMinutes(block)
			wdIdx := p6Day - 1 // 0=Sun..6=Sat
			weekMin[wdIdx] = mins
			workdays[wdIdx] = mins > 0
		}
	}

	// Fallback if DaysOfWeek wasn't present or yielded zero working days.
	anyWorkday := false
	for _, w := range workdays {
		if w {
			anyWorkday = true
			break
		}
	}
	if !anyWorkday {
		for wd := 1; wd <= 5; wd++ {
			weekMin[wd] = defaultMin
			workdays[wd] = true
		}
	}

	// Parse Exceptions section: "(0||<idx>(d|<serial>)(...))"
	if excIdx := strings.Index(raw, "Exceptions"); excIdx >= 0 {
		start := excIdx - 4
		if start < 0 {
			start = 0
		}
		excSec := extractParenBlock(raw[start:])
		if excSec == "" {
			excSec = raw[excIdx:]
		}
		// Scan for "(d|<digits>)" tokens.
		search := excSec
		for {
			di := strings.Index(search, "(d|")
			if di < 0 {
				break
			}
			rest := search[di+3:]
			end := strings.IndexByte(rest, ')')
			if end < 0 {
				break
			}
			serialStr := strings.TrimSpace(rest[:end])
			serial, err := strconv.Atoi(serialStr)
			if err == nil && serial > 1000 && serial < 200000 {
				dt := excelSerialToDate(serial).Format("2006-01-02")
				// Look ahead in the surrounding entry for shift intervals "(s|"
				// An exception with no "(s|" before the next "(d|" is a holiday.
				tail := rest[end+1:]
				nextD := strings.Index(tail, "(d|")
				if nextD >= 0 {
					tail = tail[:nextD]
				}
				if strings.Contains(tail, "(s|") {
					workOverrides[dt] = true
				} else {
					holidays[dt] = true
				}
			}
			search = rest[end+1:]
		}
	}

	return weekMin, workdays, holidays, workOverrides
}

func extractParenBlock(s string) string {
	start := strings.IndexByte(s, '(')
	if start < 0 {
		return ""
	}
	depth := 0
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return s[start:]
}

func sumShiftMinutes(block string) int64 {
	var total int64
	search := block
	for {
		si := strings.Index(search, "(s|")
		if si < 0 {
			break
		}
		rest := search[si+3:]
		sEnd := strings.IndexByte(rest, ')')
		if sEnd < 0 {
			break
		}
		inner := rest[:sEnd]
		if fBar := strings.Index(inner, "|f|"); fBar >= 0 {
			startMin, ok1 := parseHHMM(inner[:fBar])
			finishStr := inner[fBar+3:]
			if extra := strings.IndexByte(finishStr, '|'); extra >= 0 {
				finishStr = finishStr[:extra]
			}
			endMin, ok2 := parseHHMM(finishStr)
			if ok1 && ok2 && endMin > startMin {
				total += endMin - startMin
			}
			search = rest[sEnd+1:]
			continue
		}
		startMin, ok1 := parseHHMM(inner)
		afterS := rest[sEnd+1:]
		fi := strings.Index(afterS, "(f|")
		if fi >= 0 {
			fRest := afterS[fi+3:]
			fEnd := strings.IndexByte(fRest, ')')
			if fEnd >= 0 {
				endMin, ok2 := parseHHMM(fRest[:fEnd])
				if ok1 && ok2 && endMin > startMin {
					total += endMin - startMin
				}
				search = fRest[fEnd+1:]
				continue
			}
		}
		search = afterS
	}
	return total
}

func parseHHMM(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return 0, false
	}
	h, err1 := strconv.ParseInt(parts[0], 10, 64)
	m, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func excelSerialToDate(serial int) time.Time {
	return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, serial)
}

// SortedHolidays returns deterministic sorted YYYY-MM-DD holiday list.
func SortedHolidays(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// IsWorkingDay evaluates whether date t is a working day under calendar c (falls back to Mon-Fri if c is nil).
func (c *Calendar) IsWorkingDay(t time.Time) bool {
	key := t.UTC().Format("2006-01-02")
	if c == nil {
		wd := t.UTC().Weekday()
		return wd >= time.Monday && wd <= time.Friday
	}
	if c.ExceptionWorkdays[key] {
		return true
	}
	if c.ExceptionHolidays[key] {
		return false
	}
	return c.Workdays[int(t.UTC().Weekday())]
}

// daysFromCivil converts a Gregorian civil date (year, 1..12, 1..31) to days since 1970-01-01.
func daysFromCivil(y, m, d int64) int64 {
	if m <= 2 {
		y--
	}
	era := y / 400
	if y < 0 {
		era = (y - 399) / 400
	}
	yoe := y - era*400 // [0, 399]
	var mp int64
	if m > 2 {
		mp = m - 3
	} else {
		mp = m + 9
	}
	doy := (153*mp+2)/5 + d - 1                                   // [0, 365]
	doe := yoe*365 + yoe/4 - yoe/100 + doy                         // [0, 146096]
	return era*146097 + doe - 719468                               // relative to 1970-01-01
}

func utcEpochDay(t time.Time) int64 {
	y, m, d := t.UTC().Date()
	return daysFromCivil(int64(y), int64(m), int64(d))
}

func epochDayWeekday(day int64) int {
	// 1970-01-01 was Thursday (4)
	w := (day + 4) % 7
	if w < 0 {
		w += 7
	}
	return int(w)
}

func parseISODateEpochDay(s string) (int64, bool) {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return 0, false
	}
	var y, m, d int64
	for i := 0; i < 4; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		y = y*10 + int64(c-'0')
	}
	for i := 5; i < 7; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		m = m*10 + int64(c-'0')
	}
	for i := 8; i < 10; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d = d*10 + int64(c-'0')
	}
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, false
	}
	maxD := int64(31)
	switch m {
	case 4, 6, 9, 11:
		maxD = 30
	case 2:
		if (y%4 == 0 && y%100 != 0) || (y%400 == 0) {
			maxD = 29
		} else {
			maxD = 28
		}
	}
	if d > maxD {
		return 0, false
	}
	return daysFromCivil(y, m, d), true
}

// WorkingDaysBetween counts working days in [start, end) using calendar c (Mon-Fri fallback) in O(1 + |exceptions|) time.
func (c *Calendar) WorkingDaysBetween(start, end time.Time) int64 {
	sDay := utcEpochDay(start)
	eDay := utcEpochDay(end)
	if sDay == eDay {
		return 0
	}
	sign := int64(1)
	if eDay < sDay {
		sDay, eDay = eDay, sDay
		sign = -1
	}

	var workdays [7]bool
	if c == nil {
		for wd := int(time.Monday); wd <= int(time.Friday); wd++ {
			workdays[wd] = true
		}
	} else {
		workdays = c.Workdays
	}

	var perWeek int64
	for _, w := range workdays {
		if w {
			perWeek++
		}
	}

	totalDays := eDay - sDay
	fullWeeks := totalDays / 7
	remDays := int(totalDays % 7)
	count := fullWeeks * perWeek
	startWD := epochDayWeekday(sDay)
	for i := 0; i < remDays; i++ {
		if workdays[(startWD+i)%7] {
			count++
		}
	}

	if c != nil {
		for key, isWork := range c.ExceptionWorkdays {
			if !isWork {
				continue
			}
			d, ok := parseISODateEpochDay(key)
			if ok && d >= sDay && d < eDay && !workdays[epochDayWeekday(d)] {
				count++
			}
		}
		for key, isHol := range c.ExceptionHolidays {
			if !isHol || c.ExceptionWorkdays[key] {
				continue
			}
			d, ok := parseISODateEpochDay(key)
			if ok && d >= sDay && d < eDay && workdays[epochDayWeekday(d)] {
				count--
			}
		}
	}
	return sign * count
}
