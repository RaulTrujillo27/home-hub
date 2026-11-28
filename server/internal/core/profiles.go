package core

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// Profiles (ARCHITECTURE §3.7): household data (owner/admin), the per-household
// member profile (only the member) and the global profile on users (only the
// user, through the collection API guarded by usersUpdateRule).

const (
	maxListItems = 30
	maxItemLen   = 50
)

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// HouseholdPatch holds the household fields to change; nil means unchanged.
type HouseholdPatch struct {
	Name     *string `json:"name"`
	Icon     *string `json:"icon"`
	Timezone *string `json:"timezone"`
	Currency *string `json:"currency"`
}

// UpdateHousehold applies the patch to a household the caller is already
// authorized to manage (see AuthorizeManage), with the creation validations.
func UpdateHousehold(app core.App, household *core.Record, in HouseholdPatch) (*core.Record, error) {
	cur := HouseholdInput{
		Name:     household.GetString("name"),
		Icon:     household.GetString("icon"),
		Timezone: household.GetString("timezone"),
		Currency: household.GetString("currency"),
	}
	for dst, src := range map[*string]*string{&cur.Name: in.Name, &cur.Icon: in.Icon, &cur.Timezone: in.Timezone, &cur.Currency: in.Currency} {
		if src != nil {
			*dst = *src
		}
	}
	cur, err := cur.validate()
	if err != nil {
		return nil, err
	}
	household.Load(map[string]any{"name": cur.Name, "icon": cur.Icon, "timezone": cur.Timezone, "currency": cur.Currency})
	if err := app.Save(household); err != nil {
		return nil, err
	}
	return household, nil
}

// MemberProfilePatch holds the per-household profile fields; nil = unchanged.
type MemberProfilePatch struct {
	Nickname *string `json:"nickname"`
	Relation *string `json:"relation"`
	Color    *string `json:"color"`
}

// UpdateMemberProfile edits the caller's own membership in householdID. Anyone
// who is not a member (platform admins included) gets the same 403 whether the
// household exists or not.
func UpdateMemberProfile(app core.App, actor *core.Record, householdID string, in MemberProfilePatch) (*core.Record, error) {
	m, err := findMembership(app, householdID, actor.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apis.NewForbiddenError("No eres miembro de esta casa", nil)
	}
	if err != nil {
		return nil, err
	}
	if in.Nickname != nil {
		s, err := profileText(*in.Nickname, "El apodo")
		if err != nil {
			return nil, err
		}
		m.Set("nickname", s)
	}
	if in.Relation != nil {
		s, err := profileText(*in.Relation, "La relación")
		if err != nil {
			return nil, err
		}
		m.Set("relation", s)
	}
	if in.Color != nil {
		c := strings.TrimSpace(*in.Color)
		if c != "" && !colorPattern.MatchString(c) {
			return nil, apis.NewBadRequestError("El color debe tener el formato #RRGGBB", nil)
		}
		m.Set("color", c)
	}
	if err := app.Save(m); err != nil {
		return nil, err
	}
	return m, nil
}

// profileText trims an optional short text (≤ maxItemLen runes, no control
// characters); label starts the Spanish error message.
func profileText(s, label string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxItemLen || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", apis.NewBadRequestError(fmt.Sprintf("%s debe tener como máximo %d caracteres", label, maxItemLen), nil)
	}
	return s, nil
}

// registerProfileHooks validates the global profile edits made through the
// users collection API and shows platform_role only to its owner.
func registerProfileHooks(app core.App) {
	app.OnRecordUpdateRequest("users").BindFunc(func(e *core.RecordRequestEvent) error {
		if !e.HasSuperuserAuth() {
			if err := cleanUserProfile(e.Record); err != nil {
				return err
			}
		}
		return e.Next()
	})
	app.OnRecordEnrich("users").BindFunc(func(e *core.RecordEnrichEvent) error {
		if e.RequestInfo != nil && e.RequestInfo.Auth != nil && e.RequestInfo.Auth.Collection().Name == "users" && e.RequestInfo.Auth.Id == e.Record.Id {
			e.Record.Unhide("platform_role")
		}
		return e.Next()
	})
}

// cleanUserProfile normalizes name, allergies and dislikes or returns a 400.
func cleanUserProfile(u *core.Record) error {
	name, err := cleanText(u.GetString("name"), "nombre", 100, true)
	if err != nil {
		return err
	}
	u.Set("name", name)
	for field, label := range map[string]string{"allergies": "alergias", "dislikes": "no me gusta"} {
		items, err := cleanList(u.GetString(field), label)
		if err != nil {
			return err
		}
		u.Set(field, items)
	}
	return nil
}

// cleanList parses a JSON list of short texts, trimming and dropping empties.
func cleanList(raw, label string) ([]string, error) {
	bad := apis.NewBadRequestError(fmt.Sprintf("La lista de %s admite como máximo %d elementos de hasta %d caracteres", label, maxListItems, maxItemLen), nil)
	var in []string
	if raw != "" && raw != "null" {
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return nil, bad
		}
	}
	if len(in) > maxListItems {
		return nil, bad
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s, err := profileText(s, "")
		if err != nil {
			return nil, bad
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}
