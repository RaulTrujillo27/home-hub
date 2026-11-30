package meals

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// validateRecipe runs on every validated write of a recipe, whatever the
// path: household and created_by never change; title, servings, time,
// ingredients (D2), steps, tags (D9), source URL and photo (D1) are checked
// and normalized.
func validateRecipe(e *core.RecordEvent) error {
	r := e.Record
	if err := checkImmutable(r); err != nil {
		return err
	}
	title := strings.TrimSpace(r.GetString("title"))
	r.Set("title", title)
	if err := checkText(title, "El título", MaxTitle); err != nil {
		return err
	}
	if !intIn(r.GetFloat("servings"), 1, MaxServings) {
		return apis.NewBadRequestError(fmt.Sprintf("Las raciones deben estar entre 1 y %d.", MaxServings), nil)
	}
	if !intIn(r.GetFloat("total_minutes"), 0, MaxMinutes) {
		return apis.NewBadRequestError(fmt.Sprintf("El tiempo debe estar entre 0 y %d minutos.", MaxMinutes), nil)
	}
	ingredients, err := normalizeIngredients(r.Get("ingredients"))
	if err != nil {
		return err
	}
	r.Set("ingredients", ingredients)
	steps, err := normalizeSteps(r.Get("steps"))
	if err != nil {
		return err
	}
	r.Set("steps", steps)
	tags, err := normalizeTags(r.Get("tags"))
	if err != nil {
		return err
	}
	r.Set("tags", tags)
	source := strings.TrimSpace(r.GetString("source_url"))
	r.Set("source_url", source)
	if err := checkSourceURL(source); err != nil {
		return err
	}
	if err := checkPhotos(r); err != nil {
		return err
	}
	return e.Next()
}

// checkImmutable: household and created_by never change.
func checkImmutable(r *core.Record) error {
	if r.IsNew() {
		return nil
	}
	orig := r.Original()
	for _, f := range []string{"household", "created_by"} {
		if orig.GetString(f) != r.GetString(f) {
			return fmt.Errorf("meals: field %q of %s %s cannot change", f, r.Collection().Name, r.Id)
		}
	}
	return nil
}

func intIn(v float64, lo, hi int) bool {
	return v == math.Trunc(v) && v >= float64(lo) && v <= float64(hi)
}

// checkText: 1..max characters (runes), no control characters.
func checkText(s, label string, max int) error {
	switch {
	case s == "":
		return apis.NewBadRequestError(label+" es obligatorio.", nil)
	case utf8.RuneCountInString(s) > max:
		return apis.NewBadRequestError(fmt.Sprintf("%s no puede superar %d caracteres.", label, max), nil)
	case hasControl(s, ""):
		return apis.NewBadRequestError(label+" no puede contener caracteres de control.", nil)
	}
	return nil
}

// hasControl reports control characters other than those in allowed.
func hasControl(s, allowed string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && !strings.ContainsRune(allowed, r) }) >= 0
}

// jsonList decodes a JSON field value into a list ("" or null: empty).
func jsonList(v any) ([]json.RawMessage, bool) {
	var raw []byte
	switch x := v.(type) {
	case nil:
		return nil, true
	case string:
		raw = []byte(x)
	case []byte:
		raw = x
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return nil, false
		}
		raw = b
	}
	if s := strings.TrimSpace(string(raw)); s == "" || s == "null" {
		return nil, true
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, false
	}
	return list, true
}

// ingredientInput is a line as sent by a client: a string, or an object
// whose name (when set) means quantity, unit and name were given by hand.
type ingredientInput struct {
	Text     *string  `json:"text"`
	Quantity *float64 `json:"quantity"`
	Unit     *string  `json:"unit"`
	Name     *string  `json:"name"`
}

