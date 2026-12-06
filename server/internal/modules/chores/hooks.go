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
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// validateTask runs on every validated write of a task, whatever the path:
// title, icon, repetition (parameters of other types are cleared), assignment
// (fields of other modes are cleared; a task for specific people without
// anyone or a rotation without people becomes "anyone"; the turn is always
// someone of the rotation; assignee mirrors the first person), people who
// are members when they are set or added, and a due day normalized to 12:00
// local (optional for a task done once, which is never by turns; #173).
// household and created_by never change.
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
	once := r.GetString("repeat") == RepeatOnce
	if once && r.GetString("assign_mode") == AssignRotation {
		return apis.NewBadRequestError("Las tareas de una vez no pueden ir por turnos.", nil)
	}
	applyLegacyAssignee(r, orig)
	if len(r.GetStringSlice("assignees")) > MaxPeople {
		return apis.NewBadRequestError(fmt.Sprintf("Elige como mucho %d personas.", MaxPeople), nil)
	}
	if err := normalizeAssignment(r); err != nil {
		return err
	}
	if err := checkPeople(e.App, r, orig, household); err != nil {
		return err
	}

	due := r.GetDateTime("due_on")
	if once && due.IsZero() {
		return e.Next()
	}
	if !once {
		r.Set("done", false)
	}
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
	case RepeatOnce:
		r.Set("interval_days", 0)
		r.Set("weekdays", []string{})
		r.Set("month_day", 0)
	default:
		return apis.NewBadRequestError("La repetición no es válida.", nil)
	}
	return nil
}

// normalizeAssignment clears the fields of other modes; a mode left without
// people (e.g. after someone left) falls back to anyone (D7). With specific
// people (fixed), assignee is the first of assignees.
func normalizeAssignment(r *core.Record) error {
	switch r.GetString("assign_mode") {
	case "":
		return apis.NewBadRequestError("Elige a quién le toca la tarea.", nil)
	case AssignFixed:
		r.Set("rotation", []string{})
		r.Set("turn", "")
		if people := r.GetStringSlice("assignees"); len(people) > 0 {
			r.Set("assignee", people[0])
		} else {
			r.Set("assign_mode", AssignAnyone)
			r.Set("assignee", "")
		}
	case AssignRotation:
		r.Set("assignee", "")
		r.Set("assignees", []string{})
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
		r.Set("assignees", []string{})
		r.Set("rotation", []string{})
		r.Set("turn", "")
	default:
		return apis.NewBadRequestError("La asignación no es válida.", nil)
	}
	return nil
}

// applyLegacyAssignee keeps the web deployed before #151 working: it sends
// only "assignee" for a task of one person. For a task of specific people,
// assignees is [assignee] when it is empty (also rows saved in the old
// shape) or when the client changed assignee but not assignees. Idempotent.
func applyLegacyAssignee(r, orig *core.Record) {
	if r.GetString("assign_mode") != AssignFixed {
		return
	}
	a, people := r.GetString("assignee"), r.GetStringSlice("assignees")
	switch {
	case len(people) == 0 && a != "":
		r.Set("assignees", []string{a})
	case orig != nil && a != orig.GetString("assignee") && slices.Equal(people, orig.GetStringSlice("assignees")):
		if a == "" {
			r.Set("assignees", []string{})
		} else {
			r.Set("assignees", []string{a})
		}
	}
}

// fixedPeople are the specific people of a task (assignees; a row in the
// old shape has only assignee).
func fixedPeople(r *core.Record) []string {
	if people := r.GetStringSlice("assignees"); len(people) > 0 {
		return people
	}
	if a := r.GetString("assignee"); a != "" {
		return []string{a}
	}
	return nil
}

