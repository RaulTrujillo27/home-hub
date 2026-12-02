package calendar

import (
	"database/sql"
	"errors"
	"fmt"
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

// timeFields change when (and how often) an event happens: editing any of
// them in "todos" drops the exceptions of the series (spec §1).
var timeFields = []string{"all_day", "start", "end", "repeat", "repeat_until"}

// copiedFields are the other editable fields: editing them in "todos" copies
// the change to the modified exceptions.
var copiedFields = []string{"title", "location", "notes", "color", "reminder", "members"}

// validateEvent runs on every validated write of an event, whatever the path:
// the editable fields (normalizeContent) and the repetition. household and
// created_by never change.
func validateEvent(e *core.RecordEvent) error {
	r := e.Record
	var before []string
	if !r.IsNew() {
		orig := r.Original()
		for _, f := range []string{"household", "created_by"} {
			if orig.GetString(f) != r.GetString(f) {
				return fmt.Errorf("calendar: field %q of event %s cannot change", f, r.Id)
			}
		}
		before = orig.GetStringSlice("members")
	}
	household := r.GetString("household")
	loc, err := householdLocation(e.App, household)
	if err != nil {
		return err
	}
	if err := normalizeContent(e.App, r, loc, household, before); err != nil {
		return err
	}
	if err := normalizeRepeat(r, loc); err != nil {
		return err
	}
	return e.Next()
}

// validateException runs on every write of an exception (only the module
// writes them): it belongs to an event of its household and its key day,
// event and household never change. A cancelled one keeps no data; a
// modified one is validated like an event, where people already in the
// series or in the exception may stay even if they left the household.
func validateException(e *core.RecordEvent) error {
	r := e.Record
	var before []string
	if !r.IsNew() {
		orig := r.Original()
		for _, f := range []string{"household", "event", "occurrence_day"} {
			if orig.GetString(f) != r.GetString(f) {
				return fmt.Errorf("calendar: field %q of exception %s cannot change", f, r.Id)
			}
		}
		before = orig.GetStringSlice("members")
	}
	household := r.GetString("household")
	ev, err := e.App.FindRecordById(colEvents, r.GetString("event"))
	if err != nil {
		return fmt.Errorf("calendar: event of exception: %w", err)
	}
	if ev.GetString("household") != household {
		return fmt.Errorf("calendar: exception %s and its event are in different households", r.Id)
	}
	if _, ok := ParseDay(r.GetString("occurrence_day")); !ok {
		return fmt.Errorf("calendar: invalid occurrence day of exception %s", r.Id)
	}
	switch r.GetString("kind") {
	case KindCancelled:
		for _, f := range []string{"title", "start", "end", "location", "notes", "color", "reminder"} {
			r.Set(f, "")
		}
		r.Set("all_day", false)
		r.Set("members", []string{})
	case KindModified:
		loc, err := householdLocation(e.App, household)
		if err != nil {
			return err
		}
		if err := normalizeContent(e.App, r, loc, household, append(before, ev.GetStringSlice("members")...)); err != nil {
			return err
		}
	default:
		return fmt.Errorf("calendar: invalid kind of exception %s", r.Id)
	}
	return e.Next()
}

// normalizeContent checks and normalizes the editable fields of an event or
// of a modified exception: texts, colour (first by default), time (all-day
// days at 12:00 local), reminder ("none" by default; D4) and people (each one
// added, i.e. not in allowed, must be a member of the household).
func normalizeContent(app core.App, r *core.Record, loc *time.Location, household string, allowed []string) error {
	title := strings.TrimSpace(r.GetString("title"))
	r.Set("title", title)
	if title == "" {
		return apis.NewBadRequestError("El título es obligatorio.", nil)
	}
	if err := checkText(title, "El título", "no puede", MaxTitle, false); err != nil {
		return err
	}
	location := strings.TrimSpace(r.GetString("location"))
	r.Set("location", location)
	if err := checkText(location, "El lugar", "no puede", MaxLocation, false); err != nil {
		return err
	}
	notes := strings.TrimSpace(r.GetString("notes"))
	r.Set("notes", notes)
	if err := checkText(notes, "Las notas", "no pueden", MaxNotes, true); err != nil {
		return err
	}

	switch color := r.GetString("color"); {
	case color == "":
		r.Set("color", Colors[0])
	case !slices.Contains(Colors, color):
		return apis.NewBadRequestError("El color no es válido.", nil)
	}

	if err := normalizeTimes(r, loc); err != nil {
		return err
	}

	switch reminder := r.GetString("reminder"); {
	case reminder == "":
		r.Set("reminder", ReminderNone)
	case !slices.Contains(reminderValues, reminder):
		return apis.NewBadRequestError("El recordatorio no es válido.", nil)
	case r.GetBool("all_day") && reminder != ReminderNone && reminder != ReminderDay:
		return apis.NewBadRequestError("En un evento de todo el día solo se puede avisar el día antes.", nil)
	}

	// Check the size before any per-person work (a huge list costs nothing).
	if len(r.GetStringSlice("members")) > MaxMembers {
		return apis.NewBadRequestError(fmt.Sprintf("Como máximo %d personas por evento.", MaxMembers), nil)
	}
	members := uniqueInOrder(r.GetStringSlice("members"))
	if len(members) > MaxMembers {
		return apis.NewBadRequestError(fmt.Sprintf("Como máximo %d personas por evento.", MaxMembers), nil)
	}
	r.Set("members", members)
	var current []string
	for _, u := range members {
		if slices.Contains(allowed, u) {
			continue
		}
		if current == nil {
			var err error
			if current, err = memberIDs(app, household); err != nil {
				return err
			}
		}
		if !slices.Contains(current, u) {
			return apis.NewBadRequestError("Cada persona debe ser miembro de la casa.", nil)
		}
	}
	return nil
}

// normalizeTimes: a start is required; no end means the start; the end is
// not before the start; at most MaxDurationDays; years MinYear..MaxYear.
// All-day: whole days, saved at 12:00 local.
func normalizeTimes(r *core.Record, loc *time.Location) error {
	startDT := r.GetDateTime("start")
	if startDT.IsZero() {
		return apis.NewBadRequestError("Indica cuándo empieza el evento.", nil)
	}
	start, end := startDT.Time(), startDT.Time()
	if e := r.GetDateTime("end"); !e.IsZero() {
		end = e.Time()
	}
	errEnd := apis.NewBadRequestError("El final no puede ser anterior al inicio.", nil)
	errLong := apis.NewBadRequestError(fmt.Sprintf("Un evento no puede durar más de %d días.", MaxDurationDays), nil)
	if r.GetBool("all_day") {
		sd, ed := dayOfInput(start, loc), dayOfInput(end, loc)
		if !yearOK(sd) || !yearOK(ed) {
			return errYear()
		}
		if ed.Before(sd) {
			return errEnd
		}
		if daysBetween(sd, ed) >= MaxDurationDays {
			return errLong
		}
		r.Set("start", sd.Stored(loc))
		r.Set("end", ed.Stored(loc))
		return nil
	}
	if !yearOK(DayIn(start, loc)) || !yearOK(DayIn(end, loc)) {
		return errYear()
	}
	if end.Before(start) {
		return errEnd
	}
	if end.Sub(start) > MaxDurationDays*24*time.Hour {
		return errLong
	}
	r.Set("start", start.UTC())
	r.Set("end", end.UTC())
	return nil
}

// normalizeRepeat checks the repetition; repeat_until (a day, saved at 12:00
// local) is cleared without repetition and is not before the first day.
func normalizeRepeat(r *core.Record, loc *time.Location) error {
	switch repeat := r.GetString("repeat"); {
	case repeat == "":
		return apis.NewBadRequestError("Elige si el evento se repite.", nil)
	case !slices.Contains(repeatValues, repeat):
		return apis.NewBadRequestError("La repetición no es válida.", nil)
	case repeat == RepeatNone:
		r.Set("repeat_until", "")
		return nil
	}
	until := r.GetDateTime("repeat_until")
	if until.IsZero() {
		return nil
	}
	ud := dayOfInput(until.Time(), loc)
	if !yearOK(ud) {
		return errYear()
	}
	if ud.Before(DayIn(r.GetDateTime("start").Time(), loc)) {
		return apis.NewBadRequestError("La repetición no puede terminar antes del primer día.", nil)
	}
	r.Set("repeat_until", ud.Stored(loc))
	return nil
}

func yearOK(d Day) bool {
	y, _, _ := d.Date()
	return y >= MinYear && y <= MaxYear
}

func errYear() error {
	return apis.NewBadRequestError(fmt.Sprintf("La fecha debe estar entre los años %d y %d.", MinYear, MaxYear), nil)
}

// checkText: at most max characters (runes) and no control characters
// (multiline also allows line breaks and tabs).
func checkText(s, label, verb string, max int, multiline bool) error {
	if utf8.RuneCountInString(s) > max {
		return apis.NewBadRequestError(fmt.Sprintf("%s %s superar %d caracteres.", label, verb, max), nil)
	}
	bad := func(c rune) bool {
		if multiline && (c == '\n' || c == '\r' || c == '\t') {
			return false
		}
		return unicode.IsControl(c)
	}
	if strings.IndexFunc(s, bad) >= 0 {
		return apis.NewBadRequestError(fmt.Sprintf("%s %s contener caracteres de control.", label, verb), nil)
	}
	return nil
}

func uniqueInOrder(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// dayOfInput is the household-local day a client meant: a bare "YYYY-MM-DD"
// arrives as 00:00 UTC and is that calendar day; any other instant (e.g. the
// stored 12:00 local) is its day in loc.
func dayOfInput(t time.Time, loc *time.Location) Day {
	if u := t.UTC(); u.Hour() == 0 && u.Minute() == 0 && u.Second() == 0 && u.Nanosecond() == 0 {
		return NewDay(u.Date())
	}
	return DayIn(t, loc)
}

// createEventRequest creates an event from the records API through the
// shared create path (insertEvent), with the session user as author.
func createEventRequest(e *core.RecordRequestEvent) error {
	actor := authUserID(e.Auth)
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		return insertEvent(tx, e.Record, actor, e.Next)
	})
}

