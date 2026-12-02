package shopping

import (
	"database/sql"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// NewItem is a product to add through the Service. Only Name is required;
// Quantity 0 means "no quantity" (D9).
type NewItem struct {
	Name     string
	Quantity float64
	Unit     string
	Category string
	Note     string
}

// AddItemsInput is a request to add products to a household list.
type AddItemsInput struct {
	HouseholdID string
	// ListID is a list of the household; "" means the default list.
	ListID string
	// ActorID is the user on whose behalf the items are added.
	ActorID string
	// Source is the origin of the items (#160): SourceRecipe (also "", what
	// meals sends) or SourceManual, saved exactly like an add by hand (no
	// SourceRef, no activity event; D7 of #157). Anything else is a 400.
	Source string
	// SourceRef identifies the origin (e.g. the recipe id), up to 100 chars.
	// Only with SourceRecipe.
	SourceRef string
	Items     []NewItem
}

// Service is the public API of the shopping module: the only thing other
// modules (meals, E7) may use, after declaring "shopping" as a dependency.
type Service interface {
	// AddItems adds items with the given source ("recipe" by default) to a
	// list of the household in one transaction and returns their ids. The actor must be a member of
	// the household with the module enabled. Pass the transaction app when
	// called inside one. Errors are *router.ApiError with a Spanish message
	// (403 no access or module disabled, 400 invalid input) or unexpected.
	AddItems(app core.App, in AddItemsInput) ([]string, error)
	// Lists returns the household's lists ordered by position (the default
	// list is the one with IsDefault). Read-only: it never creates the
	// default list. Same authorization and errors as AddItems.
	Lists(app core.App, householdID, actorID string) ([]List, error)
	// PendingItems returns the unchecked items of a list of the household
	// ("" = the default list; none if it does not exist yet), ordered by
	// creation. 400 if the list is not of the household. Same authorization
	// and errors as AddItems.
	PendingItems(app core.App, householdID, listID, actorID string) ([]PendingItem, error)
}

// List is a shopping list as seen by other modules.
type List struct {
	ID        string
	Name      string
	IsDefault bool
}

// PendingItem is an unchecked product as seen by other modules (Quantity 0
// means "no quantity").
type PendingItem struct {
	ID       string
	Name     string
	Quantity float64
	Unit     string
}

// NewService returns the shopping Service.
func NewService() Service { return service{} }

type service struct{}

// authorizeActor checks that actorID is a member of the household with the
// module enabled (403 otherwise) and returns the user.
func authorizeActor(app core.App, householdID, actorID string) (*core.Record, error) {
	actor, err := app.FindRecordById("users", actorID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apis.NewForbiddenError("No tienes acceso a esta casa", nil)
	}
	if err != nil {
		return nil, err
	}
	if err := hubcore.AuthorizeModule(app, actor, householdID, ID); err != nil {
		return nil, err
	}
	return actor, nil
}

func (service) Lists(app core.App, householdID, actorID string) ([]List, error) {
	if _, err := authorizeActor(app, householdID, actorID); err != nil {
		return nil, err
	}
	rows, err := app.FindRecordsByFilter(colLists, "household = {:h}", "position,created", 0, 0, dbx.Params{"h": householdID})
	if err != nil {
		return nil, err
	}
	out := make([]List, len(rows))
	for i, r := range rows {
		out[i] = List{ID: r.Id, Name: r.GetString("name"), IsDefault: r.GetBool("is_default")}
	}
	return out, nil
}

func (service) PendingItems(app core.App, householdID, listID, actorID string) ([]PendingItem, error) {
	if _, err := authorizeActor(app, householdID, actorID); err != nil {
		return nil, err
	}
	var list *core.Record
	if listID == "" {
		r, err := app.FindFirstRecordByFilter(colLists, "household = {:h} && is_default = true", dbx.Params{"h": householdID})
		if errors.Is(err, sql.ErrNoRows) {
			return []PendingItem{}, nil
		}
		if err != nil {
			return nil, err
		}
		list = r
	} else {
		r, err := findInHousehold(app, colLists, householdID, listID)
		if err != nil {
			return nil, err
		}
		if r == nil {
			return nil, apis.NewBadRequestError(msgListNotFound, nil)
		}
		list = r
	}
	rows, err := app.FindRecordsByFilter(colItems, "household = {:h} && list = {:l} && checked = false", "created", 0, 0,
		dbx.Params{"h": householdID, "l": list.Id})
	if err != nil {
		return nil, err
	}
	out := make([]PendingItem, len(rows))
	for i, r := range rows {
		out[i] = PendingItem{ID: r.Id, Name: r.GetString("name"), Quantity: r.GetFloat("quantity"), Unit: r.GetString("unit")}
	}
	return out, nil
}

func (service) AddItems(app core.App, in AddItemsInput) ([]string, error) {
	actor, err := authorizeActor(app, in.HouseholdID, in.ActorID)
	if err != nil {
		return nil, err
	}
	if len(in.Items) == 0 {
		return nil, apis.NewBadRequestError("No hay productos que añadir.", nil)
	}
	if len(in.Items) > MaxOps {
		return nil, apis.NewBadRequestError(fmt.Sprintf("Se pueden añadir como máximo %d productos a la vez.", MaxOps), nil)
	}
	source := in.Source
	if source == "" {
		source = SourceRecipe
	}
	switch {
	case source != SourceRecipe && source != SourceManual:
		return nil, apis.NewBadRequestError("El origen de los productos no es válido.", nil)
	case source == SourceManual && in.SourceRef != "":
		return nil, apis.NewBadRequestError("Los productos añadidos a mano no llevan referencia de origen.", nil)
	case utf8.RuneCountInString(in.SourceRef) > 100:
		return nil, apis.NewBadRequestError("La referencia de origen es demasiado larga.", nil)
	}
	fields := make([]itemFields, len(in.Items))
	for i, it := range in.Items {
		f, reason := serviceFields(it)
		if reason != "" {
			return nil, apis.NewBadRequestError(fmt.Sprintf("Producto %d: %s", i+1, reason), nil)
		}
		fields[i] = f
	}

	var ids []string
	err = app.RunInTransaction(func(tx core.App) error {
		list, err := targetList(tx, in.HouseholdID, in.ListID)
		if err != nil {
			return err
		}
		if list == nil {
			return apis.NewBadRequestError(msgListNotFound, nil)
		}
		for _, f := range fields {
			if f.category == "" {
				if f.category, err = rememberedCategory(tx, in.HouseholdID, f.name); err != nil {
					return err
				}
			}
			item, err := newItem(tx, "", in.HouseholdID, list.Id, actor.Id, source, in.SourceRef, f)
			if err != nil {
				return err
			}
			if err := tx.Save(item); err != nil {
				return err
			}
			if err := rememberProduct(tx, in.HouseholdID, f.name, f.category, f.unit, true); err != nil {
				return err
			}
			ids = append(ids, item.Id)
		}
		if source == SourceManual {
			// Like an add by hand (sync), which records no activity event.
			return nil
		}
		return activity.Record(tx, in.HouseholdID, actor.Id, ID, "items_added", activity.Ref{Collection: colLists, ID: list.Id},
			fmt.Sprintf("Ha añadido %s a «%s» desde una receta", products(len(fields)), list.GetString("name")))
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// serviceFields validates a NewItem like a sync create.
func serviceFields(it NewItem) (itemFields, string) {
	f := itemFields{set: map[string]bool{"name": true}}
	var reason string
	if f.name, reason = cleanName(it.Name); reason != "" {
		return f, reason
	}
	if f.quantity, reason = cleanQuantity(it.Quantity); reason != "" {
		return f, reason
	}
	if f.unit, reason = cleanUnit(it.Unit); reason != "" {
		return f, reason
	}
	if f.category, reason = cleanCategory(it.Category); reason != "" {
		return f, reason
	}
	if f.note, reason = cleanNote(it.Note); reason != "" {
		return f, reason
	}
	for k, v := range map[string]bool{"quantity": f.quantity != 0, "unit": f.unit != "", "category": f.category != "", "note": f.note != ""} {
		if v {
			f.set[k] = true
		}
	}
	return f, ""
}

func products(n int) string {
	if n == 1 {
		return "1 producto"
	}
	return fmt.Sprintf("%d productos", n)
}

// ClearChecked deletes, in one transaction, the checked items of a list of
// the household and records "checked_cleared" when there were any (D4: any
// member). It returns how many were deleted.
func ClearChecked(app core.App, household, listID, actor string) (int, error) {
	var n int
	err := app.RunInTransaction(func(tx core.App) error {
		list, err := findInHousehold(tx, colLists, household, listID)
		if err != nil {
			return err
		}
		if list == nil {
			return apis.NewNotFoundError(msgListNotFound, nil)
		}
		items, err := tx.FindAllRecords(colItems, dbx.HashExp{"household": household, "list": list.Id, "checked": true})
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := tx.Delete(it); err != nil {
				return err
			}
		}
		n = len(items)
		if n == 0 {
			return nil
		}
		return activity.Record(tx, household, actor, ID, "checked_cleared", activity.Ref{Collection: colLists, ID: list.Id},
			fmt.Sprintf("Ha vaciado los marcados de «%s» (%s)", list.GetString("name"), products(n)))
	})
	return n, err
}

// MaxSuggestions is the number of suggestions returned.
const MaxSuggestions = 10

// Suggestions returns the household's remembered products whose name
// contains q (case-insensitive), most used first (D8).
func Suggestions(app core.App, household, q string) ([]*core.Record, error) {
	if utf8.RuneCountInString(q) > MaxName {
		return nil, apis.NewBadRequestError("La búsqueda es demasiado larga.", nil)
	}
	filter, params := "household = {:h}", dbx.Params{"h": household}
	if key := normalizeKey(q); key != "" {
		filter += " && name_key ~ {:q}"
		params["q"] = key
	}
	rows, err := app.FindRecordsByFilter(colSuggestions, filter, "-uses,-last_used", MaxSuggestions, 0, params)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []*core.Record{}
	}
	return rows, nil
}

// DeleteSuggestion forgets one remembered product of the household.
func DeleteSuggestion(app core.App, household, id string) error {
	r, err := findInHousehold(app, colSuggestions, household, id)
	if err != nil {
		return err
	}
	if r == nil {
		return apis.NewNotFoundError("Esa sugerencia no existe en esta casa.", nil)
	}
	return app.Delete(r)
}

// SetCategoryOrder stores the household's category order (D2): every
// category exactly once.
func SetCategoryOrder(app core.App, household string, order []string) error {
	if !isCategoryPermutation(order) {
		return apis.NewBadRequestError("El orden debe incluir cada categoría una sola vez.", nil)
	}
	return app.RunInTransaction(func(tx core.App) error {
		r, err := tx.FindFirstRecordByFilter(colOrder, "household = {:h}", dbx.Params{"h": household})
		if errors.Is(err, sql.ErrNoRows) {
			c, cerr := tx.FindCachedCollectionByNameOrId(colOrder)
			if cerr != nil {
				return cerr
			}
			r, err = core.NewRecord(c), nil
			r.Set("household", household)
		}
		if err != nil {
			return err
		}
		r.Set("order", order)
		return tx.Save(r)
	})
}
