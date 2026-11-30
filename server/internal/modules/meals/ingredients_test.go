package meals_test

import (
	"strings"
	"testing"

	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
)

func q(f float64) *float64 { return &f }

func TestParseIngredient(t *testing.T) {
	cases := []struct {
		text string
		qty  *float64
		unit string
		name string
	}{
		{"200 g de harina", q(200), "g", "harina"},
		{"200g harina", q(200), "g", "harina"},
		{"1/2 cebolla", q(0.5), "", "cebolla"},
		{"½ cebolla", q(0.5), "", "cebolla"},
		{"1 ½ vasos de leche", q(1.5), "vaso", "leche"},
		{"1½ vasos de leche", q(1.5), "vaso", "leche"},
		{"1 1/2 tazas de arroz", q(1.5), "taza", "arroz"},
		{"2-3 dientes de ajo", q(3), "diente", "ajo"},
		{"2 – 3 dientes de ajo", q(3), "diente", "ajo"},
		{"2 a 3 dientes de ajo", q(3), "diente", "ajo"},
		{"sal al gusto", nil, "", "sal"},
		{"Sal, al gusto", nil, "", "Sal"},
		{"una pizca de sal", nil, "", "sal"},
		{"un chorrito de aceite", nil, "", "aceite"},
		{"un chorro de vinagre", nil, "", "vinagre"},
		{"un puñado de perejil", nil, "", "perejil"},
		{"1,5 kg de patatas", q(1.5), "kg", "patatas"},
		{"1.5 l de caldo", q(1.5), "l", "caldo"},
		{"0,25 l de nata", q(0.25), "l", "nata"},
		{"3 huevos", q(3), "", "huevos"},
		{"un huevo", q(1), "", "huevo"},
		{"una cebolla grande", q(1), "", "cebolla grande"},
		{"medio kilo de carne picada", q(0.5), "kg", "carne picada"},
		{"dos zanahorias", q(2), "", "zanahorias"},
		{"2 cucharadas de azúcar", q(2), "cucharada", "azúcar"},
		{"1 cdta de canela", q(1), "cucharadita", "canela"},
		{"1 cucharadita de sal", q(1), "cucharadita", "sal"},
		{"400 ml de leche", q(400), "ml", "leche"},
		{"1 lata de tomate triturado", q(1), "lata", "tomate triturado"},
		{"2 uds de pimiento", q(2), "ud", "pimiento"},
		{"1/3 taza de aceite", q(0.333), "taza", "aceite"},
		{"2 tomates, pelados y picados", q(2), "", "tomates"},
		{"100 gr. de queso (rallado)", q(100), "g", "queso"},
		{"Pimienta negra", nil, "", "Pimienta negra"},
		{"  aceite   de  oliva  ", nil, "", "aceite de oliva"},
		{"200 g", nil, "", "200 g"},
		{"1/0 cosas", nil, "", "1/0 cosas"},
		{"999999 g de harina", nil, "", "999999 g de harina"},
		{"agua c/s", nil, "", "agua"},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			got := meals.ParseIngredient(c.text)
			if got.Text != strings.Join(strings.Fields(c.text), " ") {
				t.Fatalf("text = %q: the original text must be kept", got.Text)
			}
			if (got.Quantity == nil) != (c.qty == nil) || (got.Quantity != nil && *got.Quantity != *c.qty) {
				t.Fatalf("quantity = %v, want %v", deref(got.Quantity), deref(c.qty))
			}
			if got.Unit != c.unit || got.Name != c.name {
				t.Fatalf("unit, name = %q, %q; want %q, %q", got.Unit, got.Name, c.unit, c.name)
			}
		})
	}
}

func deref(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

// The name never exceeds the shopping limit and is never empty.
func TestParseIngredientLimits(t *testing.T) {
	long := strings.Repeat("a", 150)
	got := meals.ParseIngredient("200 g de " + long)
	if len([]rune(got.Name)) != 100 || got.Text != "200 g de "+long {
		t.Fatalf("long name = %d runes, text kept %v", len([]rune(got.Name)), got.Text == "200 g de "+long)
	}
	if got := meals.ParseIngredient("de"); got.Name != "de" {
		t.Fatalf("name of %q = %q", "de", got.Name)
	}
}
