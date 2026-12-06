package assistant

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Dates are resolved in Go, never by the model (CA-3): the model copies the
// expression ("martes", "pasado mañana", "3 de marzo") and these rules turn
// it into a day of the household, from today in its timezone. The fixed
// rules are documented in docs/modules/assistant.md.
//
// A day is a civil date held as 00:00 UTC of that date (like calendar.Day):
// the target Services convert local day and time to UTC with the
// household's timezone when saving.

// civil is the day y-m-d (out-of-range values are normalized).
func civil(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// todayIn is the household's day at instant now.
func todayIn(now time.Time, loc *time.Location) time.Time {
	y, m, d := now.In(loc).Date()
	return civil(y, m, d)
}

// dayString is "YYYY-MM-DD".
func dayString(d time.Time) string { return d.Format(time.DateOnly) }

// isoWeekday is 1 (Monday) … 7 (Sunday).
func isoWeekday(w time.Weekday) int { return (int(w)+6)%7 + 1 }

// Folded Spanish weekday names (also the plurals that differ) and the ids
// of the chores weekdays field.
var (
	weekdayWords = map[string]time.Weekday{
		"lunes": time.Monday, "martes": time.Tuesday, "miercoles": time.Wednesday, "jueves": time.Thursday,
		"viernes": time.Friday, "sabado": time.Saturday, "sabados": time.Saturday, "domingo": time.Sunday, "domingos": time.Sunday,
	}
	weekdayIDs = map[time.Weekday]string{
		time.Monday: "mon", time.Tuesday: "tue", time.Wednesday: "wed", time.Thursday: "thu",
		time.Friday: "fri", time.Saturday: "sat", time.Sunday: "sun",
	}
	monthWords = map[string]time.Month{
		"enero": time.January, "febrero": time.February, "marzo": time.March, "abril": time.April,
		"mayo": time.May, "junio": time.June, "julio": time.July, "agosto": time.August,
		"septiembre": time.September, "setiembre": time.September, "octubre": time.October,
		"noviembre": time.November, "diciembre": time.December,
	}
)

var (
	monthDayPattern = regexp.MustCompile(`^(?:dia )?(\d{1,2}) (?:de )?([a-z]+)(?: (?:de|del) (?:ano )?(\d{4}))?$`)
	dayOnlyPattern  = regexp.MustCompile(`^(?:dia )?(\d{1,2})$`)
	isoPattern      = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	slashPattern    = regexp.MustCompile(`^(\d{1,2})[/-](\d{1,2})(?:[/-](\d{2}|\d{4}))?$`)
	franjaWords     = map[string]bool{"manana": true, "tarde": true, "noche": true, "mediodia": true}
)

// resolveDay turns a day expression into a day, from today:
//
//   - "hoy", "esta tarde/noche/mañana", "este mediodía" → today;
//     "mañana" → +1; "pasado mañana" → +2.
//   - A weekday ("martes", "el próximo martes", "el martes que viene") → the
//     next one strictly after today: said on a Tuesday it is the Tuesday of
//     next week (D8). "el martes de la semana que viene" → the Tuesday of
//     next week (Monday to Sunday).
//   - "fin de semana", "finde" → today if it is Saturday or Sunday, else the
//     next Saturday.
//   - "día 15", "el 15" → the next day 15 from today (today included), in
//     the first month that has it.
//   - "3 de marzo" → this year, or the next one if it already passed
//     (today included); "29 de febrero" → the next leap year. With a year,
//     or ISO / "3/3/2027": that date, unless it already passed.
//
// Anything else is not resolved (false): the card asks for the day.
func resolveDay(expr string, today time.Time) (time.Time, bool) {
	if d, ok := numericDate(strings.TrimSpace(expr), today); ok {
		return d, true
	}
	e := dropLeading(fold(expr), "el", "la", "para", "a", "de")
	words := strings.Fields(e)
	if len(words) == 0 {
		return time.Time{}, false
	}
	switch {
	case containsWord(words, "hoy"),
		(words[0] == "esta" || words[0] == "este") && len(words) > 1 && franjaWords[words[1]]:
		return today, true
	case strings.HasPrefix(e, "pasado manana"), strings.HasPrefix(e, "pasao manana"):
		return today.AddDate(0, 0, 2), true
	case words[0] == "manana":
		return today.AddDate(0, 0, 1), true
	case containsWord(words, "finde"), strings.Contains(e, "fin de semana"):
		switch today.Weekday() {
		case time.Saturday, time.Sunday:
			return today, true
		}
		return nextWeekday(today, time.Saturday), true
	}
	var found []time.Weekday
	for _, w := range words {
		if wd, ok := weekdayWords[w]; ok {
			found = append(found, wd)
		}
	}
	if len(found) == 1 {
		if strings.Contains(e, "semana que viene") || strings.Contains(e, "proxima semana") ||
			strings.Contains(e, "semana proxima") || strings.Contains(e, "siguiente semana") {
			monday := today.AddDate(0, 0, 8-isoWeekday(today.Weekday()))
			return monday.AddDate(0, 0, isoWeekday(found[0])-1), true
		}
		return nextWeekday(today, found[0]), true
	}
	if len(found) > 1 {
		return time.Time{}, false
	}
	e = dropLeading(e, "este", "proximo", "el")
	if m := monthDayPattern.FindStringSubmatch(e); m != nil {
		month, ok := monthWords[m[2]]
		if !ok {
			return time.Time{}, false
		}
		day, _ := strconv.Atoi(m[1])
		if m[3] != "" {
			year, _ := strconv.Atoi(m[3])
			return exactDate(year, month, day, today)
		}
		return nextMonthDay(month, day, today)
	}
	if m := dayOnlyPattern.FindStringSubmatch(e); m != nil {
		day, _ := strconv.Atoi(m[1])
		return nextDayOfMonth(day, today)
	}
	return time.Time{}, false
}

// numericDate reads "2027-03-14", "14/3" or "14/3/2027".
func numericDate(s string, today time.Time) (time.Time, bool) {
	if m := isoPattern.FindStringSubmatch(s); m != nil {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		return exactDate(y, time.Month(mo), d, today)
	}
	if m := slashPattern.FindStringSubmatch(s); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		if mo < 1 || mo > 12 {
			return time.Time{}, false
		}
		if m[3] == "" {
			return nextMonthDay(time.Month(mo), d, today)
		}
		y, _ := strconv.Atoi(m[3])
		if y < 100 {
			y += 2000
		}
		return exactDate(y, time.Month(mo), d, today)
	}
	return time.Time{}, false
}

