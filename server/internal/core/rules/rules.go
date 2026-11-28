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

// ModuleMember is Member plus "module moduleID is enabled in that household"
// (a row of household_modules with enabled = true), also for the target
// household of a move. Use it for all five rules of a module collection: when
// the module is disabled its data stays in the database but nobody can read
// or change it through the API (decision D3 in #4).
func ModuleMember(field, moduleID string) string {
	return fmt.Sprintf(`%s && %s && (@request.body.%s:isset = false || %s)`,
		Member(field), moduleEnabled("hub_hm", field, moduleID), field, moduleEnabled("hub_hmb", "@request.body."+field, moduleID))
}

// OwnerOf is a rule fragment, to combine with Member or ModuleMember: the
// caller is owner of the household in field.
func OwnerOf(field string) string {
	return membership("hub_mo", field, "owner")
}

// moduleEnabled uses one alias so household, module_id and enabled are all
// checked against the SAME household_modules row.
func moduleEnabled(alias, household, moduleID string) string {
	return fmt.Sprintf(`@collection.household_modules:%[1]s.household ?= %[2]s && @collection.household_modules:%[1]s.module_id ?= %[3]q && @collection.household_modules:%[1]s.enabled ?= true`,
		alias, household, moduleID)
}
