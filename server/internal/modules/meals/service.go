package meals

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// SourceRef marks the shopping items sent by this module.
const SourceRef = "meals"

const msgListNotFound = "Esa lista no existe en esta casa."

// slotOrder sorts the meals of a day: lunch, then dinner.
var slotOrder = map[string]int{SlotLunch: 0, SlotDinner: 1}

// entriesBetween returns the dishes of the household whose day, in loc, is
// in [start, end], sorted by day, meal and position. Days are read in the
// household's current timezone (stored at 12:00 local, so a timezone change
// keeps them on their day).
func entriesBetween(app core.App, household string, loc *time.Location, start, end Day) ([]*core.Record, error) {
	lo, hi := start.Stored(loc).Add(-24*time.Hour), end.Stored(loc).Add(24*time.Hour)
	rows, err := app.FindRecordsByFilter(colEntries, "household = {:h} && day >= {:lo} && day <= {:hi}", "", 0, 0,
		dbx.Params{"h": household, "lo": lo.Format(dbDate), "hi": hi.Format(dbDate)})
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r *core.Record) bool {
		d := DayIn(r.GetDateTime("day").Time(), loc)
		return d.Before(start) || d.After(end)
	})
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if da, db := a.GetDateTime("day").Time(), b.GetDateTime("day").Time(); !da.Equal(db) {
			return da.Before(db)
		}
		if sa, sb := slotOrder[a.GetString("slot")], slotOrder[b.GetString("slot")]; sa != sb {
			return sa < sb
		}
		return a.GetInt("position") < b.GetInt("position")
	})
	return rows, nil
}

// CopyResult is the answer of CopyWeek.
type CopyResult struct {
	Copied int    `json:"copied"`
	Week   string `json:"week"`
}

