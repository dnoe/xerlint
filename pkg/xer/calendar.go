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
	weekMin, workdays, _, holidays, workOverrides, _ = parseCalendarDataFull(raw, dayHoursE4)
	return weekMin, workdays, holidays, workOverrides
}

func defaultShiftsForMinutes(dayMin int64) []ShiftInterval {
	if dayMin <= 0 || dayMin == 480 {
		return []ShiftInterval{{StartMin: 480, EndMin: 720}, {StartMin: 780, EndMin: 1020}}
	}
	if dayMin >= 1440 {
		return []ShiftInterval{{StartMin: 0, EndMin: 1440}}
	}
	if dayMin <= 960 {
		return []ShiftInterval{{StartMin: 480, EndMin: 480 + dayMin}}
	}
	return []ShiftInterval{{StartMin: 0, EndMin: dayMin}}
}

func parseCalendarDataFull(raw string, dayHoursE4 int64) (
	weekMin [7]int64,
	workdays [7]bool,
	weekShifts [7][]ShiftInterval,
	holidays map[string]bool,
	workOverrides map[string]bool,
	excWorkShifts map[string][]ShiftInterval,
) {
	holidays = make(map[string]bool)
	workOverrides = make(map[string]bool)
	excWorkShifts = make(map[string][]ShiftInterval)

	defaultMin := HoursE4ToMinutes(dayHoursE4)
	if defaultMin <= 0 {
		defaultMin = 480
	}

	if strings.TrimSpace(raw) == "" {
		defShifts := defaultShiftsForMinutes(defaultMin)
		// Standard Mon-Fri default
		for wd := 1; wd <= 5; wd++ {
			weekMin[wd] = defaultMin
			workdays[wd] = true
			weekShifts[wd] = defShifts
		}
		return weekMin, workdays, weekShifts, holidays, workOverrides, excWorkShifts
	}

	// Parse DaysOfWeek section: walk direct children of DaysOfWeek "(0||1()(...))" .. "(0||7()(...))"
	parsedAnyDay := false
	if section := extractSectionBlock(raw, "DaysOfWeek"); section != "" {
		for p6Day, block := range extractDirectDayBlocks(section) {
			parsedAnyDay = true
			ivs := parseShiftIntervals(block)
			mins := sumShiftIntervalMinutes(ivs)
			wdIdx := p6Day - 1 // 0=Sun..6=Sat
			weekMin[wdIdx] = mins
			workdays[wdIdx] = mins > 0
			weekShifts[wdIdx] = ivs
		}
	}

	// Fallback only if DaysOfWeek wasn't present or had no weekday entries.
	// Exception-only calendars with explicit empty DaysOfWeek blocks are preserved as-is.
	if !parsedAnyDay {
		defShifts := defaultShiftsForMinutes(defaultMin)
		for wd := 1; wd <= 5; wd++ {
			weekMin[wd] = defaultMin
			workdays[wd] = true
			weekShifts[wd] = defShifts
		}
	}

	// Parse Exceptions section: "(0||<idx>(d|<serial>)(...))"
	if excSec := extractSectionBlock(raw, "Exceptions"); excSec != "" {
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
					ivs := parseShiftIntervals(tail)
					if len(ivs) > 0 {
						workOverrides[dt] = true
						excWorkShifts[dt] = ivs
					} else {
						holidays[dt] = true
					}
				} else {
					holidays[dt] = true
				}
			}
			search = rest[end+1:]
		}
	}

	return weekMin, workdays, weekShifts, holidays, workOverrides, excWorkShifts
}

func extractSectionBlock(raw, section string) string {
	idx := -1
	offset := 0
	for offset < len(raw) {
		rel := strings.Index(raw[offset:], section)
		if rel < 0 {
			break
		}
		cand := offset + rel
		prevOK := cand == 0 || raw[cand-1] == '|' || raw[cand-1] == '('
		nextOK := cand+len(section) < len(raw) && raw[cand+len(section)] == '('
		if prevOK && nextOK {
			idx = cand
			break
		}
		offset = cand + len(section)
	}
	if idx < 0 {
		return ""
	}
	// Walk backward to the enclosing '(' of "(0||Exceptions(...)", "(0|2|Exceptions(...)", "(0|10|Exceptions(...)", etc.
	for i := idx - 1; i >= 0; i-- {
		if raw[i] == '(' {
			return extractParenBlock(raw[i:])
		}
		if raw[i] == ')' {
			break
		}
	}
	// Bare form: e.g. "Exceptions(0||0(d|46350)())" or "Exceptions()(0||0(d|46350)())"
	rest := raw[idx:]
	depth := 0
	started := false
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case '(':
			depth++
			started = true
		case ')':
			if depth == 0 {
				return rest[:i]
			}
			depth--
		}
	}
	if !started {
		return ""
	}
	return rest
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

