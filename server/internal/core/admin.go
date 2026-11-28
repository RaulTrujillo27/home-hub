package core

import (
	"cmp"
	"slices"
	"strings"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// Read-only lists for the admin panel (ARCHITECTURE §3.7). Collection rules
// only show the households you are a member of; these routes give the platform
// admin the overview (who is in which household) without household content.
// Users expose only name, email, sign-up date and households; household
// members add role and nickname (how the household calls them).

const msgAdminOnlyLists = "Solo el admin de plataforma puede ver todas las casas y usuarios"

// AdminMember is a member as listed in AdminHousehold.
type AdminMember struct {
	UserID   string `json:"userId"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	Nickname string `json:"nickname"`
}

// AdminHousehold is a household with its members.
type AdminHousehold struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Icon     string        `json:"icon"`
	Timezone string        `json:"timezone"`
	Currency string        `json:"currency"`
	Created  string        `json:"created"`
	Members  []AdminMember `json:"members"`
}

// AdminUserHousehold is a household as listed in AdminUser.
type AdminUserHousehold struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// AdminUser is what the admin sees of an account.
type AdminUser struct {
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	Email      string               `json:"email"`
	Created    string               `json:"created"`
	Households []AdminUserHousehold `json:"households"`
}

// membershipRow is one membership joined with its user and household.
type membershipRow struct {
	Household     string `db:"household"`
	HouseholdName string `db:"household_name"`
	User          string `db:"user"`
	Name          string `db:"name"`
	Email         string `db:"email"`
	Role          string `db:"role"`
	Nickname      string `db:"nickname"`
}

func requireAdminLists(actor *core.Record) error {
	if !IsPlatformAdmin(actor) {
		return apis.NewForbiddenError(msgAdminOnlyLists, nil)
	}
	return nil
}

// byName orders case-insensitively by name, then by id for a stable result.
func byName(aName, aID, bName, bID string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(aName), strings.ToLower(bName)), cmp.Compare(aID, bID))
}

// allMemberships returns every membership, oldest first, in a single query.
func allMemberships(app core.App) ([]membershipRow, error) {
	var rows []membershipRow
	err := app.DB().NewQuery(`SELECT m.[[household]] AS household, h.[[name]] AS household_name,
			m.[[user]] AS user, u.[[name]] AS name, u.[[email]] AS email, m.[[role]] AS role, m.[[nickname]] AS nickname
		FROM {{memberships}} m
		JOIN {{users}} u ON u.[[id]] = m.[[user]]
		JOIN {{households}} h ON h.[[id]] = m.[[household]]
		ORDER BY m.[[joined_at]], m.[[id]]`).All(&rows)
	return rows, err
}

// ListAdminHouseholds returns every household (also those without members),
// sorted by name, each with its members in the order they joined.
func ListAdminHouseholds(app core.App, actor *core.Record) ([]AdminHousehold, error) {
	if err := requireAdminLists(actor); err != nil {
		return nil, err
	}
	records, err := app.FindAllRecords("households")
	if err != nil {
		return nil, err
	}
	rows, err := allMemberships(app)
	if err != nil {
		return nil, err
	}
	members := map[string][]AdminMember{}
	for _, r := range rows {
		members[r.Household] = append(members[r.Household], AdminMember{UserID: r.User, Name: r.Name, Email: r.Email, Role: r.Role, Nickname: r.Nickname})
	}
	out := make([]AdminHousehold, 0, len(records))
	for _, r := range records {
		m := members[r.Id]
		if m == nil {
			m = []AdminMember{}
		}
		out = append(out, AdminHousehold{
			ID:       r.Id,
			Name:     r.GetString("name"),
			Icon:     r.GetString("icon"),
			Timezone: r.GetString("timezone"),
			Currency: r.GetString("currency"),
			Created:  r.GetString("created"),
			Members:  m,
		})
	}
	slices.SortFunc(out, func(a, b AdminHousehold) int { return byName(a.Name, a.ID, b.Name, b.ID) })
	return out, nil
}

// ListAdminUsers returns every account sorted by name, with its households
// sorted by name. Only name, email, sign-up date and households.
func ListAdminUsers(app core.App, actor *core.Record) ([]AdminUser, error) {
	if err := requireAdminLists(actor); err != nil {
		return nil, err
	}
	records, err := app.FindAllRecords("users")
	if err != nil {
		return nil, err
	}
	rows, err := allMemberships(app)
	if err != nil {
		return nil, err
	}
	households := map[string][]AdminUserHousehold{}
	for _, r := range rows {
		households[r.User] = append(households[r.User], AdminUserHousehold{ID: r.Household, Name: r.HouseholdName, Role: r.Role})
	}
	out := make([]AdminUser, 0, len(records))
	for _, r := range records {
		h := households[r.Id]
		if h == nil {
			h = []AdminUserHousehold{}
		}
		slices.SortFunc(h, func(a, b AdminUserHousehold) int { return byName(a.Name, a.ID, b.Name, b.ID) })
		out = append(out, AdminUser{
			ID:         r.Id,
			Name:       r.GetString("name"),
			Email:      r.Email(),
			Created:    r.GetString("created"),
			Households: h,
		})
	}
	slices.SortFunc(out, func(a, b AdminUser) int { return byName(a.Name, a.ID, b.Name, b.ID) })
	return out, nil
}
