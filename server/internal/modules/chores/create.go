package chores

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
)

// MaxCreateTasks is the most tasks one Service call may create.
const MaxCreateTasks = 50

// NewTask is a task to create through the Service (#159), with the same
// fields as the web form.
type NewTask struct {
	Title string
	Icon  string
	// Repeat is RepeatEveryDays (IntervalDays), RepeatWeekdays (Weekdays:
	// "mon".."sun"), RepeatMonthly (MonthDay) or RepeatOnce (done once,
	// dated by FirstDay or undated).
	Repeat       string
	IntervalDays int
	Weekdays     []string
	MonthDay     int
	// AssignMode is AssignFixed (People: one or more specific people),
	// AssignRotation (People: the turns, in order; not for RepeatOnce) or
	// AssignAnyone (no People). People are user ids of members.
	AssignMode string
	People     []string
	// FirstDay ("YYYY-MM-DD", household-local, from today to MaxFirstDays
	// ahead) is the first vez of a repeating task ("" = today), moved to the
	// first matching day; for RepeatOnce it is the day of the task ("" =
	// undated, #173).
	FirstDay string
}

// CreateTasksInput is a request to create tasks in a household on behalf of
// ActorID.
type CreateTasksInput struct {
	HouseholdID string
	ActorID     string
	Tasks       []NewTask
}

// Service is the public API of the chores module for other modules, which
// must declare "chores" as a dependency (required or optional).
type Service interface {
	// CreateTasks creates the tasks in one transaction (all or nothing) and
	// returns their ids in order. Each one is exactly like one created by
	// hand from the web: same validation and normalization, first vez and
	// turn, the actor as author, the MaxTasks cap and the "task_created"
	// activity (chores sends no push on create). The actor must be a member
	// of the household with the module enabled. Pass the transaction app
	// when called inside one. Errors are *router.ApiError with a Spanish
	// message (403 no access or module disabled; 400 invalid input, prefixed
	// with "Tarea N: " when it is about one task) or unexpected.
	CreateTasks(app core.App, in CreateTasksInput) ([]string, error)
	// ValidateTasks runs the same checks as CreateTasks and saves nothing:
	// nil if CreateTasks would succeed now.
	ValidateTasks(app core.App, in CreateTasksInput) error
}

// NewService returns the chores Service.
func NewService() Service { return service{} }

type service struct{}

func (service) CreateTasks(app core.App, in CreateTasksInput) ([]string, error) {
	records, err := prepareTasks(app, in)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(records))
	err = app.RunInTransaction(func(tx core.App) error {
		if err := checkTaskCap(tx, in.HouseholdID, len(records)); err != nil {
			return err
		}
		for i, r := range records {
			if err := insertTask(tx, r, in.ActorID, func() error { return tx.Save(r) }); err != nil {
				return taskError(i, err)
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

func (service) ValidateTasks(app core.App, in CreateTasksInput) error {
	records, err := prepareTasks(app, in)
	if err != nil {
		return err
	}
	if err := checkTaskCap(app, in.HouseholdID, len(records)); err != nil {
		return err
	}
	for i, r := range records {
		if err := app.Validate(r); err != nil {
			return taskError(i, err)
		}
	}
	return nil
}

// prepareTasks authorizes the actor and builds the unsaved records, already
// through prepareNewTask (authorship, first vez).
func prepareTasks(app core.App, in CreateTasksInput) ([]*core.Record, error) {
	if err := authorizeActor(app, in.HouseholdID, in.ActorID); err != nil {
		return nil, err
	}
	switch {
	case len(in.Tasks) == 0:
		return nil, apis.NewBadRequestError("No hay tareas que crear.", nil)
	case len(in.Tasks) > MaxCreateTasks:
		return nil, apis.NewBadRequestError(fmt.Sprintf("Se pueden crear como máximo %d tareas a la vez.", MaxCreateTasks), nil)
	}
	c, err := app.FindCachedCollectionByNameOrId(colTasks)
	if err != nil {
		return nil, err
	}
	out := make([]*core.Record, len(in.Tasks))
	for i, t := range in.Tasks {
		r, reason := taskRecord(c, in.HouseholdID, t)
		if reason != "" {
			return nil, apis.NewBadRequestError(fmt.Sprintf("Tarea %d: %s", i+1, reason), nil)
		}
		if err := prepareNewTask(app, r, in.ActorID); err != nil {
			return nil, taskError(i, err)
		}
		out[i] = r
	}
	return out, nil
}

// taskRecord turns a NewTask into the record the web would send.
func taskRecord(c *core.Collection, household string, t NewTask) (*core.Record, string) {
	for _, d := range t.Weekdays {
		if !slices.Contains(weekdayIDs, d) {
			return nil, "Los días de la semana no son válidos."
		}
	}
	r := core.NewRecord(c)
	r.Load(map[string]any{
		"household": household, "title": t.Title, "icon": t.Icon, "repeat": t.Repeat,
		"interval_days": t.IntervalDays, "weekdays": slices.Clone(t.Weekdays), "month_day": t.MonthDay,
		"assign_mode": t.AssignMode, "assignees": []string{}, "rotation": []string{},
	})
	switch t.AssignMode {
	case AssignFixed:
		r.Set("assignees", slices.Clone(t.People))
	case AssignRotation:
		r.Set("rotation", slices.Clone(t.People))
	case AssignAnyone:
		if len(t.People) > 0 {
			return nil, "Una tarea de cualquiera no lleva personas."
		}
	}
	if t.FirstDay != "" {
		d, ok := ParseDay(t.FirstDay)
		if !ok {
			return nil, "La fecha no es válida."
		}
		r.Set("due_on", d.String())
	}
	return r, ""
}

// taskError prefixes a 400 about task i with "Tarea N: ".
func taskError(i int, err error) error {
	var apiErr *router.ApiError
	if errors.As(err, &apiErr) && apiErr.Status == 400 {
		return apis.NewBadRequestError(fmt.Sprintf("Tarea %d: %s", i+1, apiErr.Message), nil)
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