// insertEvent is the create path shared by the records API and the Service
// (#158); tx must be a transaction. It sets the authorship to actor and,
// within the MaxEvents cap, saves the event with save (which runs
// validateEvent) and records its "event_created" activity, without title.
// The push notice goes out from the create hook (push.go).
func insertEvent(tx core.App, r *core.Record, actor string, save func() error) error {
	r.Set("created_by", actor)
	r.Set("updated_by", actor)
	// Inside the transaction: writes are serialized, so the cap holds.
	if err := checkEventCap(tx, r.GetString("household"), 1); err != nil {
		return err
	}
	if err := save(); err != nil {
		return err
	}
	return activity.Record(tx, r.GetString("household"), actor, ID, "event_created",
		activity.Ref{Collection: colEvents, ID: r.Id}, "Ha añadido un evento")
}

// checkEventCap fails if adding n events would exceed MaxEvents.
func checkEventCap(app core.App, household string, n int) error {
	count, err := app.CountRecords(colEvents, dbx.HashExp{"household": household})
	if err != nil {
		return err
	}
	if int(count)+n > MaxEvents {
		return apis.NewBadRequestError(fmt.Sprintf("Esta casa ya tiene el máximo de %d eventos.", MaxEvents), nil)
	}
	return nil
}

// updateEventRequest ("todos") keeps created_by, sets updated_by to the
// caller and, in the same transaction, reconciles the exceptions of the
// series: a time change drops them all; otherwise the changed fields are
// copied to the modified ones (cancelled ones stay). It also changes past
// occurrences (D5).
func updateEventRequest(e *core.RecordRequestEvent) error {
	r := e.Record
	orig := r.Original()
	actor := authUserID(e.Auth)
	r.Set("created_by", orig.GetString("created_by"))
	r.Set("updated_by", actor)
	return e.App.RunInTransaction(func(tx core.App) error {
		e.App = tx
		if err := e.Next(); err != nil {
			return err
		}
		// r is normalized now (validateEvent ran in e.Next).
		return reconcileExceptions(tx, orig, r, actor)
	})
}

