package expenses

import "testing"

func TestFormatCents(t *testing.T) {
	for _, c := range []struct {
		cents int64
		want  string
	}{
		{0, "0,00"}, {1, "0,01"}, {10, "0,10"}, {99, "0,99"}, {100, "1,00"}, {1250, "12,50"},
		{123456, "1234,56"}, {99999999, "999999,99"}, {-1, "-0,01"}, {-1250, "-12,50"},
		{9223372036854775807, "92233720368547758,07"}, {-9223372036854775808, "-92233720368547758,08"},
	} {
		if got := formatCents(c.cents); got != c.want {
			t.Errorf("formatCents(%d) = %q, want %q", c.cents, got, c.want)
		}
	}
}

func TestSafeCell(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Mercadona", "Mercadona"}, {"", ""}, {"a=b", "a=b"},
		{"=1+1", "'=1+1"}, {"+34", "'+34"}, {"-5", "'-5"}, {"@SUM(A1)", "'@SUM(A1)"},
		{"\tx", "'\tx"}, {"\rx", "'\rx"},
	} {
		if got := safeCell(c.in); got != c.want {
			t.Errorf("safeCell(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
