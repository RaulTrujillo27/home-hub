// Package rules generates the household API rules shared by every collection,
// so that no module writes its isolation rules by hand (ARCHITECTURE §4).
package rules

import "fmt"

// Member returns the rule for list/view/create/update/delete: the caller must
// be a member of the record's household (field) and, when the request body
// sets that field, also of the target household (no moving records to a house
// the caller does not belong to). Use it for all five rules.
func Member(field string) string {
	return build(field, "")
}

// HouseholdOwner is like Member but requires role "owner" in that household.
func HouseholdOwner(field string) string {
	return build(field, "owner")
}

// build uses a @collection alias so that household, user and role are all
// checked against the SAME memberships row (see the trap case in coretest).
func build(field, role string) string {
	return fmt.Sprintf(`@request.auth.id != "" && %s && (@request.body.%s:isset = false || %s)`,
		membership("hub_m", field, role), field, membership("hub_mb", "@request.body."+field, role))
}

func membership(alias, household, role string) string {
	rule := fmt.Sprintf(`@collection.memberships:%[1]s.household ?= %[2]s && @collection.memberships:%[1]s.user ?= @request.auth.id`, alias, household)
	if role != "" {
		rule += fmt.Sprintf(` && @collection.memberships:%s.role ?= %q`, alias, role)
	}
	return rule
}
