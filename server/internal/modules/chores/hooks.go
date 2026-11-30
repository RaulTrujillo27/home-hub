package chores

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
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

// validateTask runs on every validated write of a task, whatever the path:
// title, icon, repetition (parameters of other types are cleared), assignment
// (fields of other modes are cleared; a fixed task without person or a
// rotation without people becomes "anyone"; the turn is always someone of the
// rotation), people who are members when they are set or added, and a due
// day normalized to 12:00 local. household and created_by never change.
func validateTask(e *core.RecordEvent) error {
	r := e.Record
	var orig *core.Record
	if !r.IsNew() {
		orig = r.Original()
		for _, f := range []string{"household", "created_by"} {
			if orig.GetString(f) != r.GetString(f) {
				return fmt.Errorf("chores: field %q of task %s cannot change", f, r.Id)
			}
		}
	}
	household := r.GetString("household")

	title := strings.TrimSpace(r.GetString("title"))
	r.Set("title", title)
	if err := checkText(title, "El título", "obligatorio", MaxTitle); err != nil {
		return err
	}
	icon := strings.TrimSpace(r.GetString("icon"))
	r.Set("icon", icon)
	if utf8.RuneCountInString(icon) > 16 || strings.IndexFunc(icon, unicode.IsControl) >= 0 {
		return apis.NewBadRequestError("El icono no es válido.", nil)
	}

	if err := normalizeRepeat(r); err != nil {
		return err
	}
	if err := normalizeAssignment(r); err != nil {
		return err
	}
	if err := checkPeople(e.App, r, orig, household); err != nil {
		return err
	}

	due := r.GetDateTime("due_on")
	if due.IsZero() || orig == nil || !orig.GetDateTime("due_on").Equal(due) {
		loc, err := householdLocation(e.App, household)
		if err != nil {
			return err
		}
		d := DayIn(time.Now(), loc)
		if !due.IsZero() {
			d = dayOfInput(due.Time(), loc)
		}
		r.Set("due_on", d.Stored(loc))
	}
	return e.Next()
}

// normalizeRepeat checks the parameters of the repetition type (D1) and
// clears the others.
func normalizeRepeat(r *core.Record) error {
	interval, monthDay := r.GetFloat("interval_days"), r.GetFloat("month_day")
	switch r.GetString("repeat") {
	case "":
		return apis.NewBadRequestError("Elige cómo se repite la tarea.", nil)
	case RepeatEveryDays:
		if interval < 1 || interval > MaxInterval || interval != math.Trunc(interval) {
			return apis.NewBadRequestError(fmt.Sprintf("La repetición debe ser entre 1 y %d días.", MaxInterval), nil)
		}
		r.Set("weekdays", []string{})
		r.Set("month_day", 0)
	case RepeatWeekdays:
		days := r.GetStringSlice("weekdays")
		if len(days) == 0 {
			return apis.NewBadRequestError("Elige al menos un día de la semana.", nil)
		}
		// Canonical order, Monday first (values are checked by the field).
		slices.SortStableFunc(days, func(a, b string) int {
			return slices.Index(weekdayIDs, a) - slices.Index(weekdayIDs, b)
		})
		r.Set("weekdays", days)
		r.Set("interval_days", 0)
		r.Set("month_day", 0)
	case RepeatMonthly:
		if monthDay < 1 || monthDay > 31 || monthDay != math.Trunc(monthDay) {
			return apis.NewBadRequestError("Elige el día del mes (del 1 al 31).", nil)
		}
		r.Set("interval_days", 0)
		r.Set("weekdays", []string{})
	default:
		return apis.NewBadRequestError("La repetición no es válida.", nil)
	}
	return nil
}

