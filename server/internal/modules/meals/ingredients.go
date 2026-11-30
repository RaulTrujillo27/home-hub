package meals

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Ingredient is one line of a recipe (D2): the text as written, which is what
// is shown and is never lost, plus quantity, unit and name read from it on a
// best-effort basis (or corrected by hand). Quantity nil means "no quantity"
// (e.g. "sal al gusto"); it has at most 3 decimals.
type Ingredient struct {
	Text     string   `json:"text"`
	Quantity *float64 `json:"quantity"`
	Unit     string   `json:"unit"`
	Name     string   `json:"name"`
}

// Ingredient limits.
const (
	MaxIngredients    = 100
	MaxIngredientText = 200
	MaxIngredientName = 100 // the name of a shopping item
	MaxUnit           = 20  // the unit of a shopping item
	// MaxQuantity is the largest quantity (the shopping item limit).
	MaxQuantity = 99999
)

// unitAliases maps what people write (lower case, without a final dot) to the
// unit saved. No conversions between units are ever made.
var unitAliases = map[string]string{}

// countUnits are the units counted in whole pieces: scaled quantities are
// rounded up when sent to the shopping list (D3). "" is "no unit" ("2 huevos").
var countUnits = map[string]bool{"": true}

// vagueUnits are measures without a real quantity ("una pizca de sal"): the
// line keeps only its name.
var vagueUnits = map[string]bool{}

func init() {
	for unit, aliases := range map[string][]string{
		"g":           {"g", "gr", "grs", "gramo", "gramos"},
		"kg":          {"kg", "kgs", "kilo", "kilos", "kilogramo", "kilogramos"},
		"mg":          {"mg", "miligramo", "miligramos"},
		"ml":          {"ml", "mililitro", "mililitros"},
		"cl":          {"cl", "centilitro", "centilitros"},
		"dl":          {"dl", "decilitro", "decilitros"},
		"l":           {"l", "litro", "litros", "lt", "lts"},
		"cucharada":   {"cucharada", "cucharadas", "cda", "cdas"},
		"cucharadita": {"cucharadita", "cucharaditas", "cdta", "cdtas", "cdita", "cditas"},
		"taza":        {"taza", "tazas"},
		"vaso":        {"vaso", "vasos"},
	} {
		for _, a := range aliases {
			unitAliases[a] = unit
		}
	}
	for unit, aliases := range map[string][]string{
		"ud":       {"ud", "uds", "unidad", "unidades", "u"},
		"diente":   {"diente", "dientes"},
		"lata":     {"lata", "latas"},
		"sobre":    {"sobre", "sobres"},
		"paquete":  {"paquete", "paquetes"},
		"bote":     {"bote", "botes"},
		"rebanada": {"rebanada", "rebanadas"},
		"loncha":   {"loncha", "lonchas"},
		"hoja":     {"hoja", "hojas"},
		"rama":     {"rama", "ramas", "ramita", "ramitas"},
		"manojo":   {"manojo", "manojos"},
		"pieza":    {"pieza", "piezas"},
	} {
		countUnits[unit] = true
		for _, a := range aliases {
			unitAliases[a] = unit
		}
	}
	for _, v := range []string{"pizca", "pizcas", "pellizco", "pellizcos", "chorrito", "chorritos", "chorro", "chorros", "puñado", "puñados", "poco", "poquito", "chin"} {
		vagueUnits[v] = true
	}
}

// IsCountUnit reports whether unit is counted in whole pieces.
func IsCountUnit(unit string) bool { return countUnits[unit] }

// rat is a non-negative fraction num/den read from the text.
type rat struct{ num, den int64 }

func (r rat) less(o rat) bool { return r.num*o.den < o.num*r.den }

// milli is the fraction in thousandths, rounded half up.
func (r rat) milli() int64 { return (2*r.num*1000 + r.den) / (2 * r.den) }

var vulgar = map[string]rat{
	"½": {1, 2}, "⅓": {1, 3}, "⅔": {2, 3}, "¼": {1, 4}, "¾": {3, 4}, "⅕": {1, 5}, "⅖": {2, 5}, "⅗": {3, 5}, "⅘": {4, 5},
	"⅙": {1, 6}, "⅚": {5, 6}, "⅛": {1, 8}, "⅜": {3, 8}, "⅝": {5, 8}, "⅞": {7, 8},
}

var wordNumbers = map[string]rat{
	"un": {1, 1}, "una": {1, 1}, "uno": {1, 1}, "medio": {1, 2}, "media": {1, 2}, "dos": {2, 1}, "tres": {3, 1},
	"cuatro": {4, 1}, "cinco": {5, 1}, "seis": {6, 1}, "siete": {7, 1}, "ocho": {8, 1}, "nueve": {9, 1}, "diez": {10, 1}, "doce": {12, 1},
}

const vulgarClass = `[½⅓⅔¼¾⅕⅖⅗⅘⅙⅚⅛⅜⅝⅞]`

