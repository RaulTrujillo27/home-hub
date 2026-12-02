package chores

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

// TypeToday is the push notice type of the morning summary (E8, #141).
const TypeToday = ID + ".today"

// TypeUndated is the push notice type of the weekly reminder of pending
// undated tasks (#151).
const TypeUndated = ID + ".undated"

// The summary goes out from 09:00 local and is recovered (after a restart)
// until 12:00 (D6).
const (
	todayFromHour  = 9
	todayUntilHour = 12
	// todayNames is how many task titles the summary lists.
	todayNames = 2
)

// The weekly reminder goes out on Monday from 10:00 local and is recovered
// (after a restart) until 13:00 (#150 D2).
const (
	undatedWeekday   = time.Monday
	undatedFromHour  = 10
	undatedUntilHour = 13
)

func registerPush(app core.App) error {
	if err := notify.RegisterType(app, notify.Type{ID: TypeToday, Module: ID, Label: "Tareas de hoy", Default: true}); err != nil {
		return err
	}
	if err := notify.RegisterType(app, notify.Type{ID: TypeUndated, Module: ID, Label: "Tareas sin fecha", Default: true}); err != nil {
		return err
	}
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := se.App.Cron().Add("choresToday", "* * * * *", func() {
			// A cron job has no caller: log, never swallow silently.
			if err := SendToday(se.App, notify.Now(se.App)); err != nil {
				se.App.Logger().Error("chores: resumen de tareas fallido", slog.String("error", err.Error()))
			}
		}); err != nil {
			return err
		}
		if err := se.App.Cron().Add("choresUndated", "* * * * *", func() {
			if err := SendUndated(se.App, notify.Now(se.App)); err != nil {
				se.App.Logger().Error("chores: aviso de tareas sin fecha fallido", slog.String("error", err.Error()))
			}
		}); err != nil {
			return err
		}
		return se.Next()
	})
	return nil
}

// SendUndated publishes, in every household with the module enabled where it
// is Monday between 10:00 and 13:00 local, one reminder per member of the
// pending undated tasks that are theirs: those of specific people they are
// in, plus those for anyone (PendingUndated: paused and done ones are left
// out). No tasks, no notice. One per person and local week (the key is the
// Monday), so the cron may call it every minute.
func SendUndated(app core.App, now time.Time) error {
	households, err := notify.HouseholdsWithModule(app, ID)
	if err != nil {
		return err
	}
	var errs []error
	for _, h := range households {
		if err := sendHouseholdUndated(app, h, now.UTC()); err != nil {
			errs = append(errs, fmt.Errorf("chores: undated reminder of %s: %w", h, err))
		}
	}
	return errors.Join(errs...)
}

