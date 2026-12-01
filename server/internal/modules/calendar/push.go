package calendar

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

// Push notice types (E8, #141).
const (
	TypeEventCreated = ID + ".event_created"
	TypeReminder     = ID + ".reminder"
)

// Reminder scheduling (analysis §5 in #10, D6, D7).
const (
	// reminderGrace is how late a reminder may still go out (after a restart).
	reminderGrace = 15 * time.Minute
	// reminderLookahead covers the longest lead ("1d": 23–25 h with a
	// daylight saving change) plus the grace and a margin.
	reminderLookahead = 26 * time.Hour
	// allDayReminderHour is when "1d" of an all-day event goes out: 20:00
	// local of the day before (D7).
	allDayReminderHour = 20
)

func registerPush(app core.App) error {
	for _, t := range []notify.Type{
		{ID: TypeEventCreated, Module: ID, Label: "Eventos nuevos", Default: true},
		{ID: TypeReminder, Module: ID, Label: "Recordatorios de eventos", Default: true},
	} {
		if err := notify.RegisterType(app, t); err != nil {
			return err
		}
	}
	app.OnRecordAfterCreateSuccess(colEvents).BindFunc(notifyEventCreated)
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := se.App.Cron().Add("calendarReminders", "* * * * *", func() {
			// A cron job has no caller: log, never swallow silently.
			if err := SendReminders(se.App, notify.Now(se.App)); err != nil {
				se.App.Logger().Error("calendar: recordatorios fallidos", slog.String("error", err.Error()))
			}
		}); err != nil {
			return err
		}
		return se.Next()
	})
	return nil
}

// notifyEventCreated tells the people involved (or the whole household if
// there are none) about a new event, never its creator. A single event that
// already ended is not announced. Only series are hooked: an occurrence
// edited "solo este" is an exception, not a new event.
func notifyEventCreated(e *core.RecordEvent) error {
	if err := e.Next(); err != nil {
		return err
	}
	r := e.Record
	household := r.GetString("household")
	now := notify.Now(e.App)
	if r.GetString("repeat") == RepeatNone && r.GetDateTime("end").Time().Before(now) {
		return nil
	}
	recipients := r.GetStringSlice("members")
	if len(recipients) == 0 {
		var err error
		if recipients, err = memberIDs(e.App, household); err != nil {
			return err
		}
	}
	h, loc, err := householdInfo(e.App, household)
	if err != nil {
		return err
	}
	return notify.Publish(e.App, notify.Notice{
		Household:  household,
		Type:       TypeEventCreated,
		Recipients: recipients,
		Actor:      r.GetString("created_by"),
		Key:        "event:" + r.Id,
		Title:      h + " · Nuevo evento",
		Body:       r.GetString("title") + " · " + whenText(r.GetDateTime("start").Time(), r.GetBool("all_day"), loc, time.Time{}),
		URL:        appURL(household),
		Tag:        "event-" + r.Id,
	})
}

// SendReminders publishes the reminders due at now in every household with
// the module enabled: those whose time is in (now − 15 min, now], of
// occurrences that have not started and whose reminder time is not before
// the last change of the event (or of its edited occurrence). The key holds
// the occurrence start, so moving an event arms its reminder again.
// Idempotent: the cron calls it every minute.
func SendReminders(app core.App, now time.Time) error {
	households, err := notify.HouseholdsWithModule(app, ID)
	if err != nil {
		return err
	}
	// One failing household must not starve the others: keep going and
	// report every failure at the end.
	var errs []error
	for _, h := range households {
		if err := sendHouseholdReminders(app, h, now.UTC()); err != nil {
			errs = append(errs, fmt.Errorf("calendar: reminders of %s: %w", h, err))
		}
	}
	return errors.Join(errs...)
}

func sendHouseholdReminders(app core.App, household string, now time.Time) error {
	items, err := Upcoming(app, household, now, now.Add(reminderLookahead))
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	name, loc, err := householdInfo(app, household)
	if err != nil {
		return err
	}
	for _, it := range items {
		at, ok := reminderTime(it.Occurrence, loc)
		if !ok || at.After(now) || !at.After(now.Add(-reminderGrace)) || !now.Before(it.start) || at.Before(it.updated) {
			continue
		}
		err := notify.Publish(app, notify.Notice{
			Household:  household,
			Type:       TypeReminder,
			Recipients: it.Recipients,
			Key:        fmt.Sprintf("reminder:%s:%s:%s:%s", it.Event, it.Day, stamp(it.start), it.Reminder),
			Title:      name + " · Recordatorio",
			Body:       it.Title + " · " + whenText(it.start, it.AllDay, loc, now),
			URL:        appURL(household),
			Tag:        "reminder-" + it.Event + "-" + it.Day,
			ExpiresAt:  it.start,
			Urgency:    notify.UrgencyHigh,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// reminderTime is when the reminder of an occurrence starting at start goes
// out: 10 min or 1 h before; "1d" is the same local time the day before (23
// or 25 h across a daylight saving change), and 20:00 local of the day
// before for all-day ones (D7).
func reminderTime(o Occurrence, loc *time.Location) (time.Time, bool) {
	start := o.start
	switch o.Reminder {
	case Reminder10Minutes:
		return start.Add(-10 * time.Minute), true
	case ReminderHour:
		return start.Add(-time.Hour), true
	case ReminderDay:
		day := DayIn(start, loc).AddDays(-1)
		if o.AllDay {
			return wallTime(loc, day, allDayReminderHour, 0, 0, 0), true
		}
		l := start.In(loc)
		return wallTime(loc, day, l.Hour(), l.Minute(), l.Second(), 0), true
	}
	return time.Time{}, false
}

// whenText is the lock-screen date of a start in the household's timezone:
// "jue 4 dic, 18:00", or "hoy, 18:00" / "mañana, 18:00" relative to now
// (zero: always the date); all-day ones say "(todo el día)" instead of a
// time.
func whenText(start time.Time, allDay bool, loc *time.Location, now time.Time) string {
	l := start.In(loc)
	day := fmt.Sprintf("%s %d %s", weekdays[l.Weekday()], l.Day(), months[l.Month()-1])
	if !now.IsZero() {
		switch d, today := DayIn(start, loc).String(), DayIn(now, loc); d {
		case today.String():
			day = "hoy"
		case today.AddDays(1).String():
			day = "mañana"
		}
	}
	if allDay {
		return day + " (todo el día)"
	}
	return fmt.Sprintf("%s, %02d:%02d", day, l.Hour(), l.Minute())
}

var (
	weekdays = [7]string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"}
	months   = [12]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
)

func appURL(household string) string { return "/h/" + household + "/" + ID }

// householdInfo is the household's name (D10) and timezone.
func householdInfo(app core.App, household string) (string, *time.Location, error) {
	h, err := app.FindRecordById("households", household)
	if err != nil {
		return "", nil, err
	}
	loc, err := time.LoadLocation(h.GetString("timezone"))
	if err != nil {
		return "", nil, err
	}
	return h.GetString("name"), loc, nil
}
