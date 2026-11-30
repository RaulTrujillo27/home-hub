package chores

import "testing"

func set(ids ...string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func TestNextTurn(t *testing.T) {
	rot := []string{"ana", "luis", "eva"}
	cases := []struct {
		name    string
		from    string
		members map[string]bool
		want    string
	}{
		{"advances in order", "ana", set("ana", "luis", "eva"), "luis"},
		{"wraps around", "eva", set("ana", "luis", "eva"), "ana"},
		{"skips who left", "ana", set("ana", "eva"), "eva"},
		{"from someone who left", "luis", set("ana", "eva"), "eva"},
		{"only one valid stays", "ana", set("ana"), "ana"},
		{"one valid, from another", "eva", set("luis"), "luis"},
		{"nobody valid → anyone", "ana", set(), ""},
		{"not in rotation → first valid", "zoe", set("luis", "eva"), "luis"},
		{"empty start → first valid", "", set("ana", "luis", "eva"), "ana"},
	}
	for _, c := range cases {
		if got := nextTurn(rot, c.from, c.members); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := nextTurn(nil, "ana", set("ana")); got != "" {
		t.Errorf("empty rotation: %q", got)
	}
}

func TestCurrentTurn(t *testing.T) {
	rot := []string{"ana", "luis", "eva"}
	cases := []struct {
		name    string
		turn    string
		members map[string]bool
		want    string
	}{
		{"turn holder is a member", "luis", set("ana", "luis", "eva"), "luis"},
		{"turn holder left → next valid", "luis", set("ana", "eva"), "eva"},
		{"turn holder left, wraps", "eva", set("ana", "luis"), "ana"},
		{"turn not in rotation → first valid", "zoe", set("luis", "eva"), "luis"},
		{"empty turn → first valid", "", set("ana", "luis", "eva"), "ana"},
		{"nobody valid → anyone", "ana", set(), ""},
	}
	for _, c := range cases {
		if got := currentTurn(rot, c.turn, c.members); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// advanceTurn(k) is nextTurn applied k times.
func TestAdvanceTurn(t *testing.T) {
	rot := []string{"ana", "luis", "eva", "luis"}
	for _, members := range []map[string]bool{set("ana", "luis", "eva"), set("ana", "eva"), set("luis"), set()} {
		start := currentTurn(rot, "ana", members)
		for k := 0; k < 9; k++ {
			want := start
			for i := 0; i < k; i++ {
				want = nextTurn(rot, want, members)
			}
			if got := advanceTurn(rot, start, members, k); got != want {
				t.Errorf("members %v k=%d: %q, want %q", members, k, got, want)
			}
		}
	}
}