func containsWord(words []string, w string) bool {
	for _, x := range words {
		if x == w {
			return true
		}
	}
	return false
}

// nextWeekday is the first wd strictly after today (D8).
func nextWeekday(today time.Time, wd time.Weekday) time.Time {
	n := (int(wd) - int(today.Weekday()) + 7) % 7
	if n == 0 {
		n = 7
	}
	return today.AddDate(0, 0, n)
}

// validDate is y-m-d if it exists.
func validDate(y int, m time.Month, d int) (time.Time, bool) {
	t := civil(y, m, d)
	if d < 1 || t.Day() != d || t.Month() != m {
		return time.Time{}, false
	}
	return t, true
}

// exactDate is a date with its year: valid and not before today.
func exactDate(y int, m time.Month, d int, today time.Time) (time.Time, bool) {
	t, ok := validDate(y, m, d)
	if !ok || t.Before(today) {
		return time.Time{}, false
	}
	return t, true
}

// nextMonthDay is the next d of month m from today (today included); 29
// February goes to the next leap year.
func nextMonthDay(m time.Month, d int, today time.Time) (time.Time, bool) {
	for y := today.Year(); y <= today.Year()+8; y++ {
		if t, ok := validDate(y, m, d); ok && !t.Before(today) {
			return t, true
		}
	}
	return time.Time{}, false
}

// nextDayOfMonth is the next day d from today (today included), in the
// first month that has it.
func nextDayOfMonth(d int, today time.Time) (time.Time, bool) {
	if d < 1 || d > 31 {
		return time.Time{}, false
	}
	for i := 0; i <= 12; i++ {
		first := civil(today.Year(), today.Month()+time.Month(i), 1)
		if t, ok := validDate(first.Year(), first.Month(), d); ok && !t.Before(today) {
			return t, true
		}
	}
	return time.Time{}, false
}

// dailyWords are day expressions that mean "every day".
var dailyWords = map[string]bool{
	"cada dia": true, "todos los dias": true, "a diario": true, "diario": true, "diariamente": true,
}

var spanishWeekday = map[time.Weekday]string{
	time.Monday: "lunes", time.Tuesday: "martes", time.Wednesday: "miércoles", time.Thursday: "jueves",
	time.Friday: "viernes", time.Saturday: "sábado", time.Sunday: "domingo",
}

// repeatFromDay is the repetition a day expression means, or nil (phase 0
// normalization, deploy/assistant-poc/README.md): "cada día" / "todos los
// días" / "a diario" → daily; weekdays in plural ("sábados"), after
// "cada" / "los" / "todos los", or that the original text says as
// "los X" / "cada X" ("jueves" is the same in singular and plural) → weekly
// on those days. "el jueves" stays one day.
func repeatFromDay(day, text string) *rawRepeat {
	d := fold(day)
	if dailyWords[d] {
		return &rawRepeat{Every: "day"}
	}
	cue := false
	for _, p := range []string{"todos los ", "cada ", "los "} {
		if rest, ok := strings.CutPrefix(d, p); ok {
			d, cue = rest, true
			break
		}
	}
	ft := " " + fold(text) + " "
	var names []string
	for _, w := range strings.Fields(d) {
		if w == "y" || w == "e" {
			continue
		}
		wd, ok := weekdayWords[w]
		if !ok {
			return nil
		}
		if w == "sabados" || w == "domingos" || strings.Contains(ft, " los "+w+" ") || strings.Contains(ft, " los "+w+"s ") || strings.Contains(ft, " cada "+w+" ") {
			cue = true
		}
		names = append(names, spanishWeekday[wd])
	}
	if len(names) == 0 || !cue {
		return nil
	}
	return &rawRepeat{Every: "week", Weekdays: names}
}
