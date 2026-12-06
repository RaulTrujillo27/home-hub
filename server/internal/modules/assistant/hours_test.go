package assistant

import "testing"

// Owner's condition: a time the text does not say is dropped; the hour is
// decided by Go from what the text says (1 to 7 without morning/afternoon =
// afternoon).
func TestSaidTime(t *testing.T) {
	cases := []struct {
		model, text, want string
	}{
		{"17:00", "el martes dentista a las 17", "17:00"},
		{"5:00", "el martes dentista a las 5", "17:00"},
		{"17:00", "el martes dentista a las 5", "17:00"},
		{"05:00", "a las 5 de la mañana sale el vuelo", "05:00"},
		{"5:00", "a las 5 de la madrugada", "05:00"},
		{"20:00", "cena a las 8 de la tarde", "20:00"},
		{"8:00", "cena a las 8", "08:00"},
		{"20:00", "cena a las 8", "08:00"},
		{"12:00", "a las doce comida", "12:00"},
		{"1:00", "a la una médico", "13:00"},
		{"9:30", "a las 9:30 ITV", "09:30"},
		{"09:30", "a las nueve y media ITV", "09:30"},
		{"16:45", "a las 5 menos cuarto", "16:45"},
		{"22:00", "a las 10 de la noche", "22:00"},
		{"0:00", "a las 12 de la noche", "00:00"},
		{"17:00", "17h dentista", "17:00"},
		{"18:30", "reunión 18.30", "18:30"},
		{"21:00", "por la noche cine", "21:00"},
		{"22:00", "este viernes por la noche cine", "21:00"},
		{"tarde", "esta tarde fisio", "17:00"},
		{"tarde", "el sábado por la tarde", "17:00"},
		{"mediodía", "hoy a mediodía comida", "14:00"},
		{"noche", "esta noche cena", "21:00"},
		{"mañana", "mañana por la mañana", "09:00"},
		// Invented by the model: dropped (all day, D6).
		{"10:00", "el 3 de marzo cumpleaños de Ana", ""},
		{"9:00", "boda el 14 de junio", ""},
		{"10:00", "compra 2 litros de leche", ""},
		{"18:00", "a las 5", ""},
		{"tarde", "mañana dentista", ""},
		{"mañana", "mañana dentista", ""},
		{"mañana", "pasado mañana dentista", ""},
		{"noche", "el sábado", ""},
		{"25:00", "a las 25", ""},
		{"lo antes posible", "a las 5", ""},
	}
	for _, c := range cases {
		if got := saidTime(c.model, c.text); got != c.want {
			t.Errorf("saidTime(%q, %q) = %q, want %q", c.model, c.text, got, c.want)
		}
	}
}
