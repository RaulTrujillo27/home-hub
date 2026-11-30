package core

import (
	"database/sql"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/mailer"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// Household and membership management (ARCHITECTURE §3.3, §3.7). The handlers
// in households_routes.go only parse the request and call these functions;
// expected errors are returned as Spanish apis errors.

const (
	msgNotAllowed    = "No tienes permiso para gestionar esta casa"
	msgNotMember     = "Esa persona no es miembro de esta casa"
	msgAlreadyMember = "Ya es miembro de esta casa"
	msgSoleOwner     = "Eres el único propietario de la casa: nombra a otro propietario antes de salir"
)

// currencies is the closed list of accepted ISO 4217 codes: the euro, the
// currencies of Spanish-speaking countries and the main world ones. Extend it
// here (with a test) if a household needs another one.
var currencies = []string{
	"EUR", "USD", "GBP", "CHF", "SEK", "NOK", "DKK", "PLN", "CZK", "HUF", "RON", "BGN",
	"MXN", "ARS", "BOB", "BRL", "CLP", "COP", "CRC", "CUP", "DOP", "GTQ", "HNL", "NIO",
	"PAB", "PEN", "PYG", "UYU", "VES", "XAF", "MAD", "CAD", "AUD", "JPY", "CNY",
}

// HouseholdInput is the data needed to create a household.
type HouseholdInput struct {
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Timezone string `json:"timezone"`
	Currency string `json:"currency"`
}

// IsPlatformAdmin reports whether the auth record is a platform admin.
func IsPlatformAdmin(auth *core.Record) bool {
	return auth != nil && auth.Collection().Name == "users" && auth.GetString("platform_role") == "admin"
}

// CreateHousehold validates the input and creates a household. Only platform
// admins may call it; the creator does not become a member.
func CreateHousehold(app core.App, actor *core.Record, in HouseholdInput) (*core.Record, error) {
	if !IsPlatformAdmin(actor) {
		return nil, apis.NewForbiddenError("Solo el admin de plataforma puede crear casas", nil)
	}
	in, err := in.validate()
	if err != nil {
		return nil, err
	}
	return saveHousehold(app, in, actor.Id)
}

// validate returns the cleaned input or a Spanish 400 error.
func (in HouseholdInput) validate() (HouseholdInput, error) {
	name, err := cleanText(in.Name, "nombre", 100, true)
	if err != nil {
		return in, err
	}
	icon, err := cleanText(in.Icon, "icono", 32, false)
	if err != nil {
		return in, err
	}
	tz := strings.TrimSpace(in.Timezone)
	if _, err := time.LoadLocation(tz); err != nil || tz == "" || tz == "Local" {
		return in, apis.NewBadRequestError("La zona horaria no es válida (usa una zona IANA, p. ej. Europe/Madrid)", nil)
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if !slices.Contains(currencies, currency) {
		return in, apis.NewBadRequestError("La moneda no es válida (usa un código ISO 4217, p. ej. EUR)", nil)
	}
	return HouseholdInput{Name: name, Icon: icon, Timezone: tz, Currency: currency}, nil
}

// saveHousehold saves an already validated household.
func saveHousehold(app core.App, in HouseholdInput, createdBy string) (*core.Record, error) {
	c, err := app.FindCachedCollectionByNameOrId("households")
	if err != nil {
		return nil, err
	}
	h := core.NewRecord(c)
	h.Load(map[string]any{"name": in.Name, "icon": in.Icon, "timezone": in.Timezone, "currency": in.Currency, "created_by": createdBy})
	if err := app.Save(h); err != nil {
		return nil, err
	}
	return h, nil
}

// AuthorizeManage checks that actor may manage the members of householdID:
// platform admins (404 if the household does not exist) and owners of that
// household. Everyone else gets the same 403 whether the household exists or
// not, so non-admins cannot probe which households exist.
func AuthorizeManage(app core.App, actor *core.Record, householdID string) (*core.Record, error) {
	if IsPlatformAdmin(actor) {
		h, err := app.FindRecordById("households", householdID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, apis.NewNotFoundError("La casa no existe", nil)
		}
		return h, err
	}
	m, err := findMembership(app, householdID, actor.Id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && m.GetString("role") != "owner") {
		return nil, apis.NewForbiddenError(msgNotAllowed, nil)
	}
	if err != nil {
		return nil, err
	}
	return app.FindRecordById("households", householdID)
}

// AuthorizeRemoveMember checks that actor may remove userID from
// householdID: whoever may manage it (AuthorizeManage), or any member of the
// household removing themselves (leaving it). Non-members get the same 403
// whether the household exists or not.
func AuthorizeRemoveMember(app core.App, actor *core.Record, householdID, userID string) (*core.Record, error) {
	if userID != actor.Id || IsPlatformAdmin(actor) {
		return AuthorizeManage(app, actor, householdID)
	}
	_, err := findMembership(app, householdID, actor.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apis.NewForbiddenError(msgNotAllowed, nil)
	}
	if err != nil {
		return nil, err
	}
	return app.FindRecordById("households", householdID)
}

// AddMember adds the account with this email to the household as a member,
// creating the account if needed. Account and membership are saved in a single
// transaction. It returns the new membership and the user; the caller sends
// the welcome email.
func AddMember(app core.App, household, actor *core.Record, email, name string) (membership, user *core.Record, err error) {
	if email, name, err = validateAccount(email, name); err != nil {
		return nil, nil, err
	}
	err = app.RunInTransaction(func(tx core.App) error {
		u, created, ferr := findOrCreateUser(tx, email, name)
		switch {
		case ferr != nil:
			return ferr
		case !created:
			if _, merr := findMembership(tx, household.Id, u.Id); merr == nil {
				return apis.NewBadRequestError(msgAlreadyMember, nil)
			} else if !errors.Is(merr, sql.ErrNoRows) {
				return merr
			}
		}
		c, cerr := tx.FindCachedCollectionByNameOrId("memberships")
		if cerr != nil {
			return cerr
		}
		m := core.NewRecord(c)
		m.Load(map[string]any{"user": u.Id, "household": household.Id, "role": "member", "added_by": actor.Id})
		if cerr = tx.Save(m); cerr != nil {
			// A concurrent add won between the check and the insert: the
			// UNIQUE(user, household) index rejects it; answer as a duplicate.
			if _, merr := findMembership(tx, household.Id, u.Id); merr == nil {
				return apis.NewBadRequestError(msgAlreadyMember, nil)
			}
			return cerr
		}
		membership, user = m, u
		// A platform admin who is not a member has no name to show in the feed:
		// record no actor and a sentence that stands on its own.
		actorID, verb := actor.Id, "Ha añadido"
		if _, aerr := findMembership(tx, household.Id, actor.Id); errors.Is(aerr, sql.ErrNoRows) && IsPlatformAdmin(actor) {
			actorID, verb = "", "El administrador ha añadido"
		} else if aerr != nil && !errors.Is(aerr, sql.ErrNoRows) {
			return aerr
		}
		return activity.Record(tx, household.Id, actorID, "", "member_added",
			activity.Ref{Collection: "users", ID: u.Id}, fmt.Sprintf("%s a %s a la casa", verb, displayName(u)))
	})
	if err != nil {
		return nil, nil, err
	}
	return membership, user, nil
}

// RemoveMember deletes a membership (never the account); authorize the actor
// first with AuthorizeRemoveMember. An owner cannot remove another owner, and
// the sole owner cannot leave; a platform admin may leave a household without
// owner (it is then managed by the admin).
func RemoveMember(app core.App, household, actor *core.Record, userID string) error {
	return app.RunInTransaction(func(tx core.App) error {
		m, err := findMembership(tx, household.Id, userID)
		if errors.Is(err, sql.ErrNoRows) {
			return apis.NewNotFoundError(msgNotMember, nil)
		}
		if err != nil {
			return err
		}
		// Managing owners is admin-only (§3.7): an owner may remove members
		// and themselves, never another owner.
		if userID != actor.Id && !IsPlatformAdmin(actor) && m.GetString("role") == "owner" {
			return apis.NewForbiddenError("Solo el administrador puede quitar a un owner", nil)
		}
		if userID == actor.Id && !IsPlatformAdmin(actor) && m.GetString("role") == "owner" {
			owners, err := tx.CountRecords("memberships", dbx.HashExp{"household": household.Id, "role": "owner"})
			if err != nil {
				return err
			}
			if owners <= 1 {
				return apis.NewBadRequestError(msgSoleOwner, nil)
			}
		}
		if err := tx.Delete(m); err != nil {
			return err
		}
		summary := "Ha salido de la casa"
		if userID != actor.Id {
			u, err := tx.FindRecordById("users", userID)
			if err != nil {
				return err
			}
			summary = fmt.Sprintf("Ha quitado a %s de la casa", displayName(u))
		}
		return activity.Record(tx, household.Id, actor.Id, "", "member_removed",
			activity.Ref{Collection: "users", ID: userID}, summary)
	})
}

// displayName is the account name for activity summaries (never the email).
func displayName(u *core.Record) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, u.GetString("name"))
	if name := strings.TrimSpace(clean); name != "" {
		return name
	}
	return "un miembro"
}