var (
	reMixedVulgar = regexp.MustCompile(`^(\d{1,6})\s*(` + vulgarClass + `)`)
	reMixedFrac   = regexp.MustCompile(`^(\d{1,6})\s+(\d{1,4})/(\d{1,4})`)
	reFrac        = regexp.MustCompile(`^(\d{1,4})/(\d{1,4})`)
	reDecimal     = regexp.MustCompile(`^(\d{1,6})[.,](\d{1,3})`)
	reInt         = regexp.MustCompile(`^(\d{1,6})`)
	reVulgar      = regexp.MustCompile(`^(` + vulgarClass + `)`)
	reWord        = regexp.MustCompile(`(?i)^(\pL+)`)
	reRange       = regexp.MustCompile(`(?i)^(?:\s*[-–—]\s*|\s+a\s+)`)
	reSuffix      = regexp.MustCompile(`(?i)\s+(?:al gusto|a gusto|c/s|cantidad suficiente)$`)
)

func atoi(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64) // only called on \d{1,6}
	return n
}

// parseNumber reads a quantity at the start of s: "2", "1,5", "1.5", "1/2",
// "½", "1 ½", "1½", "1 1/2" or a number word ("una", "medio"). bad is true
// for a fraction with zero denominator.
func parseNumber(s string) (r rat, rest string, ok, bad bool) {
	if m := reMixedVulgar.FindStringSubmatch(s); m != nil {
		v := vulgar[m[2]]
		return rat{atoi(m[1])*v.den + v.num, v.den}, s[len(m[0]):], true, false
	}
	if m := reMixedFrac.FindStringSubmatch(s); m != nil {
		den := atoi(m[3])
		if den == 0 {
			return rat{}, s, false, true
		}
		return rat{atoi(m[1])*den + atoi(m[2]), den}, s[len(m[0]):], true, false
	}
	if m := reFrac.FindStringSubmatch(s); m != nil {
		den := atoi(m[2])
		if den == 0 {
			return rat{}, s, false, true
		}
		return rat{atoi(m[1]), den}, s[len(m[0]):], true, false
	}
	if m := reDecimal.FindStringSubmatch(s); m != nil && !startsWithDigit(s[len(m[0]):]) {
		den := int64(1)
		for range m[2] {
			den *= 10
		}
		return rat{atoi(m[1])*den + atoi(m[2]), den}, s[len(m[0]):], true, false
	}
	if m := reInt.FindStringSubmatch(s); m != nil && !startsWithDigit(s[len(m[0]):]) {
		return rat{atoi(m[1]), 1}, s[len(m[0]):], true, false
	}
	if m := reVulgar.FindStringSubmatch(s); m != nil {
		return vulgar[m[1]], s[len(m[0]):], true, false
	}
	if m := reWord.FindStringSubmatch(s); m != nil {
		if v, found := wordNumbers[strings.ToLower(m[1])]; found {
			return v, s[len(m[0]):], true, false
		}
	}
	return rat{}, s, false, false
}

func startsWithDigit(s string) bool { return s != "" && s[0] >= '0' && s[0] <= '9' }

// ParseIngredient reads quantity, unit and name from a line as written
// (D2): fractions ("1/2", "½", "1 ½"), decimals with comma or dot, number
// words ("una", "medio"), ranges ("2-3", "2 a 3": the larger one) and the
// usual units (unitAliases). Vague measures ("una pizca", "un chorrito") and
// "al gusto" leave the line without quantity. The name stops at the first
// comma or parenthesis. When nothing sensible is read, the whole line is the
// name, without quantity. The text is only trimmed (single spaces).
func ParseIngredient(text string) Ingredient {
	text = strings.Join(strings.Fields(text), " ")
	whole := Ingredient{Text: text, Name: truncate(text, MaxIngredientName)}

	var qty *rat
	rest := text
	r, after, ok, bad := parseNumber(rest)
	if bad {
		return whole
	}
	if ok {
		if m := reRange.FindString(after); m != "" {
			if r2, after2, ok2, bad2 := parseNumber(after[len(m):]); ok2 && !bad2 {
				if r.less(r2) {
					r = r2
				}
				after = after2
			}
		}
		qty, rest = &r, after
	}
	rest = strings.TrimSpace(rest)

	unit := ""
	if tok, tail, found := cutToken(rest); found {
		key := strings.TrimSuffix(strings.ToLower(tok), ".")
		switch {
		case vagueUnits[key]:
			qty, rest = nil, tail
		case qty != nil && unitAliases[key] != "":
			unit, rest = unitAliases[key], tail
		}
		if rest != text && (unit != "" || qty == nil) {
			if tok, tail, found := cutToken(rest); found && (strings.EqualFold(tok, "de") || strings.EqualFold(tok, "del")) {
				rest = tail
			}
		}
	}

	name := rest
	if i := strings.IndexAny(name, ",("); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(reSuffix.ReplaceAllString(strings.TrimSpace(name), ""))
	if name == "" {
		return whole
	}
	out := Ingredient{Text: text, Unit: unit, Name: truncate(name, MaxIngredientName)}
	if qty != nil {
		m := qty.milli()
		if m > MaxQuantity*1000 {
			return whole
		}
		if m > 0 {
			f := float64(m) / 1000
			out.Quantity = &f
		}
	}
	if out.Quantity == nil {
		out.Unit = ""
	}
	return out
}

// cutToken splits the first space-separated token off s (already trimmed
// and with single spaces).
func cutToken(s string) (tok, rest string, ok bool) {
	if s == "" {
		return "", "", false
	}
	tok, rest, _ = strings.Cut(s, " ")
	return tok, rest, true
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}
