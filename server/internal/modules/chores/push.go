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

// The summary goes out from 09:00 local and is recovered (after a restart)
// until 12:00 (D6).
const (
	todayFromHour  = 9
	todayUntilHour = 12
	// todayNames is how many task titles the summary lists.
	todayNames = 2
)

func registerPush(app core.App) error {
	if err := notify.RegisterType(app, notify.Type{ID: TypeToday, Module: ID, Label: "Tareas de hoy", Default: true}); err != nil {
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
		return se.Next()
	})
	return nil
}

// SendToday publishes, in every household with the module enabled whose
// local time is between 09:00 and 12:00, one summary per member of what is
// due today (DueToday): their fixed tasks and turns, the tasks for anyone,
// overdue ones included (D8). No tasks, no notice. One per person and local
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
			if it.Assignee == user || it.Assignee == "" {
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