// SetMemberRole changes a member's role (owner|member). Platform admins only.
func SetMemberRole(app core.App, actor *core.Record, householdID, userID, role string) (*core.Record, error) {
	if !IsPlatformAdmin(actor) {
		return nil, apis.NewForbiddenError("Solo el admin de plataforma puede cambiar roles", nil)
	}
	household, err := AuthorizeManage(app, actor, householdID)
	if err != nil {
		return nil, err
	}
	if role != "owner" && role != "member" {
		return nil, apis.NewBadRequestError("El rol debe ser owner o member", nil)
	}
	m, err := findMembership(app, household.Id, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apis.NewNotFoundError(msgNotMember, nil)
	}
	if err != nil {
		return nil, err
	}
	m.Set("role", role)
	if err := app.Save(m); err != nil {
		return nil, err
	}
	return m, nil
}

// AppLink is the public URL of the web app: HUB_PUBLIC_URL, or PocketBase's
// application URL setting when it is not set.
func AppLink(app core.App) string {
	link := strings.TrimSpace(os.Getenv("HUB_PUBLIC_URL"))
	if link == "" {
		link = app.Settings().Meta.AppURL
	}
	return strings.TrimRight(link, "/")
}

// SendWelcome emails the new member a Spanish welcome with the app link.
func SendWelcome(app core.App, household, actor, user *core.Record, link string) error {
	s := app.Settings().Meta
	esc := html.EscapeString
	body := fmt.Sprintf(`<p>Hola %s:</p>
<p>%s te ha añadido a la casa <strong>%s</strong> en %s.</p>
<p>Para entrar, abre <a href="%s">%s</a>, escribe este email y te enviaremos un código de acceso. No necesitas contraseña.</p>
<p><i>Si no esperabas este correo, puedes ignorarlo.</i></p>`,
		esc(user.GetString("name")), esc(actor.GetString("name")), esc(household.GetString("name")), esc(s.AppName), esc(link), esc(link))
	return app.NewMailClient().Send(&mailer.Message{
		From:    mail.Address{Name: s.SenderName, Address: s.SenderAddress},
		To:      []mail.Address{{Address: user.Email()}},
		Subject: fmt.Sprintf("Te han añadido a «%s» en %s", household.GetString("name"), s.AppName),
		HTML:    body,
	})
}