// normalizeIngredients (D2): every line keeps its text (trimmed, single
// spaces; blank lines are dropped). A line without name is read with
// ParseIngredient; a line with name keeps the quantity, unit and name given
// (checked; the quantity rounded to 3 decimals, 0 = no quantity).
func normalizeIngredients(v any) ([]Ingredient, error) {
	invalid := apis.NewBadRequestError("Los ingredientes no son válidos.", nil)
	list, ok := jsonList(v)
	if !ok {
		return nil, invalid
	}
	out := make([]Ingredient, 0, len(list))
	for _, item := range list {
		var in ingredientInput
		var text string
		if err := json.Unmarshal(item, &text); err != nil {
			if err := json.Unmarshal(item, &in); err != nil || in.Text == nil {
				return nil, invalid
			}
			text = *in.Text
		}
		text = strings.Join(strings.Fields(text), " ")
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > MaxIngredientText {
			return nil, apis.NewBadRequestError(fmt.Sprintf("Cada ingrediente puede tener como máximo %d caracteres.", MaxIngredientText), nil)
		}
		if hasControl(text, "") {
			return nil, apis.NewBadRequestError("Los ingredientes no pueden contener caracteres de control.", nil)
		}
		if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
			out = append(out, ParseIngredient(text))
			continue
		}
		ing, err := manualIngredient(text, in)
		if err != nil {
			return nil, err
		}
		out = append(out, ing)
	}
	if len(out) > MaxIngredients {
		return nil, apis.NewBadRequestError(fmt.Sprintf("Una receta puede tener como máximo %d ingredientes.", MaxIngredients), nil)
	}
	return out, nil
}

// manualIngredient checks the quantity, unit and name corrected by hand.
func manualIngredient(text string, in ingredientInput) (Ingredient, error) {
	ing := Ingredient{Text: text, Name: strings.Join(strings.Fields(*in.Name), " ")}
	if in.Unit != nil {
		ing.Unit = strings.TrimSpace(*in.Unit)
	}
	switch {
	case utf8.RuneCountInString(ing.Name) > MaxIngredientName:
		return ing, apis.NewBadRequestError(fmt.Sprintf("El nombre del ingrediente no puede superar %d caracteres.", MaxIngredientName), nil)
	case utf8.RuneCountInString(ing.Unit) > MaxUnit:
		return ing, apis.NewBadRequestError(fmt.Sprintf("La unidad no puede superar %d caracteres.", MaxUnit), nil)
	case hasControl(ing.Name+ing.Unit, ""):
		return ing, apis.NewBadRequestError("Los ingredientes no pueden contener caracteres de control.", nil)
	}
	if q := in.Quantity; q != nil {
		if math.IsNaN(*q) || *q < 0 || *q > MaxQuantity {
			return ing, apis.NewBadRequestError(fmt.Sprintf("La cantidad debe estar entre 0 y %d.", MaxQuantity), nil)
		}
		if milli := math.Round(*q * 1000); milli > 0 {
			f := milli / 1000
			ing.Quantity = &f
		}
	}
	return ing, nil
}

// normalizeSteps: trimmed strings (line breaks allowed), blank ones dropped.
func normalizeSteps(v any) ([]string, error) {
	list, ok := stringList(v)
	if !ok {
		return nil, apis.NewBadRequestError("Los pasos no son válidos.", nil)
	}
	out := make([]string, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > MaxStep {
			return nil, apis.NewBadRequestError(fmt.Sprintf("Cada paso puede tener como máximo %d caracteres.", MaxStep), nil)
		}
		if hasControl(s, "\n\t") {
			return nil, apis.NewBadRequestError("Los pasos no pueden contener caracteres de control.", nil)
		}
		out = append(out, s)
	}
	if len(out) > MaxSteps {
		return nil, apis.NewBadRequestError(fmt.Sprintf("Una receta puede tener como máximo %d pasos.", MaxSteps), nil)
	}
	return out, nil
}

// normalizeTags (D9): lower case, single spaces, no duplicates, blank ones
// dropped.
func normalizeTags(v any) ([]string, error) {
	list, ok := stringList(v)
	if !ok {
		return nil, apis.NewBadRequestError("Las etiquetas no son válidas.", nil)
	}
	out := make([]string, 0, len(list))
	for _, s := range list {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		if s == "" || slices.Contains(out, s) {
			continue
		}
		if utf8.RuneCountInString(s) > MaxTag {
			return nil, apis.NewBadRequestError(fmt.Sprintf("Cada etiqueta puede tener como máximo %d caracteres.", MaxTag), nil)
		}
		if hasControl(s, "") {
			return nil, apis.NewBadRequestError("Las etiquetas no pueden contener caracteres de control.", nil)
		}
		out = append(out, s)
	}
	if len(out) > MaxTags {
		return nil, apis.NewBadRequestError(fmt.Sprintf("Una receta puede tener como máximo %d etiquetas.", MaxTags), nil)
	}
	return out, nil
}