func reconcileExceptions(tx core.App, orig, r *core.Record, actor string) error {
	if slices.ContainsFunc(timeFields, func(f string) bool { return !sameValue(orig, r, f) }) {
		exceptions, err := tx.FindAllRecords(colExceptions, dbx.HashExp{"event": r.Id})
		if err != nil {
			return err
		}
		for _, ex := range exceptions {
			if err := tx.Delete(ex); err != nil {
				return err
			}
		}
		return nil
	}
	var changed []string
	for _, f := range copiedFields {
		if !sameValue(orig, r, f) {
			changed = append(changed, f)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	modified, err := tx.FindAllRecords(colExceptions, dbx.HashExp{"event": r.Id, "kind": KindModified})
	if err != nil {
		return err
	}
	for _, ex := range modified {
		for _, f := range changed {
			// D4: an occurrence moved to all-day keeps its own reminder when
			// the series' one is not valid for it.
			if rem := r.GetString("reminder"); f == "reminder" && ex.GetBool("all_day") && rem != ReminderNone && rem != ReminderDay {
				continue
			}
			ex.Set(f, r.Get(f))
		}
		ex.Set("updated_by", actor)
		if err := tx.Save(ex); err != nil {
			return err
		}
	}
	return nil
}

// sameValue compares field f of two versions of an event.
func sameValue(a, b *core.Record, f string) bool {
	switch f {
	case "all_day":
		return a.GetBool(f) == b.GetBool(f)
	case "start", "end", "repeat_until":
		return a.GetDateTime(f).Time().Equal(b.GetDateTime(f).Time())
	case "members":
		return slices.Equal(a.GetStringSlice(f), b.GetStringSlice(f))
	}
	return a.GetString(f) == b.GetString(f)
}

// authUserID is the caller's id when it is a hub user ("" for superusers).
func authUserID(auth *core.Record) string {
	if auth == nil || auth.Collection().Name != "users" {
		return ""
	}
	return auth.Id
}

// memberIDs lists the users who are members of the household now.
func memberIDs(app core.App, household string) ([]string, error) {
	rows, err := app.FindAllRecords("memberships", dbx.HashExp{"household": household})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, m := range rows {
		out = append(out, m.GetString("user"))
	}
	return out, nil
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
