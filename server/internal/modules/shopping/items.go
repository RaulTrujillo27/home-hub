package shopping

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// User-facing reasons (Spanish) shared by the sync route and the Service.
const (
	msgListNotFound = "Esa lista no existe en esta casa."
)

// editableFields are the item fields a client may set, in validation order.
var editableFields = []string{"list", "name", "quantity", "unit", "category", "note", "checked"}

// lockedFields exist on an item but are set only by the server.
var lockedFields = []string{"id", "household", "added_by", "source", "source_ref", "checked_by", "checked_at", "rev", "versions", "created", "updated", "collectionId", "collectionName"}

// itemFields are validated, normalized client values; set says which ones
// the operation carries.
type itemFields struct {
	set      map[string]bool
	list     string
	name     string
	quantity float64
	unit     string
	category string
	note     string
	checked  bool
}

// parseFields validates raw client fields. It returns a Spanish reason when
// they are not acceptable.
func parseFields(raw map[string]any) (itemFields, string) {
	f := itemFields{set: map[string]bool{}}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if slices.Contains(lockedFields, k) {
			return f, fmt.Sprintf("El campo «%s» no se puede modificar.", k)
		}
		if !slices.Contains(editableFields, k) {
			return f, fmt.Sprintf("Campo desconocido: «%s».", k)
		}
	}
	invalid := func(k string) string { return fmt.Sprintf("El campo «%s» no es válido.", k) }
	for _, k := range editableFields {
		v, ok := raw[k]
		if !ok {
			continue
		}
		f.set[k] = true
		var reason string
		switch k {
		case "quantity":
			switch n := v.(type) {
			case nil:
				f.quantity = 0
			case float64:
				f.quantity, reason = cleanQuantity(n)
			default:
				return f, invalid(k)
			}
		case "checked":
			b, isBool := v.(bool)
			if !isBool {
				return f, invalid(k)
			}
			f.checked = b
		default:
			s, isString := v.(string)
			if v == nil {
				s, isString = "", true
			}
			if !isString {
				return f, invalid(k)
			}
			switch k {
			case "list":
				f.list = strings.TrimSpace(s)
			case "name":
				f.name, reason = cleanName(s)
			case "unit":
				f.unit, reason = cleanUnit(s)
			case "category":
				f.category, reason = cleanCategory(s)
			case "note":
				f.note, reason = cleanNote(s)
			}
		}
		if reason != "" {
			return f, reason
		}
	}
	return f, ""
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

func cleanName(s string) (string, string) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", "El nombre es obligatorio."
	case utf8.RuneCountInString(s) > MaxName:
		return "", fmt.Sprintf("El nombre no puede tener más de %d caracteres.", MaxName)
	case hasControl(s):
		return "", "El nombre tiene caracteres no válidos."
	}
	return s, ""
}

func cleanQuantity(q float64) (float64, string) {
	if math.IsNaN(q) || q < 0 || q > MaxQuantity {
		return 0, "La cantidad debe estar entre 0 y 99999."
	}
	return q, ""
}

func cleanUnit(s string) (string, string) {
	s = strings.TrimSpace(s)
	switch {
	case utf8.RuneCountInString(s) > MaxUnit:
		return "", fmt.Sprintf("La unidad no puede tener más de %d caracteres.", MaxUnit)
	case hasControl(s):
		return "", "La unidad tiene caracteres no válidos."
	}
	return s, ""
}

func cleanCategory(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s != "" && !slices.Contains(Categories, s) {
		return "", "Categoría no válida."
	}
	return s, ""
}

func cleanNote(s string) (string, string) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxNote {
		return "", fmt.Sprintf("La nota no puede tener más de %d caracteres.", MaxNote)
	}
	return s, ""
}

// ensureDefaultList returns the household's default list, creating "Súper"
// if it has none (idempotent; a unique index backs it).
func ensureDefaultList(app core.App, household string) (*core.Record, error) {
	r, err := app.FindFirstRecordByFilter(colLists, "household = {:h} && is_default = true", dbx.Params{"h": household})
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	c, err := app.FindCachedCollectionByNameOrId(colLists)
	if err != nil {
		return nil, err
	}
	r = core.NewRecord(c)
	r.Load(map[string]any{"household": household, "name": DefaultListName, "is_default": true, "position": 0})
	if err := app.Save(r); err != nil {
		return nil, err
	}
	return r, nil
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

// targetList resolves the list of a new item: the default one when empty.
// It returns nil when the list is not of this household.
func targetList(app core.App, household, listID string) (*core.Record, error) {
	if listID == "" {
		return ensureDefaultList(app, household)
	}
	return findInHousehold(app, colLists, household, listID)
}

// normalizeKey is the suggestion key: lower case, single spaces.
func normalizeKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// findSuggestion returns the household's suggestion for name, or nil.
func findSuggestion(app core.App, household, name string) (*core.Record, error) {
	r, err := app.FindFirstRecordByFilter(colSuggestions, "household = {:h} && name_key = {:k}",
		dbx.Params{"h": household, "k": normalizeKey(name)})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// rememberProduct updates the household history used by suggestions (D8):
// latest spelling, category and unit; used counts one more purchase.
func rememberProduct(app core.App, household, name, category, unit string, used bool) error {
	r, err := findSuggestion(app, household, name)
	if err != nil {
		return err
	}
	if r == nil {
		c, err := app.FindCachedCollectionByNameOrId(colSuggestions)
		if err != nil {
			return err
		}
		r = core.NewRecord(c)
		r.Load(map[string]any{"household": household, "name_key": normalizeKey(name), "uses": 0})
	}
	r.Set("name", name)
	if category != "" {
		r.Set("category", category)
	}
	if unit != "" {
		r.Set("unit", unit)
	}
	if used || r.IsNew() {
		r.Set("uses", r.GetInt("uses")+1)
	}
	r.Set("last_used", types.NowDateTime())
	return app.Save(r)
}

// rememberedCategory is the category last used for name in the household
// (D2: remember the category per product), or "".
func rememberedCategory(app core.App, household, name string) (string, error) {
	r, err := findSuggestion(app, household, name)
	if err != nil || r == nil {
		return "", err
	}
	return r.GetString("category"), nil
}

// newItem builds an unsaved item with revision 1.
func newItem(app core.App, id, household, listID, actor, source, sourceRef string, f itemFields) (*core.Record, error) {
	c, err := app.FindCachedCollectionByNameOrId(colItems)
	if err != nil {
		return nil, err
	}
	r := core.NewRecord(c)
	if id != "" {
		r.Id = id
	}
	versions := map[string]int{}
	for k := range f.set {
		versions[k] = 1
	}
	r.Load(map[string]any{
		"household":  household,
		"list":       listID,
		"name":       f.name,
		"quantity":   f.quantity,
		"unit":       f.unit,
		"category":   f.category,
		"note":       f.note,
		"added_by":   actor,
		"source":     source,
		"source_ref": sourceRef,
		"rev":        1,
		"versions":   versions,
	})
	if f.checked {
		r.Set("checked", true)
		r.Set("checked_by", actor)
		r.Set("checked_at", types.NowDateTime())
	}
	return r, nil
}