func stringList(v any) ([]string, bool) {
	list, ok := jsonList(v)
	if !ok {
		return nil, false
	}
	out := make([]string, len(list))
	for i, item := range list {
		if err := json.Unmarshal(item, &out[i]); err != nil {
			return nil, false
		}
	}
	return out, true
}

// checkSourceURL: empty or an absolute http(s) URL (it is shown as a link).
func checkSourceURL(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || hasControl(s, "") || utf8.RuneCountInString(s) > MaxSourceURL {
		return apis.NewBadRequestError("La web de origen debe ser una dirección http o https.", nil)
	}
	return nil
}

// checkPhotos (D1): a new photo is at most 5 MB and really a JPEG, PNG or
// WebP (by content, not by name). The file field checks it again.
func checkPhotos(r *core.Record) error {
	for _, f := range r.GetUnsavedFiles("photo") {
		if f.Size > MaxPhotoBytes {
			return apis.NewBadRequestError("La foto no puede superar 5 MB.", nil)
		}
		rc, err := f.Reader.Open()
		if err != nil {
			return err
		}
		head := make([]byte, 512)
		n, err := io.ReadFull(rc, head)
		closeErr := rc.Close()
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if !slices.Contains(photoTypes, http.DetectContentType(head[:n])) {
			return apis.NewBadRequestError("La foto debe ser JPEG, PNG o WebP.", nil)
		}
	}
	return nil
}

// validateEntry runs on every validated write of a dish: household and
// created_by never change; a meal (slot) and a day (normalized to 12:00
// local); a recipe of the same household (then no text; servings default to
// the recipe's) or a free text.
func validateEntry(e *core.RecordEvent) error {
	r := e.Record
	if err := checkImmutable(r); err != nil {
		return err
	}
	var orig *core.Record
	if !r.IsNew() {
		orig = r.Original()
	}
	household := r.GetString("household")
	if s := r.GetString("slot"); s != SlotLunch && s != SlotDinner {
		return apis.NewBadRequestError("Elige comida o cena.", nil)
	}
	day := r.GetDateTime("day")
	if day.IsZero() {
		return apis.NewBadRequestError("Elige el día.", nil)
	}
	if orig == nil || !orig.GetDateTime("day").Equal(day) {
		loc, err := householdLocation(e.App, household)
		if err != nil {
			return err
		}
		r.Set("day", dayOfInput(day.Time(), loc).Stored(loc))
	}
	if !intIn(r.GetFloat("position"), 0, MaxDishes-1) {
		return apis.NewBadRequestError("La posición del plato no es válida.", nil)
	}
	servings := r.GetFloat("servings")
	if recipeID := r.GetString("recipe"); recipeID != "" {
		recipe, err := findInHousehold(e.App, colRecipes, household, recipeID)
		if err != nil {
			return err
		}
		if recipe == nil {
			return apis.NewBadRequestError("La receta no existe en esta casa.", nil)
		}
		r.Set("text", "")
		if servings == 0 {
			servings = recipe.GetFloat("servings")
			r.Set("servings", servings)
		}
		if !intIn(servings, 1, MaxServings) {
			return apis.NewBadRequestError(fmt.Sprintf("Las raciones deben estar entre 1 y %d.", MaxServings), nil)
		}
		return e.Next()
	}
	text := strings.TrimSpace(r.GetString("text"))
	r.Set("text", text)
	if text == "" {
		return apis.NewBadRequestError("Elige una receta o escribe el plato.", nil)
	}
	if err := checkText(text, "El plato", MaxDishText); err != nil {
		return err
	}
	if !intIn(servings, 0, MaxServings) {
		return apis.NewBadRequestError(fmt.Sprintf("Las raciones deben estar entre 1 y %d.", MaxServings), nil)
	}
	return e.Next()
}

// createRecipeRequest sets the authorship from the session and saves the
// recipe with its "recipe_created" event, without title (D13), in the same
// transaction.
func createRecipeRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	actor := authUserID(e.Auth)
	r.Set("created_by", actor)
	r.Set("updated_by", actor)
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := e.Next(); err != nil {
			return err
		}
		return activity.Record(tx, r.GetString("household"), actor, ID, "recipe_created",
			activity.Ref{Collection: colRecipes, ID: r.Id}, "Ha añadido una receta")
	})
}