// normalizeAssignment clears the fields of other modes; a mode left without
// people (e.g. after someone left) falls back to anyone (D7).
func normalizeAssignment(r *core.Record) error {
	switch r.GetString("assign_mode") {
	case "":
		return apis.NewBadRequestError("Elige a quién le toca la tarea.", nil)
	case AssignFixed:
		r.Set("rotation", []string{})
		r.Set("turn", "")
		if r.GetString("assignee") == "" {
			r.Set("assign_mode", AssignAnyone)
		}
	case AssignRotation:
		r.Set("assignee", "")
		rotation := r.GetStringSlice("rotation")
		switch {
		case len(rotation) == 0:
			r.Set("assign_mode", AssignAnyone)
			r.Set("turn", "")
		case !slices.Contains(rotation, r.GetString("turn")):
			r.Set("turn", rotation[0])
		}
	case AssignAnyone:
		r.Set("assignee", "")
		r.Set("rotation", []string{})
		r.Set("turn", "")
	default:
		return apis.NewBadRequestError("La asignación no es válida.", nil)
	}
	return nil
}

// checkPeople: the fixed person, when set or changed, and everyone added to
// the rotation must be members of the household.
func checkPeople(app core.App, r, orig *core.Record, household string) error {
	if a := r.GetString("assignee"); a != "" && (orig == nil || orig.GetString("assignee") != a) {
		ok, err := isMember(app, household, a)
		if err != nil {
			return err
		}
		if !ok {
			return apis.NewBadRequestError("La persona elegida debe ser miembro de la casa.", nil)
		}
	}
	var before []string
	if orig != nil {
		before = orig.GetStringSlice("rotation")
	}
	for _, u := range r.GetStringSlice("rotation") {
		if slices.Contains(before, u) {
			continue
		}
		ok, err := isMember(app, household, u)
		if err != nil {
			return err
		}
		if !ok {
			return apis.NewBadRequestError("Cada persona de los turnos debe ser miembro de la casa.", nil)
		}
	}
	return nil
}

// checkAssignmentInput: a client that chooses "fixed" or "turns" must say who.
func checkAssignmentInput(r, orig *core.Record) error {
	changed := orig == nil || orig.GetString("assign_mode") != r.GetString("assign_mode") ||
		orig.GetString("assignee") != r.GetString("assignee") ||
		!slices.Equal(orig.GetStringSlice("rotation"), r.GetStringSlice("rotation"))
	if !changed {
		return nil
	}
	switch r.GetString("assign_mode") {
	case AssignFixed:
		if r.GetString("assignee") == "" {
			return apis.NewBadRequestError("Elige a la persona a la que le toca.", nil)
		}
	case AssignRotation:
		if len(r.GetStringSlice("rotation")) == 0 {
			return apis.NewBadRequestError("Elige al menos una persona para los turnos.", nil)
		}
	}
	return nil
}

// checkText: 1..max characters (runes), no control characters.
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

// dayOfInput is the household-local day a client meant: a bare "YYYY-MM-DD"
// arrives as 00:00 UTC and is that calendar day; any other instant (e.g. the
// 12:00 local the web sends) is its day in loc.
func dayOfInput(t time.Time, loc *time.Location) Day {
	if u := t.UTC(); u.Hour() == 0 && u.Minute() == 0 && u.Second() == 0 && u.Nanosecond() == 0 {
		return NewDay(u.Date())
	}
	return DayIn(t, loc)
}