func sendHouseholdUndated(app core.App, household string, now time.Time) error {
	hh, err := app.FindRecordById("households", household)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(hh.GetString("timezone"))
	if err != nil {
		return err
	}
	local := now.In(loc)
	if local.Weekday() != undatedWeekday || local.Hour() < undatedFromHour || local.Hour() >= undatedUntilHour {
		return nil
	}
	items, err := PendingUndated(app, household)
	if err != nil || len(items) == 0 {
		return err
	}
	members, err := memberSet(app, household)
	if err != nil {
		return err
	}
	monday := DayIn(now, loc)
	y, m, d := local.Date()
	// Until the end of the local week (Sunday 23:59).
	expires := time.Date(y, m, d+6, 23, 59, 0, 0, loc)
	for _, user := range slices.Sorted(maps.Keys(members)) {
		var titles []string
		for _, it := range items {
			if len(it.Assignees) == 0 || slices.Contains(it.Assignees, user) {
				titles = append(titles, it.Title)
			}
		}
		if len(titles) == 0 {
			continue
		}
		err := notify.Publish(app, notify.Notice{
			Household:  household,
			Type:       TypeUndated,
			Recipients: []string{user},
			Key:        "undated:" + household + ":" + monday.String(),
			Title:      hh.GetString("name") + " · Tareas sin fecha",
			Body:       undatedText(titles),
			URL:        "/h/" + household + "/" + ID,
			Tag:        "chores-undated-" + household,
			Topic:      "chores-undated-" + household,
			ExpiresAt:  expires,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// undatedText: "Tienes 3 tareas pendientes: Arreglar la persiana, Ordenar el
// trastero y 1 más" / "Tienes 1 tarea pendiente: Pintar los radiadores".
func undatedText(titles []string) string {
	n := len(titles)
	var b strings.Builder
	if n == 1 {
		b.WriteString("Tienes 1 tarea pendiente: ")
	} else {
		fmt.Fprintf(&b, "Tienes %d tareas pendientes: ", n)
	}
	names := titles[:min(n, todayNames)]
	switch rest := n - len(names); {
	case rest > 0:
		fmt.Fprintf(&b, "%s y %d más", strings.Join(names, ", "), rest)
	case len(names) == 2:
		b.WriteString(names[0] + " y " + names[1])
	default:
		b.WriteString(names[0])
	}
	return b.String()
}

// SendToday publishes, in every household with the module enabled whose
// local time is between 09:00 and 12:00, one summary per member of what is
// due today (DueToday): the tasks they are among the people of, their turns,
// the tasks for anyone, overdue ones included (D8); never undated tasks
// (#150 D3). No tasks, no notice. One per person and local
// day (the key), so the cron may call it every minute.
func SendToday(app core.App, now time.Time) error {
	households, err := notify.HouseholdsWithModule(app, ID)
	if err != nil {
		return err
	}
	// One failing household must not starve the others: keep going and
	// report every failure at the end.
	var errs []error
	for _, h := range households {
		if err := sendHouseholdToday(app, h, now.UTC()); err != nil {
			errs = append(errs, fmt.Errorf("chores: summary of %s: %w", h, err))
		}
	}
	return errors.Join(errs...)
}

func sendHouseholdToday(app core.App, household string, now time.Time) error {
	hh, err := app.FindRecordById("households", household)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(hh.GetString("timezone"))
	if err != nil {
		return err
	}
	local := now.In(loc)
	if local.Hour() < todayFromHour || local.Hour() >= todayUntilHour {
		return nil
	}
	items, err := DueToday(app, household, now)
	if err != nil || len(items) == 0 {
		return err
	}
	members, err := memberSet(app, household)
	if err != nil {
		return err
	}
	today := DayIn(now, loc)
	y, m, d := local.Date()
	expires := time.Date(y, m, d, 23, 59, 0, 0, loc)
	for _, user := range slices.Sorted(maps.Keys(members)) {
		var mine []AgendaItem
		for _, it := range items {
			if len(it.Assignees) == 0 || slices.Contains(it.Assignees, user) {
				mine = append(mine, it)
			}
		}
		if len(mine) == 0 {
			continue
		}
		err := notify.Publish(app, notify.Notice{
			Household:  household,
			Type:       TypeToday,
			Recipients: []string{user},
			Key:        "today:" + household + ":" + today.String(),
			Title:      hh.GetString("name") + " · Tareas de hoy",
			Body:       todayText(mine),
			URL:        "/h/" + household + "/" + ID,
			Tag:        "chores-" + household,
			Topic:      "chores-" + household,
			ExpiresAt:  expires,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// todayText: "Hoy te tocan 3 tareas: Fregar, Basura y 1 más (1 atrasada)".
func todayText(items []AgendaItem) string {
	n := len(items)
	var b strings.Builder
	if n == 1 {
		b.WriteString("Hoy te toca 1 tarea: ")
	} else {
		fmt.Fprintf(&b, "Hoy te tocan %d tareas: ", n)
	}
	names := make([]string, 0, todayNames)
	for _, it := range items[:min(n, todayNames)] {
		names = append(names, it.Title)
	}
	switch rest := n - len(names); {
	case rest > 0:
		fmt.Fprintf(&b, "%s y %d más", strings.Join(names, ", "), rest)
	case len(names) == 2:
		b.WriteString(names[0] + " y " + names[1])
	default:
		b.WriteString(names[0])
	}
	overdue := 0
	for _, it := range items {
		if it.Overdue {
			overdue++
		}
	}
	switch {
	case overdue == 1:
		b.WriteString(" (1 atrasada)")
	case overdue > 1:
		fmt.Fprintf(&b, " (%d atrasadas)", overdue)
	}
	return b.String()
}
