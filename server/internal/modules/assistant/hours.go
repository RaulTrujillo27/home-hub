package assistant

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Times. The model sometimes invents an hour the text does not say (phase 0:
// abs-01, abs-05, mix-03, mix-06), so Go keeps a time only if the original
// text says it (owner's condition, #157): the text is compared in memory and
// never stored nor logged. Go also decides the final hour from what the text
// says, not from the model:
//
//   - "a las 5 de la tarde" / "por la noche"… → afternoon/evening hours;
//     "de la mañana" / "de la madrugada" → morning hours.
//   - Without morning or afternoon, 1 to 7 is afternoon ("a las 5" → 17:00)
//     and 8 to 12 or 13 to 23 stay as said.
//   - A part of the day alone: mañana 09:00, mediodía 14:00, tarde 17:00,
//     noche 21:00.
//   - No time said: the event is all day (D6).

// franjaTimes are the times of the parts of the day.
var franjaTimes = map[string]string{"manana": "09:00", "mediodia": "14:00", "tarde": "17:00", "noche": "21:00"}

// franjaHours are the hours that belong to each part of the day.
var franjaHours = map[string]func(h int) bool{
	"manana":   func(h int) bool { return h >= 6 && h < 12 },
	"mediodia": func(h int) bool { return h >= 12 && h < 16 },
	"tarde":    func(h int) bool { return h >= 15 && h < 21 },
	"noche":    func(h int) bool { return h >= 20 || h < 5 },
}

var numberWords = map[string]int{
	"una": 1, "un": 1, "dos": 2, "tres": 3, "cuatro": 4, "cinco": 5, "seis": 6,
	"siete": 7, "ocho": 8, "nueve": 9, "diez": 10, "once": 11, "doce": 12,
}

const hourNum = `(\d{1,2}|una|un|dos|tres|cuatro|cinco|seis|siete|ocho|nueve|diez|once|doce)`

var (
	// "a las 5", "las 9:30", "a la una y media", "sobre las 8 de la tarde".
	articleHour = regexp.MustCompile(`\blas?\s+` + hourNum + `(?:[:.h](\d{2}))?\b(\s+y\s+media|\s+y\s+cuarto|\s+menos\s+cuarto)?(\s+(?:de|por)\s+la\s+(?:manana|madrugada|tarde|noche))?`)
	// "17:30", "9.30", "17h", "17 h".
	bareHour = regexp.MustCompile(`\b(\d{1,2})(?:[:.](\d{2})|\s?h\b)(\s+(?:de|por)\s+la\s+(?:manana|madrugada|tarde|noche))?`)
	// A part of the day said as such (not "mañana" = tomorrow).
	franjaSaid = map[string]*regexp.Regexp{
		"manana":   regexp.MustCompile(`\b(?:la|esta|de|media)\s+manana\b`),
		"mediodia": regexp.MustCompile(`\bmediodia\b`),
		"tarde":    regexp.MustCompile(`\btarde\b`),
		"noche":    regexp.MustCompile(`\bnoche\b`),
	}
	modelTime = regexp.MustCompile(`^([01]?[0-9]|2[0-3]):([0-5][0-9])$`)
)

// hourMention is a time said in the text.
type hourMention struct {
	h, m int    // as said (h 0-23 or 1-12)
	part string // "manana", "madrugada", "tarde", "noche" or ""
}

// hour24 is the time the mention means, with the fixed rules above.
func (x hourMention) hour24() (int, int) {
	h := x.h
	switch x.part {
	case "tarde":
		if h >= 1 && h < 12 {
			h += 12
		}
	case "noche":
		switch {
		case h >= 6 && h < 12:
			h += 12
		case h == 12:
			h = 0
		}
	case "manana", "madrugada":
		if h == 12 && x.part == "madrugada" {
			h = 0
		}
	default:
		if h >= 1 && h <= 7 {
			h += 12
		}
	}
	return h % 24, x.m
}

// mentions finds the times the text says.
func mentions(text string) []hourMention {
	t := plain(text)
	var out []hourMention
	add := func(hs, ms, extra, part string) {
		h, ok := numberWords[hs]
		if !ok {
			n, err := strconv.Atoi(hs)
			if err != nil || n > 23 {
				return
			}
			h = n
		}
		m := 0
		if ms != "" {
			n, err := strconv.Atoi(ms)
			if err != nil || n > 59 {
				return
			}
			m = n
		}
		switch strings.Join(strings.Fields(extra), " ") {
		case "y media":
			m = 30
		case "y cuarto":
			m = 15
		case "menos cuarto":
			h, m = (h+23)%24, 45
		}
		f := strings.Fields(part)
		p := ""
		if len(f) > 0 {
			p = f[len(f)-1]
		}
		out = append(out, hourMention{h: h, m: m, part: p})
	}
	for _, g := range articleHour.FindAllStringSubmatch(t, -1) {
		add(g[1], g[2], g[3], g[4])
	}
	for _, g := range bareHour.FindAllStringSubmatch(t, -1) {
		add(g[1], g[2], "", g[3])
	}
	return out
}

// saidTime is the time to keep for the model's time ("HH:MM" or a part of
// the day), or "" if the text does not say it.
func saidTime(model, text string) string {
	t := plain(text)
	if f := fold(model); franjaTimes[f] != "" {
		if franjaSaid[f].MatchString(t) {
			return franjaTimes[f]
		}
		return ""
	}
	mm := modelTime.FindStringSubmatch(strings.TrimSpace(model))
	if mm == nil {
		return ""
	}
	H, _ := strconv.Atoi(mm[1])
	M, _ := strconv.Atoi(mm[2])
	var match []hourMention
	for _, x := range mentions(text) {
		if x.h%12 == H%12 && x.m == M {
			match = append(match, x)
		}
	}
	if len(match) > 0 {
		pick := match[0]
		for _, x := range match {
			if h, _ := x.hour24(); h == H {
				pick = x
				break
			}
		}
		return clock(pick.hour24())
	}
	// An hour the text does not say, but in a part of the day it does say
	// ("por la noche" → 21:00): that part's time.
	for _, f := range []string{"manana", "mediodia", "tarde", "noche"} {
		if franjaSaid[f].MatchString(t) && franjaHours[f](H) {
			return franjaTimes[f]
		}
	}
	return ""
}

func clock(h, m int) string { return fmt.Sprintf("%02d:%02d", h, m) }