// createTaskRequest sets the authorship from the session, ignores the turn
// sent by the client, resolves the first vez (today by default; a
// "YYYY-MM-DD" is a household-local day; never in the past nor more than a
// year ahead; moved to the first matching day of a calendar repetition) and
// saves the task with its "task_created" event, without title (D10), in the
// same transaction.
func createTaskRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	actor := authUserID(e.Auth)
	r.Set("created_by", actor)
	r.Set("updated_by", actor)
	r.Set("turn", "")
	if err := checkAssignmentInput(r, nil); err != nil {
		return err
	}
	loc, err := householdLocation(e.App, r.GetString("household"))
	if err != nil {
		return err
	}
	today := DayIn(time.Now(), loc)
	first := today
	if due := r.GetDateTime("due_on"); !due.IsZero() {
		first = dayOfInput(due.Time(), loc)
	}
	if first.Before(today) {
		return apis.NewBadRequestError("La primera vez no puede ser anterior a hoy.", nil)
	}
	if first.After(today.AddDays(MaxFirstDays)) {
		return apis.NewBadRequestError("La primera vez no puede ser dentro de más de un año.", nil)
	}
	r.Set("due_on", ruleOf(r).FirstOnOrAfter(first).Stored(loc))

	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		// Inside the transaction: writes are serialized, so the cap holds.
		n, err := tx.CountRecords(colTasks, dbx.HashExp{"household": r.GetString("household")})
		if err != nil {
			return err
		}
		if n >= MaxTasks {
			return apis.NewBadRequestError(fmt.Sprintf("Esta casa ya tiene el máximo de %d tareas.", MaxTasks), nil)
		}
		if err := e.Next(); err != nil {
			return err
		}
		return activity.Record(tx, r.GetString("household"), actor, ID, "task_created",
			activity.Ref{Collection: colTasks, ID: r.Id}, "Ha añadido una tarea")
	})
}

// updateTaskRequest keeps created_by, sets updated_by to the caller, ignores
// due_on and turn from the body and, when the repetition changes,
// recalculates the pending vez from today.
func updateTaskRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	orig := r.Original()
	r.Set("created_by", orig.GetString("created_by"))
	r.Set("updated_by", authUserID(e.Auth))
	r.Set("turn", orig.GetString("turn"))
	r.Set("due_on", orig.GetDateTime("due_on"))
	if err := checkAssignmentInput(r, orig); err != nil {
		return err
	}
	if rule := ruleOf(r); !rule.equal(ruleOf(orig)) {
		loc, err := householdLocation(e.App, r.GetString("household"))
		if err != nil {
			return err
		}
		current := DayIn(orig.GetDateTime("due_on").Time(), loc)
		r.Set("due_on", rule.Recalculate(current, DayIn(time.Now(), loc)).Stored(loc))
	}
	return e.Next()
}

// ruleOf reads the repetition of a task, only the parameters of its type.
func ruleOf(r *core.Record) Rule {
	rule := Rule{Repeat: r.GetString("repeat")}
	switch rule.Repeat {
	case RepeatEveryDays:
		rule.IntervalDays = r.GetInt("interval_days")
	case RepeatWeekdays:
		rule.Weekdays = r.GetStringSlice("weekdays")
	case RepeatMonthly:
		rule.MonthDay = r.GetInt("month_day")
	}
	return rule
}

func (r Rule) equal(o Rule) bool {
	if r.Repeat != o.Repeat || r.IntervalDays != o.IntervalDays || r.MonthDay != o.MonthDay || len(r.Weekdays) != len(o.Weekdays) {
		return false
	}
	for _, d := range r.Weekdays {
		if !slices.Contains(o.Weekdays, d) {
			return false
		}
	}
	return true
}

// memberLeft (D7) runs when a membership is deleted (someone leaves or is
// removed), in the same transaction: the person leaves every rotation of the
// household (if it was their turn, it passes to the next valid one; a
// rotation left empty becomes "anyone") and their fixed tasks become
// "anyone". Coming back to the household does not put them back.
func memberLeft(e *core.RecordEvent) error {
	if err := e.Next(); err != nil {
		return err
	}
	household, user := e.Record.GetString("household"), e.Record.GetString("user")
	tasks, err := e.App.FindAllRecords(colTasks, dbx.HashExp{"household": household})
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		return nil
	}
	members, err := memberSet(e.App, household)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		changed := false
		if t.GetString("assignee") == user {
			t.Set("assignee", "")
			t.Set("assign_mode", AssignAnyone)
			changed = true
		}
		rotation := t.GetStringSlice("rotation")
		if i := slices.Index(rotation, user); i >= 0 {
			if t.GetString("turn") == user {
				t.Set("turn", nextTurn(rotation, user, members))
			}
			t.Set("rotation", slices.Delete(rotation, i, i+1))
			changed = true
		}
		if changed {
			if err := e.App.Save(t); err != nil {
				return err
			}
		}
	}
	return nil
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