// CopyWeek (D8) copies the dishes of the week before the one of week (any
// day; weeks run Monday to Sunday in the household's timezone) into the
// meals of that week that have no dish yet; planned meals are never touched.
// Copies keep weekday, meal, position, recipe or text and servings.
func CopyWeek(app core.App, household, actor, week string) (*CopyResult, error) {
	d, ok := ParseDay(week)
	if !ok {
		return nil, apis.NewBadRequestError("La semana no es válida.", nil)
	}
	loc, err := householdLocation(app, household)
	if err != nil {
		return nil, err
	}
	target := d.Monday()
	source := target.AddDays(-7)
	res := &CopyResult{Week: target.String()}
	err = app.RunInTransaction(func(tx core.App) error {
		planned, err := entriesBetween(tx, household, loc, target, target.AddDays(6))
		if err != nil {
			return err
		}
		busy := map[string]bool{}
		for _, r := range planned {
			busy[DayIn(r.GetDateTime("day").Time(), loc).String()+r.GetString("slot")] = true
		}
		previous, err := entriesBetween(tx, household, loc, source, source.AddDays(6))
		if err != nil {
			return err
		}
		c, err := tx.FindCachedCollectionByNameOrId(colEntries)
		if err != nil {
			return err
		}
		for _, r := range previous {
			day := target.AddDays(daysBetween(source, DayIn(r.GetDateTime("day").Time(), loc)))
			if busy[day.String()+r.GetString("slot")] {
				continue
			}
			copied := core.NewRecord(c)
			copied.Load(map[string]any{
				"household": household, "day": day.Stored(loc), "slot": r.GetString("slot"), "position": r.GetInt("position"),
				"recipe": r.GetString("recipe"), "text": r.GetString("text"), "servings": r.GetInt("servings"),
				"created_by": actor, "updated_by": actor,
			})
			if err := tx.Save(copied); err != nil {
				return err
			}
			res.Copied++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// ListRef is a shopping list in the answers of this module.
type ListRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
}

// Preview is the answer of PreviewShopping.
type Preview struct {
	From string `json:"from"`
	To   string `json:"to"`
	// List is the destination list (nil if the household has none yet; the
	// default one is created when sending).
	List     *ListRef       `json:"list"`
	Lists    []ListRef      `json:"lists"`
	Items    []ShoppingLine `json:"items"`
	MaxItems int            `json:"max_items"`
}

// PreviewShopping (D3, D4, D5) aggregates the ingredients of the dishes with
// a recipe between from and to ("YYYY-MM-DD", both included, at most
// MaxRangeDays; by default the current week), scaled to each dish's
// servings, and marks the products already pending in list ("" = the
// default list). Lists and pending items are read through shopping.Service.
func PreviewShopping(app core.App, svc shopping.Service, household, actor, from, to, listID string, now time.Time) (*Preview, error) {
	loc, err := householdLocation(app, household)
	if err != nil {
		return nil, err
	}
	start, end, err := parseRange(from, to, DayIn(now, loc))
	if err != nil {
		return nil, err
	}
	lists, err := svc.Lists(app, household, actor)
	if err != nil {
		return nil, err
	}
	p := &Preview{From: start.String(), To: end.String(), Lists: make([]ListRef, len(lists)), MaxItems: MaxSendItems}
	for i, l := range lists {
		p.Lists[i] = ListRef{ID: l.ID, Name: l.Name, IsDefault: l.IsDefault}
		if (listID == "" && l.IsDefault) || (listID != "" && l.ID == listID) {
			p.List = &p.Lists[i]
		}
	}
	if listID != "" && p.List == nil {
		return nil, apis.NewBadRequestError(msgListNotFound, nil)
	}
	pending := map[string]bool{}
	if p.List != nil {
		items, err := svc.PendingItems(app, household, p.List.ID, actor)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			pending[NormalizeName(it.Name)] = true
		}
	}
	plates, err := platesBetween(app, household, loc, start, end)
	if err != nil {
		return nil, err
	}
	p.Items = Aggregate(plates)
	for i := range p.Items {
		p.Items[i].InList = pending[NormalizeName(p.Items[i].Name)]
	}
	return p, nil
}

// parseRange reads the range of PreviewShopping.
func parseRange(from, to string, today Day) (Day, Day, error) {
	bad := apis.NewBadRequestError("El periodo no es válido.", nil)
	start := today.Monday()
	if from != "" {
		var ok bool
		if start, ok = ParseDay(from); !ok {
			return start, start, bad
		}
	}
	end := start.AddDays(6)
	if to != "" {
		var ok bool
		if end, ok = ParseDay(to); !ok {
			return start, end, bad
		}
	}
	if end.Before(start) || daysBetween(start, end) >= MaxRangeDays {
		return start, end, apis.NewBadRequestError(fmt.Sprintf("El periodo debe ser de 1 a %d días.", MaxRangeDays), nil)
	}
	return start, end, nil
}

// platesBetween are the dishes with a recipe of the range (free-text dishes
// add nothing).
func platesBetween(app core.App, household string, loc *time.Location, start, end Day) ([]Plate, error) {
	entries, err := entriesBetween(app, household, loc, start, end)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if id := e.GetString("recipe"); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	recipes, err := app.FindRecordsByIds(colRecipes, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*core.Record, len(recipes))
	for _, r := range recipes {
		if r.GetString("household") == household {
			byID[r.Id] = r
		}
	}
	plates := make([]Plate, 0, len(entries))
	for _, e := range entries {
		r := byID[e.GetString("recipe")]
		if r == nil {
			continue
		}
		var ingredients []Ingredient
		if err := json.Unmarshal([]byte(r.GetString("ingredients")), &ingredients); err != nil && r.GetString("ingredients") != "" {
			return nil, fmt.Errorf("meals: ingredients of recipe %s: %w", r.Id, err)
		}
		plates = append(plates, Plate{
			RecipeID: r.Id, RecipeTitle: r.GetString("title"), RecipeServings: r.GetInt("servings"),
			Servings: e.GetInt("servings"), Ingredients: ingredients,
		})
	}
	return plates, nil
}

// SendItem is a product the user kept checked in the preview.
type SendItem struct {
	Name     string   `json:"name"`
	Quantity *float64 `json:"quantity"`
	Unit     string   `json:"unit"`
	Note     string   `json:"note"`
}

// SendResult is the answer of SendToShopping.
type SendResult struct {
	Added int      `json:"added"`
	List  *ListRef `json:"list"`
}

// SendToShopping adds the products to a list of the household ("" = the
// default one) through shopping.Service.AddItems, which checks access again,
// validates them and records its own activity event.
func SendToShopping(app core.App, svc shopping.Service, household, actor, listID string, items []SendItem) (*SendResult, error) {
	if len(items) > MaxSendItems {
		return nil, apis.NewBadRequestError(fmt.Sprintf("Se pueden mandar como máximo %d productos a la vez; acorta el periodo.", MaxSendItems), nil)
	}
	in := shopping.AddItemsInput{HouseholdID: household, ListID: listID, ActorID: actor, SourceRef: SourceRef, Items: make([]shopping.NewItem, len(items))}
	for i, it := range items {
		in.Items[i] = shopping.NewItem{Name: it.Name, Unit: it.Unit, Note: it.Note}
		if it.Quantity != nil {
			in.Items[i].Quantity = *it.Quantity
		}
	}
	ids, err := svc.AddItems(app, in)
	if err != nil {
		return nil, err
	}
	res := &SendResult{Added: len(ids)}
	lists, err := svc.Lists(app, household, actor)
	if err != nil {
		return nil, err
	}
	for _, l := range lists {
		if (listID == "" && l.IsDefault) || (listID != "" && l.ID == listID) {
			res.List = &ListRef{ID: l.ID, Name: l.Name, IsDefault: l.IsDefault}
		}
	}
	return res, nil
}

// MaxTagSuggestions is the most tags returned by Tags.
const MaxTagSuggestions = 50

// Tags returns the tags used in the household's recipes (D9), most used
// first, then alphabetically.
func Tags(app core.App, household string) ([]string, error) {
	// Only the tags column (NULL for recipes saved without tags).
	var rows []sql.NullString
	if err := app.DB().Select("tags").From(colRecipes).Where(dbx.HashExp{"household": household}).Column(&rows); err != nil {
		return nil, err
	}
	uses := map[string]int{}
	for _, raw := range rows {
		if !raw.Valid || raw.String == "" {
			continue
		}
		var tags []string
		if err := json.Unmarshal([]byte(raw.String), &tags); err != nil {
			return nil, fmt.Errorf("meals: tags of a recipe of %s: %w", household, err)
		}
		for _, t := range tags {
			uses[t]++
		}
	}
	out := make([]string, 0, len(uses))
	for t := range uses {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if uses[out[i]] != uses[out[j]] {
			return uses[out[i]] > uses[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > MaxTagSuggestions {
		out = out[:MaxTagSuggestions]
	}
	return out, nil
}