func extractDirectDayBlocks(section string) map[int]string {
	out := make(map[int]string, 7)
	// Locate direct child weekday nodes inside:
	//   "(0||DaysOfWeek()(0||1()(...))(0||2()(...))...)"
	// or wrapped form:
	//   "(0||DaysOfWeek()((0||1()(...))(0||2()(...))...))"
	idx := strings.Index(section, "DaysOfWeek")
	if idx < 0 {
		return out
	}
	rest := section[idx+len("DaysOfWeek"):]
	// Strip the single trailing ')' closing the outer DaysOfWeek node if present.
	if section[0] == '(' && strings.HasSuffix(rest, ")") {
		rest = rest[:len(rest)-1]
	}
	// If there is an empty value "()", skip past it.
	trimmed := strings.TrimLeft(rest, " \t\r\n")
	if strings.HasPrefix(trimmed, "()") {
		rest = trimmed[2:]
	}
	// If remaining children are wrapped in a single "(...)" containing "(0||", unwrap once.
	trimmed = strings.TrimLeft(rest, " \t\r\n")
	if strings.HasPrefix(trimmed, "(") && !strings.HasPrefix(trimmed, "(0||") {
		blk := extractParenBlock(trimmed)
		if len(blk) >= 2 && strings.Contains(blk, "(0||") {
			rest = blk[1 : len(blk)-1]
		}
	}
	// Walk direct child nodes at depth 0 of rest.
	pos := 0
	for pos < len(rest) {
		rel := strings.IndexByte(rest[pos:], '(')
		if rel < 0 {
			break
		}
		abs := pos + rel
		blk := extractParenBlock(rest[abs:])
		if len(blk) == 0 {
			break
		}
		// Match "(0||<day>(" where <day> is 1..7.
		if strings.HasPrefix(blk, "(0||") && len(blk) >= 6 && blk[4] >= '1' && blk[4] <= '7' && blk[5] == '(' {
			out[int(blk[4]-'0')] = blk
		}
		pos = abs + len(blk)
	}
	return out
}

func makeShiftInterval(startMin, endMin int64) (ShiftInterval, bool) {
	if startMin < 0 || startMin > 1440 || endMin < 0 || endMin > 1440 {
		return ShiftInterval{}, false
	}
	if endMin == 1439 {
		endMin = 1440
	}
	if endMin > startMin {
		return ShiftInterval{StartMin: startMin, EndMin: endMin}, true
	}
	if endMin < startMin {
		return ShiftInterval{StartMin: startMin, EndMin: endMin + 1440}, true
	}
	if startMin == 0 {
		return ShiftInterval{StartMin: 0, EndMin: 1440}, true
	}
	return ShiftInterval{}, false
}

func normalizeShiftIntervals(ivs []ShiftInterval) []ShiftInterval {
	if len(ivs) <= 1 {
		return ivs
	}
	sort.Slice(ivs, func(i, j int) bool {
		if ivs[i].StartMin != ivs[j].StartMin {
			return ivs[i].StartMin < ivs[j].StartMin
		}
		return ivs[i].EndMin < ivs[j].EndMin
	})
	out := ivs[:0]
	for _, iv := range ivs {
		if len(out) > 0 && iv.StartMin <= out[len(out)-1].EndMin {
			if iv.EndMin > out[len(out)-1].EndMin {
				out[len(out)-1].EndMin = iv.EndMin
			}
		} else {
			out = append(out, iv)
		}
	}
	return out
}

func parseShiftIntervals(block string) []ShiftInterval {
	var ivs []ShiftInterval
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
			if ok1 && ok2 {
				if iv, ok := makeShiftInterval(startMin, endMin); ok {
					ivs = append(ivs, iv)
				}
			}
			search = rest[sEnd+1:]
			continue
		}
		startMin, ok1 := parseHHMM(inner)
		afterS := rest[sEnd+1:]
		fi := strings.Index(afterS, "(f|")
		nextS := strings.Index(afterS, "(s|")
		if fi >= 0 && (nextS < 0 || fi < nextS) {
			fRest := afterS[fi+3:]
			fEnd := strings.IndexByte(fRest, ')')
			if fEnd >= 0 {
				endMin, ok2 := parseHHMM(fRest[:fEnd])
				if ok1 && ok2 {
					if iv, ok := makeShiftInterval(startMin, endMin); ok {
						ivs = append(ivs, iv)
					}
				}
				search = fRest[fEnd+1:]
				continue
			}
		}
		search = afterS
	}
	return normalizeShiftIntervals(ivs)
}

