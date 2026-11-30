package expenses

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// ensureDefaultsOnEnable seeds the default categories, in the same
// transaction, when the module is enabled in a household (D2 in #8).
func ensureDefaultsOnEnable(e *core.RecordEvent) error {
	if err := e.Next(); err != nil {
		return err
	}
	if e.Record.GetString("module_id") != ID || !e.Record.GetBool("enabled") {
		return nil
	}
	return ensureDefaultCategories(e.App, e.Record.GetString("household"))
}

// ensureDefaultCategories is idempotent: a household without categories gets
// all of DefaultCategories; one that has some but lacks the default one
// ("Otros") gets only that one back (or its existing "Otros" is marked as the
// default). Categories deleted on purpose are never recreated.
func ensureDefaultCategories(app core.App, household string) error {
	return app.RunInTransaction(func(tx core.App) error {
		cats, err := tx.FindAllRecords(colCategories, dbx.HashExp{"household": household})
		if err != nil {
			return err
		}
		for _, c := range cats {
			if c.GetBool("is_default") {
				return nil
			}
		}
		collection, err := tx.FindCachedCollectionByNameOrId(colCategories)
		if err != nil {
			return err
		}
		for i, d := range DefaultCategories {
			if len(cats) > 0 && !d.IsDefault {
				continue
			}
			var r *core.Record
			for _, c := range cats {
				if strings.EqualFold(c.GetString("name"), d.Name) {
					r = c
				}
			}
			if r == nil {
				r = core.NewRecord(collection)
				r.Load(map[string]any{"household": household, "name": d.Name, "icon": d.Icon, "order": i})
			}
			r.Set("is_default", d.IsDefault)
			if err := tx.Save(r); err != nil {
				return err
			}
		}
		return nil
	})
}

// validateCategory runs on every write of a category: trimmed name of 1–40
// characters, unique in the household without case, and a household that
// never changes.
func validateCategory(e *core.RecordEvent) error {
	r := e.Record
	if !r.IsNew() && r.Original().GetString("household") != r.GetString("household") {
		return apis.NewBadRequestError("La casa de una categoría no se puede cambiar.", nil)
	}
	name := strings.TrimSpace(r.GetString("name"))
	r.Set("name", name)
	if err := checkText(name, "El nombre de la categoría", "obligatorio", MaxCategory); err != nil {
		return err
	}
	icon := strings.TrimSpace(r.GetString("icon"))
	r.Set("icon", icon)
	if utf8.RuneCountInString(icon) > 16 || strings.IndexFunc(icon, unicode.IsControl) >= 0 {
		return apis.NewBadRequestError("El icono no es válido.", nil)
	}
	if order := r.GetFloat("order"); order < 0 || order > 10000 || order != math.Trunc(order) {
		return apis.NewBadRequestError("El orden de la categoría no es válido.", nil)
	}
	cats, err := e.App.FindAllRecords(colCategories, dbx.HashExp{"household": r.GetString("household")})
	if err != nil {
		return err
	}
	for _, c := range cats {
		if c.Id != r.Id && strings.EqualFold(c.GetString("name"), name) {
			return apis.NewBadRequestError("Ya existe una categoría con ese nombre.", nil)
		}
	}
	return e.Next()
}

// refuseDeleteUsedCategory: only empty categories can be deleted; the module
// route moves the entries first (D2). It is an OnRecordDelete hook, so it runs
// on every delete path (records API, module route, model-level app.Delete).
// PocketBase runs OnRecordDelete handlers before opening its own delete
// transaction, so the hook opens one itself: the entry count and the delete
// (with its cascade) happen in the same transaction, and since PocketBase
// serializes write transactions, no entry can be created between them and
// then removed by the category's cascade (#90). Nested transactions reuse the
// caller's (module route, household cascade). When the category goes because
// its household was deleted (cascade: the household row is already gone in
// that transaction), its entries go too and the check is skipped.
func refuseDeleteUsedCategory(e *core.RecordEvent) error {
	original := e.App
	defer func() { e.App = original }()
	return original.RunInTransaction(func(tx core.App) error {
		e.App = tx
		household := e.Record.GetString("household")
		_, err := tx.FindRecordById("households", household)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return e.Next()
		case err != nil:
			return err
		}
		n, err := tx.CountRecords(colEntries, dbx.HashExp{"household": household, "category": e.Record.Id})
		if err != nil {
			return err
		}
		if n > 0 {
			return apis.NewBadRequestError("La categoría tiene gastos: bórrala desde la app para moverlos a otra categoría.", nil)
		}
		return e.Next()
	})
}