// updateRequest keeps created_by and sets updated_by to the caller.
func updateRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	r.Set("created_by", r.Original().GetString("created_by"))
	r.Set("updated_by", authUserID(e.Auth))
	return e.Next()
}

// createEntryRequest sets the authorship and puts the dish in the first free
// position of its meal (at most MaxDishes), inside a transaction so that the
// cap holds under concurrent writes.
func createEntryRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	actor := authUserID(e.Auth)
	r.Set("created_by", actor)
	r.Set("updated_by", actor)
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := placeEntry(tx, r); err != nil {
			return err
		}
		return e.Next()
	})
}

// updateEntryRequest keeps created_by, sets updated_by and, when the dish
// moves to another day or meal, puts it in the first free position there.
func updateEntryRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	orig := r.Original()
	r.Set("created_by", orig.GetString("created_by"))
	r.Set("updated_by", authUserID(e.Auth))
	if orig.GetString("slot") == r.GetString("slot") && orig.GetDateTime("day").Equal(r.GetDateTime("day")) {
		return e.Next()
	}
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := placeEntry(tx, r); err != nil {
			return err
		}
		return e.Next()
	})
}

// placeEntry normalizes the day of r and assigns the first free position of
// its meal, or fails when the meal is full. Invalid input is left for
// validateEntry to report.
func placeEntry(app core.App, r *core.Record) error {
	day := r.GetDateTime("day")
	if day.IsZero() || r.GetString("household") == "" {
		return nil
	}
	loc, err := householdLocation(app, r.GetString("household"))
	if err != nil {
		return err
	}
	stored := dayOfInput(day.Time(), loc).Stored(loc)
	r.Set("day", stored)
	used, err := app.FindAllRecords(colEntries, dbx.HashExp{"household": r.GetString("household"), "day": stored.Format(dbDate), "slot": r.GetString("slot")},
		dbx.Not(dbx.HashExp{"id": r.Id}))
	if err != nil {
		return err
	}
	pos, ok := firstFree(used)
	if !ok {
		return apis.NewBadRequestError(fmt.Sprintf("Cada comida o cena admite como máximo %d platos.", MaxDishes), nil)
	}
	r.Set("position", pos)
	return nil
}

// firstFree is the smallest position not used by entries.
func firstFree(entries []*core.Record) (int, bool) {
	if len(entries) >= MaxDishes {
		return 0, false
	}
	taken := make([]bool, MaxDishes)
	for _, e := range entries {
		if p := e.GetInt("position"); p >= 0 && p < MaxDishes {
			taken[p] = true
		}
	}
	for p, t := range taken {
		if !t {
			return p, true
		}
	}
	return 0, false
}

// recipeDeleted (D14) turns the dishes of a recipe into free text with its
// title, in the same transaction as the deletion.
func recipeDeleted(e *core.RecordEvent) error {
	original := e.App
	defer func() { e.App = original }()
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		entries, err := tx.FindAllRecords(colEntries, dbx.HashExp{"household": e.Record.GetString("household"), "recipe": e.Record.Id})
		if err != nil {
			return err
		}
		text := truncate(e.Record.GetString("title"), MaxDishText)
		for _, entry := range entries {
			entry.Set("recipe", "")
			entry.Set("text", text)
			if err := tx.Save(entry); err != nil {
				return err
			}
		}
		return e.Next()
	})
}

// dbDate is how PocketBase stores dates.
const dbDate = "2006-01-02 15:04:05.000Z"

// authUserID is the caller's id when it is a hub user ("" for superusers).
func authUserID(auth *core.Record) string {
	if auth == nil || auth.Collection().Name != "users" {
		return ""
	}
	return auth.Id
}

// householdLocation loads the household's timezone (validated by the core).
func householdLocation(app core.App, householdID string) (*time.Location, error) {
	h, err := app.FindRecordById("households", householdID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apis.NewNotFoundError("La casa no existe.", nil)
	}
	if err != nil {
		return nil, err
	}
	return time.LoadLocation(h.GetString("timezone"))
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
