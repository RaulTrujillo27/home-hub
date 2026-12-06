package assistant

import (
	"strings"
)

// Member is a member of the household as the assistant sees it: user id,
// user name and nickname in that household (memberships.nickname).
type Member struct {
	ID       string
	Name     string
	Nickname string
}

// List is a shopping list of the household.
type List struct {
	ID        string
	Name      string
	IsDefault bool
}

// Words that mean the person who writes, and words that name nobody in
// particular (no person, nothing to ask).
var (
	selfWords   = map[string]bool{"yo": true, "me": true, "mi": true, "a mi": true, "mi mismo": true, "mi misma": true, "conmigo": true}
	nobodyWords = map[string]bool{"alguien": true, "cualquiera": true, "nadie": true, "todos": true, "todas": true, "todo el mundo": true}
	personStop  = []string{"el", "la", "los", "las", "a", "al", "de", "del"}
)

// personKey is a person as written, folded and without leading articles:
// "la Abuela" → "abuela".
func personKey(s string) string { return dropLeading(fold(s), personStop...) }

// person outcomes.
const (
	personFound = iota
	personNobody
	personUnknown
)

// resolvePerson finds who a name means (CA-4), only among the household's
// members: "yo/me/a mí" is the actor; then an exact nickname, then an exact
// name, then a unique prefix of a name or nickname, then every word naming
// the same single member ("abuela Carmen"). Ambiguous or unknown: not found,
// and the card asks "¿Quién?". Never a guess.
func resolvePerson(s string, members []Member, actorID string) (string, int) {
	p := personKey(s)
	switch {
	case p == "":
		return "", personUnknown
	case selfWords[p] || selfWords[fold(s)]:
		return actorID, personFound
	case nobodyWords[p]:
		return "", personNobody
	}
	if id, n := exactly(p, members, func(m Member) string { return m.Nickname }); n > 0 {
		return outcome(id, n)
	}
	if id, n := exactly(p, members, func(m Member) string { return m.Name }); n > 0 {
		return outcome(id, n)
	}
	if len(p) >= 2 {
		ids := map[string]bool{}
		for _, m := range members {
			for _, alias := range []string{personKey(m.Name), personKey(m.Nickname)} {
				if alias != "" && strings.HasPrefix(alias, p) {
					ids[m.ID] = true
				}
			}
		}
		if len(ids) == 1 {
			for id := range ids {
				return id, personFound
			}
		}
		if len(ids) > 1 {
			return "", personUnknown
		}
	}
	if words := strings.Fields(p); len(words) > 1 {
		ids := map[string]bool{}
		for _, w := range words {
			for _, m := range members {
				if w == personKey(m.Name) || w == personKey(m.Nickname) {
					ids[m.ID] = true
				}
			}
		}
		if len(ids) == 1 {
			for id := range ids {
				return id, personFound
			}
		}
	}
	return "", personUnknown
}

// exactly returns the member whose field matches p exactly and how many do.
func exactly(p string, members []Member, field func(Member) string) (string, int) {
	id, n := "", 0
	for _, m := range members {
		if k := personKey(field(m)); k != "" && k == p {
			id, n = m.ID, n+1
		}
	}
	return id, n
}

func outcome(id string, n int) (string, int) {
	if n == 1 {
		return id, personFound
	}
	return "", personUnknown
}

// resolveList finds the household list a name means: exact name, then a
// unique prefix ("" when it names none: the default list).
func resolveList(name string, lists []List) string {
	k := dropLeading(fold(name), "la", "el", "lista", "de", "del")
	if k == "" {
		return ""
	}
	var prefix []string
	for _, l := range lists {
		lk := dropLeading(fold(l.Name), "la", "el", "lista", "de", "del")
		if lk == k {
			return l.ID
		}
		if strings.HasPrefix(lk, k) {
			prefix = append(prefix, l.ID)
		}
	}
	if len(prefix) == 1 {
		return prefix[0]
	}
	return ""
}