// checkPeople: everyone set or added to the specific people or to the
// rotation must be a member of the household.
func checkPeople(app core.App, r, orig *core.Record, household string) error {
	var before []string
	if orig != nil {
		before = fixedPeople(orig)
	}
	for _, u := range r.GetStringSlice("assignees") {
		if slices.Contains(before, u) {
			continue
		}
		ok, err := isMember(app, household, u)
		if err != nil {
			return err
		}
		if !ok {
			return apis.NewBadRequestError("Cada persona elegida debe ser miembro de la casa.", nil)
		}
	}
	before = nil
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

// checkAssignmentInput: a client that chooses specific people or turns must
// say who.
func checkAssignmentInput(r, orig *core.Record) error {
	changed := orig == nil || orig.GetString("assign_mode") != r.GetString("assign_mode") ||
		!slices.Equal(fixedPeople(orig), fixedPeople(r)) ||
		!slices.Equal(orig.GetStringSlice("rotation"), r.GetStringSlice("rotation"))
	if !changed {
		return nil
	}
	switch r.GetString("assign_mode") {
	case AssignFixed:
		if len(r.GetStringSlice("assignees")) == 0 {
			return apis.NewBadRequestError("Elige a la persona o personas a las que les toca.", nil)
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

// createTaskRequest creates a task from the records API through the shared
// create path (prepareNewTask, insertTask), with the session user as author.
func createTaskRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	actor := authUserID(e.Auth)
	if err := prepareNewTask(e.App, r, actor); err != nil {
		return err
	}
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		return insertTask(tx, r, actor, e.Next)
	})
}

// prepareNewTask is the first half of the create path shared by the records
// API and the Service (#159): it sets the authorship to actor, ignores the
// turn and done sent by the client, checks that specific people or turns say
// who, and resolves the first vez (today by default; a "YYYY-MM-DD" is a
// household-local day; never in the past nor more than a year ahead; moved to
// the first matching day of a calendar repetition). A task done once has the
// day sent, in the same range, or none (#173).
func prepareNewTask(app core.App, r *core.Record, actor string) error {
	r.Set("created_by", actor)
	r.Set("updated_by", actor)
	r.Set("turn", "")
	r.Set("done", false)
	applyLegacyAssignee(r, nil)
	if err := checkAssignmentInput(r, nil); err != nil {
		return err
	}
	if r.GetString("repeat") == RepeatOnce {
		if r.GetDateTime("due_on").IsZero() {
			r.Set("due_on", "")
			return nil
		}
		loc, err := householdLocation(app, r.GetString("household"))
		if err != nil {
			return err
		}
		d, err := onceDay(r.GetDateTime("due_on").Time(), loc)
		if err != nil {
			return err
		}
		r.Set("due_on", d.Stored(loc))
		return nil
	}
	return setFirstVez(app, r)
}

// insertTask is the second half of the create path; tx must be a
// transaction. Within the MaxTasks cap, it saves the task with save (which
// runs validateTask) and records its "task_created" event, without title
// (D10).
func insertTask(tx core.App, r *core.Record, actor string, save func() error) error {
	// Inside the transaction: writes are serialized, so the cap holds.
	if err := checkTaskCap(tx, r.GetString("household"), 1); err != nil {
		return err
	}
	if err := save(); err != nil {
		return err
	}
	return activity.Record(tx, r.GetString("household"), actor, ID, "task_created",
		activity.Ref{Collection: colTasks, ID: r.Id}, "Ha añadido una tarea")
}

// checkTaskCap fails if adding n tasks would exceed MaxTasks. Done undated
// tasks do not count (D5).
func checkTaskCap(app core.App, household string, n int) error {
	count, err := app.CountRecords(colTasks, dbx.HashExp{"household": household, "done": false})
	if err != nil {
		return err
	}
	if int(count)+n > MaxTasks {
		return apis.NewBadRequestError(fmt.Sprintf("Esta casa ya tiene el máximo de %d tareas.", MaxTasks), nil)
	}
	return nil
}

// setFirstVez sets the first vez of a new repeating task from the due_on
// sent by the client.
func setFirstVez(app core.App, r *core.Record) error {
	loc, err := householdLocation(app, r.GetString("household"))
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
	return nil
}

// onceDay is the household-local day sent for a task done once (#173): from
// today to MaxFirstDays ahead.
func onceDay(t time.Time, loc *time.Location) (Day, error) {
	today := DayIn(time.Now(), loc)
	d := dayOfInput(t, loc)
	if d.Before(today) {
		return Day{}, apis.NewBadRequestError("La fecha no puede ser anterior a hoy.", nil)
	}
	if d.After(today.AddDays(MaxFirstDays)) {
		return Day{}, apis.NewBadRequestError("La fecha no puede ser dentro de más de un año.", nil)
	}
	return d, nil
}

// updateTaskRequest keeps created_by, sets updated_by to the caller, ignores
// turn and done from the body and, when the repetition changes, recalculates
// the pending vez from today (D7: once -> repeating starts on the first day
// from today). due_on from the body is ignored for a repeating task; a task
// done once (#173) takes it when sent ("" removes the day; a new day must be
// in onceDay's range, the current one is kept even if overdue) and otherwise
// keeps its day, except repeating -> once, which drops it.
func updateTaskRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	orig := r.Original()
	sent := r.GetDateTime("due_on")
	info, err := e.RequestInfo()
	if err != nil {
		return err
	}
	_, dueSent := info.Body["due_on"]
	r.Set("created_by", orig.GetString("created_by"))
	r.Set("updated_by", authUserID(e.Auth))
	r.Set("turn", orig.GetString("turn"))
	r.Set("due_on", orig.GetDateTime("due_on"))
	r.Set("done", orig.GetBool("done"))
	applyLegacyAssignee(r, orig)
	if err := checkAssignmentInput(r, orig); err != nil {
		return err
	}
	rule, before := ruleOf(r), ruleOf(orig)
	if rule.Repeat == RepeatOnce {
		if err := setOnceDue(e.App, r, orig, before.Repeat == RepeatOnce, dueSent, sent); err != nil {
			return err
		}
	} else if !rule.equal(before) {
		loc, err := householdLocation(e.App, r.GetString("household"))
		if err != nil {
			return err
		}
		today := DayIn(time.Now(), loc)
		next := rule.FirstOnOrAfter(today)
		if before.Repeat != RepeatOnce {
			next = rule.Recalculate(DayIn(orig.GetDateTime("due_on").Time(), loc), today)
		}
		r.Set("due_on", next.Stored(loc))
	}
	return e.Next()
}

