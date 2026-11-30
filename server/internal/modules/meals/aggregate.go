package meals

import (
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"
)

// MaxNote is the shopping item note limit.
const MaxNote = 300

// Plate is a dish of the menu with a recipe, as used to build the shopping
// list: the recipe's ingredients for RecipeServings, cooked for Servings.
type Plate struct {
	RecipeID       string
	RecipeTitle    string
	RecipeServings int
	Servings       int
	Ingredients    []Ingredient
}

// ShoppingLine is an aggregated product to send to the shopping list (D4).
type ShoppingLine struct {
	// Key identifies the line in the preview (normalized name, unit and
	// whether it has a quantity).
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Quantity *float64 `json:"quantity"`
	Unit     string   `json:"unit"`
	// Note says which recipes it is for: "Para: Lentejas, Cocido".
	Note    string   `json:"note"`
	Recipes []string `json:"recipes"`
	// InList: the product is already pending in the chosen list.
	InList bool `json:"in_list"`
}

type bucket struct {
	line   ShoppingLine
	sum    *big.Rat // nil: no quantity
	titles []string
}

// Aggregate joins the ingredients of the plates (D3, D4):
//
//   - lines with the same name (ignoring case and accents, NormalizeName) and
//     the same unit add up; different units stay apart (no conversions);
//     lines without quantity join in one line without quantity;
//   - each quantity is scaled by Servings / RecipeServings (1 when either is
//     missing) with exact rational arithmetic, summed exactly, and rounded
//     once at the end: count units (IsCountUnit: no unit, "ud", "diente"…)
//     up to a whole number; the rest half up to 2 decimals; at most
//     MaxQuantity;
//   - the name is the first spelling found; the note lists the recipe
//     titles in order of appearance.
//
// Lines are sorted by normalized name, then unit (with quantity first).
func Aggregate(plates []Plate) []ShoppingLine {
	buckets := map[string]*bucket{}
	for _, p := range plates {
		scale := big.NewRat(1, 1)
		if p.RecipeServings > 0 && p.Servings > 0 {
			scale = big.NewRat(int64(p.Servings), int64(p.RecipeServings))
		}
		for _, in := range p.Ingredients {
			norm := NormalizeName(in.Name)
			if norm == "" {
				continue
			}
			unit, hasQty := in.Unit, in.Quantity != nil
			if !hasQty {
				unit = ""
			}
			flag := "1"
			if !hasQty {
				flag = "2"
			}
			// "\x00" sorts before any character: "cebolla" < "cebollas".
			key := norm + "\x00" + unit + "\x00" + flag
			b := buckets[key]
			if b == nil {
				b = &bucket{line: ShoppingLine{Key: strings.ReplaceAll(key, "\x00", "|"), Name: in.Name, Unit: unit, Recipes: []string{}}}
				if hasQty {
					b.sum = new(big.Rat)
				}
				buckets[key] = b
			}
			if hasQty {
				milli := int64(math.Round(*in.Quantity * 1000))
				b.sum.Add(b.sum, new(big.Rat).Mul(big.NewRat(milli, 1000), scale))
			}
			if !slices.Contains(b.line.Recipes, p.RecipeID) {
				b.line.Recipes = append(b.line.Recipes, p.RecipeID)
			}
			if !slices.Contains(b.titles, p.RecipeTitle) {
				b.titles = append(b.titles, p.RecipeTitle)
			}
		}
	}

	out := make([]ShoppingLine, 0, len(buckets))
	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b := buckets[k]
		l := b.line
		if b.sum != nil {
			q := roundQuantity(b.sum, IsCountUnit(l.Unit))
			l.Quantity = &q
		}
		l.Note = truncate("Para: "+strings.Join(b.titles, ", "), MaxNote)
		out = append(out, l)
	}
	return out
}

// roundQuantity applies the rounding rule of Aggregate.
func roundQuantity(sum *big.Rat, count bool) float64 {
	num, den := new(big.Int).Set(sum.Num()), sum.Denom()
	var v float64
	if count {
		// ceil(num/den)
		q, m := new(big.Int).QuoRem(num, den, new(big.Int))
		if m.Sign() > 0 {
			q.Add(q, big.NewInt(1))
		}
		v = float64(q.Int64())
	} else {
		// floor((num*100*2 + den) / (2*den)) / 100: half up to hundredths
		n := new(big.Int).Mul(num, big.NewInt(200))
		n.Add(n, den)
		q := n.Quo(n, new(big.Int).Mul(den, big.NewInt(2)))
		v = float64(q.Int64()) / 100
	}
	if v > MaxQuantity {
		v = MaxQuantity
	}
	return v
}

// NormalizeName is the key to join products: lower case, without accents
// (á→a, ü→u…; ñ stays) and single spaces. Plurals are not joined
// ("tomate" and "tomates" are different products).
func NormalizeName(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if f, ok := accentFold[r]; ok {
			r = f
		}
		b.WriteRune(r)
	}
	return b.String()
}

var accentFold = map[rune]rune{
	'á': 'a', 'à': 'a', 'ä': 'a', 'â': 'a', 'ã': 'a',
	'é': 'e', 'è': 'e', 'ë': 'e', 'ê': 'e',
	'í': 'i', 'ì': 'i', 'ï': 'i', 'î': 'i',
	'ó': 'o', 'ò': 'o', 'ö': 'o', 'ô': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'ü': 'u', 'û': 'u',
	'ç': 'c',
}