func sumShiftIntervalMinutes(ivs []ShiftInterval) int64 {
	var total int64
	for _, iv := range ivs {
		total += iv.EndMin - iv.StartMin
	}
	if total > 1440 {
		total = 1440
	}
	return total
}

func sumShiftMinutes(block string) int64 {
	return sumShiftIntervalMinutes(parseShiftIntervals(block))
}

func parseHHMM(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return 0, false
	}
	h, err1 := strconv.ParseInt(parts[0], 10, 64)
	m, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m > 0) {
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
	doy := (153*mp+2)/5 + d - 1            // [0, 365]
	doe := yoe*365 + yoe/4 - yoe/100 + doy // [0, 146096]
	return era*146097 + doe - 719468       // relative to 1970-01-01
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

func floorDiv(a, b int64) int64 {
	q := a / b
	r := a % b
	if r != 0 && ((r < 0) != (b < 0)) {
		q--
	}
	return q
}

func civilFromDays(z int64) (y, m, d int64) {
	z += 719468
	era := z / 146097
	if z < 0 {
		era = (z - 146096) / 146097
	}
	doe := z - era*146097                                  // [0, 146096]
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365 // [0, 399]
	y = yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100) // [0, 365]
	mp := (5*doy + 2) / 153                  // [0, 11]
	d = doy - (153*mp+2)/5 + 1               // [1, 31]
	if mp < 10 {
		m = mp + 3
	} else {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return y, m, d
}

func formatEpochDayISO(day int64) string {
	y, m, d := civilFromDays(day)
	if y < 0 || y > 9999 {
		return time.Unix(day*86400, 0).UTC().Format("2006-01-02")
	}
	var buf [10]byte
	buf[0] = byte('0' + (y/1000)%10)
	buf[1] = byte('0' + (y/100)%10)
	buf[2] = byte('0' + (y/10)%10)
	buf[3] = byte('0' + y%10)
	buf[4] = '-'
	buf[5] = byte('0' + m/10)
	buf[6] = byte('0' + m%10)
	buf[7] = '-'
	buf[8] = byte('0' + d/10)
	buf[9] = byte('0' + d%10)
	return string(buf[:])
}

func sumRawIntervalMinutes(ivs []ShiftInterval) int64 {
	var total int64
	for _, iv := range ivs {
		if iv.EndMin > iv.StartMin {
			total += iv.EndMin - iv.StartMin
		}
	}
	return total
}

func intersectShifts(d int64, shifts []ShiftInterval, loAbs, hiAbs int64) int64 {
	if len(shifts) == 0 || hiAbs <= loAbs {
		return 0
	}
	base := d * 1440
	var total int64
	for _, iv := range shifts {
		a := base + iv.StartMin
		b := base + iv.EndMin
		if a < loAbs {
			a = loAbs
		}
		if b > hiAbs {
			b = hiAbs
		}
		if b > a {
			total += b - a
		}
	}
	return total
}

func (c *Calendar) weekdayShifts(wd int) []ShiftInterval {
	if c == nil {
		if wd >= int(time.Monday) && wd <= int(time.Friday) {
			return defaultShiftsForMinutes(480)
		}
		return nil
	}
	if !c.Workdays[wd] {
		return nil
	}
	if len(c.WeekShifts[wd]) > 0 {
		return c.WeekShifts[wd]
	}
	dayMin := c.WeekMinutes[wd]
	if dayMin <= 0 {
		dayMin = c.MinutesPerDay
	}
	if dayMin <= 0 {
		dayMin = 480
	}
	return defaultShiftsForMinutes(dayMin)
}

func (c *Calendar) exceptionDayShifts(key string) []ShiftInterval {
	if len(c.ExceptionWorkShifts[key]) > 0 {
		return c.ExceptionWorkShifts[key]
	}
	dayMin := c.MinutesPerDay
	if dayMin <= 0 {
		dayMin = 480
	}
	return defaultShiftsForMinutes(dayMin)
}

func (c *Calendar) shiftsForEpochDay(d int64, weekShifts [7][]ShiftInterval, hasExceptions bool) []ShiftInterval {
	if hasExceptions {
		key := formatEpochDayISO(d)
		if c.ExceptionWorkdays[key] {
			return c.exceptionDayShifts(key)
		}
		if c.ExceptionHolidays[key] {
			return nil
		}
	}
	return weekShifts[epochDayWeekday(d)]
}

func (c *Calendar) nominalMinutesPerDay() int64 {
	if c == nil {
		return 480
	}
	if c.MinutesPerDay > 0 {
		return c.MinutesPerDay
	}
	var sum, cnt int64
	for _, m := range c.WeekMinutes {
		if m > 0 {
			sum += m
			cnt++
		}
	}
	if cnt > 0 {
		return sum / cnt
	}
	return 480
}

// WorkingMinutesBetween computes exact shift-minute intersection in [start, end)
// in O(1 + |exceptions|) time using strictly int64 arithmetic, including overnight spillover.
func (c *Calendar) WorkingMinutesBetween(start, end time.Time) int64 {
	sU := start.UTC()
	eU := end.UTC()
	sAbsMin := utcEpochDay(sU)*1440 + int64(sU.Hour()*60+sU.Minute())
	eAbsMin := utcEpochDay(eU)*1440 + int64(eU.Hour()*60+eU.Minute())
	if sAbsMin == eAbsMin {
		return 0
	}
	sign := int64(1)
	if eAbsMin < sAbsMin {
		sAbsMin, eAbsMin = eAbsMin, sAbsMin
		sign = -1
	}

	var weekShifts [7][]ShiftInterval
	var weekDayMin [7]int64
	var perWeek int64
	for wd := 0; wd < 7; wd++ {
		ivs := c.weekdayShifts(wd)
		weekShifts[wd] = ivs
		m := sumRawIntervalMinutes(ivs)
		weekDayMin[wd] = m
		perWeek += m
	}
	hasExceptions := c != nil && (len(c.ExceptionWorkdays) > 0 || len(c.ExceptionHolidays) > 0)

	sDay := floorDiv(sAbsMin, 1440)
	lastDay := floorDiv(eAbsMin-1, 1440)

	if lastDay-sDay <= 2 {
		var total int64
		for d := sDay - 1; d <= lastDay; d++ {
			total += intersectShifts(d, c.shiftsForEpochDay(d, weekShifts, hasExceptions), sAbsMin, eAbsMin)
		}
		return sign * total
	}

	var total int64
	// 4 boundary days: sDay-1 (overnight spillover into sDay), sDay, lastDay-1 (spillover into lastDay), lastDay.
	total += intersectShifts(sDay-1, c.shiftsForEpochDay(sDay-1, weekShifts, hasExceptions), sAbsMin, eAbsMin)
	total += intersectShifts(sDay, c.shiftsForEpochDay(sDay, weekShifts, hasExceptions), sAbsMin, eAbsMin)
	total += intersectShifts(lastDay-1, c.shiftsForEpochDay(lastDay-1, weekShifts, hasExceptions), sAbsMin, eAbsMin)
	total += intersectShifts(lastDay, c.shiftsForEpochDay(lastDay, weekShifts, hasExceptions), sAbsMin, eAbsMin)

	// Interior days [sDay+1, lastDay-1) lie strictly inside [sAbsMin, eAbsMin) even with max 1440m overnight spillover.
	interiorStart := sDay + 1
	interiorEnd := lastDay - 1
	interiorDays := interiorEnd - interiorStart
	if interiorDays > 0 {
		fullWeeks := interiorDays / 7
		remDays := int(interiorDays % 7)
		total += fullWeeks * perWeek
		startWD := epochDayWeekday(interiorStart)
		for i := 0; i < remDays; i++ {
			total += weekDayMin[(startWD+i)%7]
		}
		if hasExceptions {
			for key, isWork := range c.ExceptionWorkdays {
				if !isWork {
					continue
				}
				d, ok := parseISODateEpochDay(key)
				if ok && d >= interiorStart && d < interiorEnd {
					total += sumRawIntervalMinutes(c.exceptionDayShifts(key)) - weekDayMin[epochDayWeekday(d)]
				}
			}
			for key, isHol := range c.ExceptionHolidays {
				if !isHol || c.ExceptionWorkdays[key] {
					continue
				}
				d, ok := parseISODateEpochDay(key)
				if ok && d >= interiorStart && d < interiorEnd {
					total -= weekDayMin[epochDayWeekday(d)]
				}
			}
		}
	}

	return sign * total
}

// WorkingDaysBetween counts working days in [start, end) by dividing WorkingMinutesBetween
// by nominal minutes per day using symmetric half-up int64 rounding in O(1 + |exceptions|) time.
func (c *Calendar) WorkingDaysBetween(start, end time.Time) int64 {
	mins := c.WorkingMinutesBetween(start, end)
	if mins == 0 {
		return 0
	}
	dayMin := c.nominalMinutesPerDay()
	sign := int64(1)
	if mins < 0 {
		sign = -1
		mins = -mins
	}
	return sign * ((mins + dayMin/2) / dayMin)
}