// validateEntry runs on every write of an entry, whatever the path: amount,
// description, date, a category of the same household and, when set or
// changed, a payer who is a member of it. household and created_by never
// change.
func validateEntry(e *core.RecordEvent) error {
	r := e.Record
	var orig *core.Record
	if !r.IsNew() {
		orig = r.Original()
		if orig.GetString("household") != r.GetString("household") {
			return apis.NewBadRequestError("La casa de un gasto no se puede cambiar.", nil)
		}
		if orig.GetString("created_by") != r.GetString("created_by") {
			return apis.NewBadRequestError("Quién creó un gasto no se puede cambiar.", nil)
		}
	}
	household := r.GetString("household")

	if err := checkAmount(r.GetFloat("amount")); err != nil {
		return err
	}

	description := strings.TrimSpace(r.GetString("description"))
	r.Set("description", description)
	if err := checkText(description, "La descripción", "obligatoria", MaxDescription); err != nil {
		return err
	}

	categoryID := r.GetString("category")
	if categoryID == "" {
		return apis.NewBadRequestError("Elige una categoría.", nil)
	}
	category, err := findInHousehold(e.App, colCategories, household, categoryID)
	if err != nil {
		return err
	}
	if category == nil {
		return apis.NewBadRequestError("La categoría no existe.", nil)
	}

	date := r.GetDateTime("date")
	if date.IsZero() {
		return apis.NewBadRequestError("La fecha es obligatoria.", nil)
	}
	if orig == nil || !orig.GetDateTime("date").Equal(date) {
		d := date.Time()
		if d.Before(time.Date(MinYear, 1, 1, 0, 0, 0, 0, time.UTC)) || d.After(time.Now().UTC().AddDate(1, 0, 0)) {
			return apis.NewBadRequestError("La fecha debe estar entre el año 2000 y dentro de un año como máximo.", nil)
		}
	}

	paidBy := r.GetString("paid_by")
	if paidBy != "" && (orig == nil || orig.GetString("paid_by") != paidBy) {
		member, err := isMember(e.App, household, paidBy)
		if err != nil {
			return err
		}
		if !member {
			return apis.NewBadRequestError("La persona que pagó debe ser miembro de la casa.", nil)
		}
	}
	return e.Next()
}

// checkAmount: integer cents from 1 to MaxAmount.
func checkAmount(amount float64) error {
	switch {
	case !(amount > 0):
		return apis.NewBadRequestError("El importe debe ser mayor que 0.", nil)
	case amount != math.Trunc(amount):
		return apis.NewBadRequestError("El importe debe ser un número entero de céntimos.", nil)
	case amount > MaxAmount:
		return apis.NewBadRequestError("El importe no puede superar 999.999,99.", nil)
	}
	return nil
}

// checkText: 1..max characters (runes), no control characters; label starts
// the Spanish message and required agrees with it ("obligatorio"/"obligatoria").
func checkText(s, label, required string, max int) error {
	switch {
	case s == "":
		return apis.NewBadRequestError(label+" es "+required+".", nil)
	case utf8.RuneCountInString(s) > max:
		return apis.NewBadRequestError(fmt.Sprintf("%s no puede superar %d caracteres.", label, max), nil)
	case strings.IndexFunc(s, unicode.IsControl) >= 0:
		return apis.NewBadRequestError(label+" no puede contener caracteres de control.", nil)
	}
	return nil
}

// createEntryRequest sets the authorship from the session (the body cannot
// forge it) and saves the entry and its "expense_created" event in the same
// transaction (D10: category only, no amount nor description).
func createEntryRequest(e *core.RecordRequestEvent) error {
	actor := authUserID(e.Auth)
	e.Record.Set("created_by", actor)
	e.Record.Set("updated_by", actor)
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := e.Next(); err != nil {
			return err
		}
		category, err := tx.FindRecordById(colCategories, e.Record.GetString("category"))
		if err != nil {
			return err
		}
		return activity.Record(tx, e.Record.GetString("household"), actor, ID, "expense_created",
			activity.Ref{Collection: colEntries, ID: e.Record.Id}, "Ha añadido un gasto en "+category.GetString("name"))
	})
}

// updateEntryRequest keeps created_by and sets updated_by to the caller.
func updateEntryRequest(e *core.RecordRequestEvent) error {
	e.Record.Set("created_by", e.Record.Original().GetString("created_by"))
	e.Record.Set("updated_by", authUserID(e.Auth))
	return e.Next()
}

// authUserID is the caller's id when it is a hub user ("" for superusers).
func authUserID(auth *core.Record) string {
	if auth == nil || auth.Collection().Name != "users" {
		return ""
	}
	return auth.Id
}

func isMember(app core.App, household, user string) (bool, error) {
	n, err := app.CountRecords("memberships", dbx.HashExp{"household": household, "user": user})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// findInHousehold returns the record only if it exists and belongs to the
// household (nil otherwise, without telling which).
func findInHousehold(app core.App, collection, household, id string) (*core.Record, error) {
	if id == "" {
		return nil, nil
	}
	r, err := app.FindRecordById(collection, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if r.GetString("household") != household {
		return nil, nil
	}
	return r, nil
}
