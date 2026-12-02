package chores

import (
	"slices"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Assignment modes.
const (
	AssignFixed    = "fixed"
	AssignRotation = "rotation"
	AssignAnyone   = "anyone"
)

// nextTurn is who follows from in rotation (D5, D7): the next person in order
// who is still a member, wrapping around; from itself if it is the only valid
// one; the first valid one when from is not in the rotation; "" (anyone) when
// nobody is valid.
func nextTurn(rotation []string, from string, members map[string]bool) string {
	n := len(rotation)
	start := slices.Index(rotation, from)
	for i := 1; i <= n; i++ {
		// With start = -1 this visits rotation[0], [1], … in order.
		if c := rotation[(start+i+n)%n]; members[c] {
			return c
		}
	}
	return ""
}

// advanceTurn applies nextTurn k times from who (k is bounded by the agenda
// offset limit, so this stays small).
func advanceTurn(rotation []string, who string, members map[string]bool, k int) string {
	for i := 0; i < k; i++ {
		who = nextTurn(rotation, who, members)
	}
	return who
}

// currentTurn is whose turn it is now: the stored turn if they are still in
// the rotation and a member; otherwise the next valid person after them.
func currentTurn(rotation []string, turn string, members map[string]bool) string {
	if members[turn] && slices.Contains(rotation, turn) {
		return turn
	}
	return nextTurn(rotation, turn, members)
}

// responsible is whose the pending vez is: the specific people who are
// still members, the current turn, or nobody (empty, never nil) for anyone.
func responsible(task *core.Record, members map[string]bool) []string {
	out := []string{}
	switch task.GetString("assign_mode") {
	case AssignFixed:
		for _, u := range fixedPeople(task) {
			if members[u] {
				out = append(out, u)
			}
		}
	case AssignRotation:
		if t := currentTurn(task.GetStringSlice("rotation"), task.GetString("turn"), members); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// first is the first person of a list, "" when empty.
func first(people []string) string {
	if len(people) == 0 {
		return ""
	}
	return people[0]
}

// memberSet is the set of user ids that are members of the household.
func memberSet(app core.App, household string) (map[string]bool, error) {
	rows, err := app.FindAllRecords("memberships", dbx.HashExp{"household": household})
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(rows))
	for _, m := range rows {
		set[m.GetString("user")] = true
	}
	return set, nil
}
