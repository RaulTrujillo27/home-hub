package calendar

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
)

// MaxCreateEvents is the most events one Service call may create.
const MaxCreateEvents = 50

// NewEvent is an event to create through the Service, in the household's
// local time (#158). Days are "YYYY-MM-DD" and times "HH:MM" (24 h).
type NewEvent struct {
	Title string
	// AllDay events have days and no times.
	AllDay bool
	// StartDay is required; StartTime too unless AllDay.
	StartDay  string
	StartTime string
	// EndDay "" = StartDay. Timed: EndTime "" = no end (it ends when it
	// starts), and EndDay needs EndTime.
	EndDay  string
	EndTime string
	// Members are user ids of members of the household (none = everyone).
	Members []string
	// Repeat is RepeatNone (also "") or another Repeat* value; RepeatUntil
	// ("YYYY-MM-DD", "" = forever) only with a repetition.
	Repeat      string
	RepeatUntil string
	Notes       string
}

// CreateEventsInput is a request to create events in a household on behalf
// of ActorID.
type CreateEventsInput struct {
	HouseholdID string
	ActorID     string
	Events      []NewEvent
}

// Service is the public API of the calendar module for other modules, which
// must declare "calendar" as a dependency (required or optional).
type Service interface {
	// CreateEvents creates the events in one transaction (all or nothing)
	// and returns their ids in order. Each one is exactly like one created
	// by hand from the web: same validation and normalization (times read in
	// the household's timezone), the actor as author, the MaxEvents cap, the
	// "event_created" activity and the push notice. The actor must be a
	// member of the household with the module enabled. Pass the transaction
	// app when called inside one. Errors are *router.ApiError with a Spanish
	// message (403 no access or module disabled; 400 invalid input, prefixed
	// with "Evento N: " when it is about one event) or unexpected.
	CreateEvents(app core.App, in CreateEventsInput) ([]string, error)
	// ValidateEvents runs the same checks as CreateEvents and saves nothing:
	// nil if CreateEvents would succeed now.
	ValidateEvents(app core.App, in CreateEventsInput) error
}

// NewService returns the calendar Service.
func NewService() Service { return service{} }

type service struct{}

var timePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func (service) CreateEvents(app core.App, in CreateEventsInput) ([]string, error) {
	records, err := prepareEvents(app, in)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(records))
	err = app.RunInTransaction(func(tx core.App) error {
		if err := checkEventCap(tx, in.HouseholdID, len(records)); err != nil {
			return err
		}
		for i, r := range records {
			if err := insertEvent(tx, r, in.ActorID, func() error { return tx.Save(r) }); err != nil {
				return eventError(i, err)
			}
			ids[i] = r.Id
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func (service) ValidateEvents(app core.App, in CreateEventsInput) error {
	records, err := prepareEvents(app, in)
	if err != nil {
		return err
	}
	if err := checkEventCap(app, in.HouseholdID, len(records)); err != nil {
		return err
	}
	for i, r := range records {
		r.Set("created_by", in.ActorID)
		r.Set("updated_by", in.ActorID)
		if err := app.Validate(r); err != nil {
			return eventError(i, err)
		}
	}
	return nil
}

// prepareEvents authorizes the actor and builds the unsaved records.
func prepareEvents(app core.App, in CreateEventsInput) ([]*core.Record, error) {
	if err := authorizeActor(app, in.HouseholdID, in.ActorID); err != nil {
		return nil, err
	}
	switch {
	case len(in.Events) == 0:
		return nil, apis.NewBadRequestError("No hay eventos que crear.", nil)
	case len(in.Events) > MaxCreateEvents:
		return nil, apis.NewBadRequestError(fmt.Sprintf("Se pueden crear como máximo %d eventos a la vez.", MaxCreateEvents), nil)
	}
	loc, err := householdLocation(app, in.HouseholdID)
	if err != nil {
		return nil, err
	}
	c, err := app.FindCachedCollectionByNameOrId(colEvents)
	if err != nil {
		return nil, err
	}
	out := make([]*core.Record, len(in.Events))
	for i, ev := range in.Events {
		r, reason := eventRecord(c, in.HouseholdID, ev, loc)
		if reason != "" {
			return nil, apis.NewBadRequestError(fmt.Sprintf("Evento %d: %s", i+1, reason), nil)
		}
		out[i] = r
	}
	return out, nil
}

// eventRecord turns a NewEvent into the record the web would send: timed
// instants in UTC from the local wall time, all-day days and repeat_until as
// bare dates. validateEvent does the rest.
func eventRecord(c *core.Collection, household string, ev NewEvent, loc *time.Location) (*core.Record, string) {
	const badDay, badTime = "La fecha no es válida.", "La hora no es válida."
	startDay, ok := ParseDay(ev.StartDay)
	if !ok {
		return nil, badDay
	}
	endDay := startDay
	if ev.EndDay != "" {
		if endDay, ok = ParseDay(ev.EndDay); !ok {
			return nil, badDay
		}
	}
	r := core.NewRecord(c)
	r.Load(map[string]any{"household": household, "title": ev.Title, "all_day": ev.AllDay, "notes": ev.Notes})
	if ev.AllDay {
		if ev.StartTime != "" || ev.EndTime != "" {
			return nil, "Un evento de todo el día no lleva hora."
		}
		r.Set("start", startDay.String())
		r.Set("end", endDay.String())
	} else {
		start, ok := localTime(loc, startDay, ev.StartTime)
		if !ok {
			return nil, badTime
		}
		r.Set("start", start)
		if ev.EndTime != "" || ev.EndDay != "" {
			end, ok := localTime(loc, endDay, ev.EndTime)
			if !ok {
				return nil, badTime
			}
			r.Set("end", end)
		}
	}
	members := ev.Members
	if members == nil {
		members = []string{}
	}
	r.Set("members", members)
	repeat := ev.Repeat
	if repeat == "" {
		repeat = RepeatNone
	}
	r.Set("repeat", repeat)
	if ev.RepeatUntil != "" {
		if repeat == RepeatNone {
			return nil, "La fecha de fin solo se usa si el evento se repite."
		}
		until, ok := ParseDay(ev.RepeatUntil)
		if !ok {
			return nil, badDay
		}
		r.Set("repeat_until", until.String())
	}
	return r, ""
}

// localTime is "HH:MM" on day d in loc, as a UTC instant.
func localTime(loc *time.Location, d Day, hhmm string) (time.Time, bool) {
	if !timePattern.MatchString(hhmm) {
		return time.Time{}, false
	}
	h, _ := strconv.Atoi(hhmm[:2])
	m, _ := strconv.Atoi(hhmm[3:])
	return wallTime(loc, d, h, m, 0, 0), true
}

// eventError prefixes a 400 about event i with "Evento N: ".
func eventError(i int, err error) error {
	var apiErr *router.ApiError
	if errors.As(err, &apiErr) && apiErr.Status == 400 {
		return apis.NewBadRequestError(fmt.Sprintf("Evento %d: %s", i+1, apiErr.Message), nil)
	}
	return err
}

// authorizeActor checks that actorID is a member of the household with the
// module enabled (403 otherwise, also for unknown users or households).
func authorizeActor(app core.App, householdID, actorID string) error {
	actor, err := app.FindRecordById("users", actorID)
	if errors.Is(err, sql.ErrNoRows) {
		return apis.NewForbiddenError("No tienes acceso a esta casa", nil)
	}
	if err != nil {
		return err
	}
	return hubcore.AuthorizeModule(app, actor, householdID, ID)
}