// validateAccount normalizes the email and cleans the name of a new account.
func validateAccount(email, name string) (string, string, error) {
	email = NormalizeEmail(email)
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return "", "", apis.NewBadRequestError("El email no es válido", nil)
	}
	name, err := cleanText(name, "nombre", 100, true)
	return email, name, err
}

// findOrCreateUser returns the account with this (validated) email, creating
// it with name when it does not exist. An existing account is left untouched.
func findOrCreateUser(tx core.App, email, name string) (*core.Record, bool, error) {
	u, err := tx.FindAuthRecordByEmail("users", email)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return u, false, err
	}
	if u, err = NewUser(tx, email, name); err != nil {
		return nil, false, err
	}
	if err = tx.Save(u); err != nil {
		return nil, false, err
	}
	return u, true, nil
}

func findMembership(app core.App, householdID, userID string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("memberships", "household = {:h} && user = {:u}",
		dbx.Params{"h": householdID, "u": userID})
}

// cleanText trims s and rejects control characters (no header injection in
// the email subject) and values longer than max runes.
func cleanText(s, field string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	bad := (required && s == "") || utf8.RuneCountInString(s) > max ||
		strings.IndexFunc(s, unicode.IsControl) >= 0
	if bad && required {
		return "", apis.NewBadRequestError(fmt.Sprintf("El %s es obligatorio y debe tener como máximo %d caracteres", field, max), nil)
	}
	if bad {
		return "", apis.NewBadRequestError(fmt.Sprintf("El %s debe tener como máximo %d caracteres", field, max), nil)
	}
	return s, nil
}