// setOnceDue sets the day of a task done once on edit (see updateTaskRequest).
func setOnceDue(app core.App, r, orig *core.Record, wasOnce, dueSent bool, sent types.DateTime) error {
	current := orig.GetDateTime("due_on")
	switch {
	case !dueSent && wasOnce:
		return nil
	case !dueSent || sent.IsZero():
		r.Set("due_on", "")
		return nil
	}
	loc, err := householdLocation(app, r.GetString("household"))
	if err != nil {
		return err
	}
	if wasOnce && !current.IsZero() && dayOfInput(sent.Time(), loc) == DayIn(current.Time(), loc) {
		return nil
	}
	d, err := onceDay(sent.Time(), loc)
	if err != nil {
		return err
	}
	r.Set("due_on", d.Stored(loc))
	return nil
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
// rotation left empty becomes "anyone") and every task of specific people (a
// task left without people becomes "anyone"). Coming back to the household
// does not put them back.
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
		if people := fixedPeople(t); t.GetString("assign_mode") == AssignFixed && slices.Contains(people, user) {
			rest := slices.DeleteFunc(slices.Clone(people), func(u string) bool { return u == user })
			t.Set("assignees", rest)
			if len(rest) == 0 {
				t.Set("assign_mode", AssignAnyone)
			}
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
