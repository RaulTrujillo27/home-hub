package assistant

import "testing"

var family = []Member{
	{ID: "ana", Name: "Ana"},
	{ID: "luis", Name: "Luis"},
	{ID: "marta", Name: "Marta", Nickname: "Mamá"},
	{ID: "pablo", Name: "Pablo", Nickname: "Pablito"},
	{ID: "carmen", Name: "Carmen", Nickname: "Abuela"},
	{ID: "elena", Name: "Elena García"},
}

// CA-4: exact nickname, exact name, unique prefix, all words of one member;
// "yo" is the actor; ambiguous or unknown asks and never guesses.
func TestResolvePerson(t *testing.T) {
	cases := []struct {
		name, want string
		outcome    int
	}{
		{"Ana", "ana", personFound},
		{"ANA", "ana", personFound},
		{"luis", "luis", personFound},
		{"mamá", "marta", personFound},
		{"Mama", "marta", personFound},
		{"Marta", "marta", personFound},
		{"la abuela", "carmen", personFound},
		{"abuela Carmen", "carmen", personFound},
		{"Pablito", "pablo", personFound},
		{"pab", "pablo", personFound},
		{"Elena", "elena", personFound},
		{"lu", "luis", personFound},
		{"yo", "actor", personFound},
		{"me", "actor", personFound},
		{"a mí", "actor", personFound},
		{"alguien", "", personNobody},
		{"cualquiera", "", personNobody},
		{"papá", "", personUnknown},
		{"tío Jorge", "", personUnknown},
		{"el peque", "", personUnknown},
		{"a", "", personUnknown}, // too short for a prefix
		{"", "", personUnknown},
	}
	for _, c := range cases {
		id, outcome := resolvePerson(c.name, family, "actor")
		if id != c.want || outcome != c.outcome {
			t.Errorf("resolvePerson(%q) = %q, %d; want %q, %d", c.name, id, outcome, c.want, c.outcome)
		}
	}
}

func TestResolvePersonAmbiguous(t *testing.T) {
	members := []Member{
		{ID: "ana1", Name: "Ana"},
		{ID: "ana2", Name: "Ana"},
		{ID: "luis", Name: "Luis", Nickname: "Peque"},
		{ID: "pablo", Name: "Pablo", Nickname: "Peque"},
		{ID: "maria", Name: "María"},
		{ID: "mario", Name: "Mario"},
	}
	for _, name := range []string{"Ana", "Peque", "Mari", "an"} {
		if id, outcome := resolvePerson(name, members, "actor"); outcome != personUnknown || id != "" {
			t.Errorf("resolvePerson(%q) = %q, %d; want ambiguous", name, id, outcome)
		}
	}
	// An exact name wins over a prefix of another one.
	if id, _ := resolvePerson("Mario", members, "actor"); id != "mario" {
		t.Errorf("Mario = %q", id)
	}
	// A household of one: nobody else to propose.
	if id, outcome := resolvePerson("Luis", []Member{{ID: "solo", Name: "Ana"}}, "solo"); outcome != personUnknown || id != "" {
		t.Errorf("one-member household: %q %d", id, outcome)
	}
}

func TestResolveList(t *testing.T) {
	lists := []List{{ID: "super", Name: "Súper", IsDefault: true}, {ID: "farma", Name: "Farmacia"}, {ID: "fruta", Name: "Frutería"}}
	cases := map[string]string{
		"Súper": "super", "super": "super", "la lista del Súper": "super", "Farmacia": "farma",
		"farma": "farma", "F": "", "Mercadona": "", "": "",
	}
	for name, want := range cases {
		if got := resolveList(name, lists); got != want {
			t.Errorf("resolveList(%q) = %q, want %q", name, got, want)
		}
	}
}
