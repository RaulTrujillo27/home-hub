package meals_test

import (
	"testing"

	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
)

func ing(text string) meals.Ingredient { return meals.ParseIngredient(text) }

func plate(id, title string, base, servings int, lines ...string) meals.Plate {
	p := meals.Plate{RecipeID: id, RecipeTitle: title, RecipeServings: base, Servings: servings}
	for _, l := range lines {
		p.Ingredients = append(p.Ingredients, ing(l))
	}
	return p
}

type wantLine struct {
	name string
	qty  *float64
	unit string
	note string
}

func assertLines(t *testing.T, got []meals.ShoppingLine, want []wantLine) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("lines = %+v, want %d lines", got, len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.Name != w.name || g.Unit != w.unit || g.Note != w.note || (g.Quantity == nil) != (w.qty == nil) || (g.Quantity != nil && *g.Quantity != *w.qty) {
			t.Fatalf("line %d = {%q %v %q %q}, want {%q %v %q %q}", i, g.Name, deref(g.Quantity), g.Unit, g.Note, w.name, deref(w.qty), w.unit, w.note)
		}
	}
}

// Same name (ignoring case and accents) and same unit add up; different
// units stay apart; no conversions.
func TestAggregateSumsSameNameAndUnit(t *testing.T) {
	got := meals.Aggregate([]meals.Plate{
		plate("r1", "Bizcocho", 4, 4, "200 g de harina", "1 taza de harina", "3 huevos"),
		plate("r2", "Pan", 2, 2, "100 g de Hárina", "1 kg de harina"),
	})
	assertLines(t, got, []wantLine{
		{"harina", q(300), "g", "Para: Bizcocho, Pan"},
		{"harina", q(1), "kg", "Para: Pan"},
		{"harina", q(1), "taza", "Para: Bizcocho"},
		{"huevos", q(3), "", "Para: Bizcocho"},
	})
	if got[0].Key == "" || got[0].Key == got[1].Key {
		t.Fatalf("keys must be unique and non-empty: %q %q", got[0].Key, got[1].Key)
	}
	if len(got[0].Recipes) != 2 || got[0].Recipes[0] != "r1" || got[0].Recipes[1] != "r2" {
		t.Fatalf("recipes = %v", got[0].Recipes)
	}
}

// Scale = plate servings / recipe servings, exact; units are rounded up,
// the rest to 2 decimals (half up).
func TestAggregateScalesAndRounds(t *testing.T) {
	got := meals.Aggregate([]meals.Plate{
		plate("r1", "Tortilla", 4, 6, "1/2 cebolla", "3 huevos", "150 g de patatas", "2 dientes de ajo", "1/3 taza de aceite", "sal al gusto"),
	})
	assertLines(t, got, []wantLine{
		{"aceite", q(0.5), "taza", "Para: Tortilla"}, // 0.333 × 1.5 = 0.4995 → 0.50
		{"ajo", q(3), "diente", "Para: Tortilla"},    // 3
		{"cebolla", q(1), "", "Para: Tortilla"},      // 0.75 → 1
		{"huevos", q(5), "", "Para: Tortilla"},       // 4.5 → 5
		{"patatas", q(225), "g", "Para: Tortilla"},   // 225
		{"sal", nil, "", "Para: Tortilla"},           // no quantity, not scaled
	})
	// Half the servings.
	got = meals.Aggregate([]meals.Plate{plate("r1", "Tortilla", 4, 2, "150 g de patatas", "1/3 taza de aceite")})
	assertLines(t, got, []wantLine{
		{"aceite", q(0.17), "taza", "Para: Tortilla"}, // 0.1665 → 0.17
		{"patatas", q(75), "g", "Para: Tortilla"},
	})
	// Missing servings: scale 1.
	got = meals.Aggregate([]meals.Plate{plate("r1", "Tortilla", 0, 0, "150 g de patatas")})
	assertLines(t, got, []wantLine{{"patatas", q(150), "g", "Para: Tortilla"}})
}

// Lines without quantity join in one line without quantity; the same recipe
// twice appears once in the note; repeated plates add up.
func TestAggregateNoQuantityAndRepeats(t *testing.T) {
	got := meals.Aggregate([]meals.Plate{
		plate("r1", "Lentejas", 4, 4, "sal al gusto", "1 cebolla"),
		plate("r2", "Cocido", 4, 4, "Sal", "2 cebollas"),
		plate("r1", "Lentejas", 4, 4, "sal al gusto", "1 cebolla"),
	})
	assertLines(t, got, []wantLine{
		{"cebolla", q(2), "", "Para: Lentejas"},
		{"cebollas", q(2), "", "Para: Cocido"},
		{"sal", nil, "", "Para: Lentejas, Cocido"},
	})
}

func TestAggregateEmpty(t *testing.T) {
	if got := meals.Aggregate(nil); got == nil || len(got) != 0 {
		t.Fatalf("Aggregate(nil) = %#v, want empty slice", got)
	}
}
