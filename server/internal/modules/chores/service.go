package chores

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// History kinds.
const (
	KindDone    = "done"
	KindSkipped = "skipped"
)

const (
	msgTaskNotFound = "La tarea no existe."
	msgStale        = "Esta tarea ya estaba hecha o ha cambiado. Actualiza la lista."
	msgBadVez       = "Indica qué vez estás marcando."
	msgUndatedOnly  = "Las tareas sin fecha no se pueden saltar ni posponer."
	msgOnceNoSkip   = "Las tareas de una vez no se pueden saltar."
)

// actionPostpone is the action of Postpone for pendingTask (the others are
// KindDone and KindSkipped).
const actionPostpone = "postpone"

// errStale is the 409 when the vez sent is no longer the pending one (double
// tap, or someone else was faster): nothing is written.
func errStale() error { return apis.NewApiError(409, msgStale, nil) }

// MarkResult is the answer of done and skip: the task as it is now and the
// history entry written.
type MarkResult struct {
	Task       *core.Record `json:"task"`
	Completion *core.Record `json:"completion"`
}

// resolveDay reads the vez sent by the client: "YYYY-MM-DD" (household-local
// day) or a stored datetime (its local day).
func resolveDay(s string, loc *time.Location) (Day, bool) {
	if d, ok := ParseDay(s); ok {
		return d, true
	}
	if len(s) < len(time.DateOnly) {
		return Day{}, false
	}
	t, err := time.Parse("2006-01-02 15:04:05.000Z", s)
	if err != nil {
		if t, err = time.Parse(time.RFC3339, s); err != nil {
			return Day{}, false
		}
	}
	return DayIn(t, loc), true
}

// pendingTask loads, inside tx, the task of the household (404 otherwise) and
// checks that dueOn is still its pending vez (409 otherwise) for action
// (KindDone, KindSkipped or actionPostpone). A task done once is pending
// while not done and is never skipped (400). An undated one has no vez: a
// dueOn sent for it means the client is stale (409); it can only be marked
// done (D4: 400 otherwise). A dated one (#173) has its day as its vez: no
// dueOn means the client is stale (409).
func pendingTask(tx core.App, householdID, taskID, dueOn, action string, loc *time.Location) (*core.Record, Day, error) {
	task, err := findInHousehold(tx, colTasks, householdID, taskID)
	if err != nil {
		return nil, Day{}, err
	}
	if task == nil {
		return nil, Day{}, apis.NewNotFoundError(msgTaskNotFound, nil)
	}
	dueOn = strings.TrimSpace(dueOn)
	if task.GetString("repeat") == RepeatOnce {
		dated := !task.GetDateTime("due_on").IsZero()
		switch {
		case !dated && action != KindDone:
			return nil, Day{}, apis.NewBadRequestError(msgUndatedOnly, nil)
		case action == KindSkipped:
			return nil, Day{}, apis.NewBadRequestError(msgOnceNoSkip, nil)
		case task.GetBool("paused"):
			return nil, Day{}, apis.NewBadRequestError("La tarea está en pausa.", nil)
		case task.GetBool("done") || (dueOn != "") != dated:
			return nil, Day{}, errStale()
		case !dated:
			return task, Day{}, nil
		}
	}
	vez, ok := resolveDay(dueOn, loc)
	if !ok {
		return nil, Day{}, apis.NewBadRequestError(msgBadVez, nil)
	}
	if task.GetBool("paused") {
		return nil, Day{}, apis.NewBadRequestError("La tarea está en pausa.", nil)
	}
	due := DayIn(task.GetDateTime("due_on").Time(), loc)
	if vez != due {
		return nil, Day{}, errStale()
	}
	return task, due, nil
}

// Mark records the pending vez dueOn of a task as done or skipped by actorID
// at now, in one transaction (D2, D3, D5, D6): it writes the history entry
// (who did it, everyone it was for, which vez, the previous state for undo)
// and schedules the next vez. Done passes the turn to the next person after
// whose it was; skipped keeps it. A task done once (undated, dueOn "", or
// dated, #173) is only marked done: it becomes inactive (done), keeps its
// day and is not rescheduled. If dueOn is not
// the pending vez any more, 409 and nothing changes. The caller authorizes.
func Mark(app core.App, householdID, taskID, dueOn, kind, actorID string, now time.Time) (*MarkResult, error) {
	res := &MarkResult{}
	err := app.RunInTransaction(func(tx core.App) error {
		loc, err := householdLocation(tx, householdID)
		if err != nil {
			return err
		}
		task, due, err := pendingTask(tx, householdID, taskID, dueOn, kind, loc)
		if err != nil {
			return err
		}
		members, err := memberSet(tx, householdID)
		if err != nil {
			return err
		}
		dueTo := responsible(task, members)
		collection, err := tx.FindCachedCollectionByNameOrId(colCompletions)
		if err != nil {
			return err
		}
		c := core.NewRecord(collection)
		c.Load(map[string]any{
			"household":     householdID,
			"task":          task.Id,
			"task_title":    task.GetString("title"),
			"kind":          kind,
			"done_by":       actorID,
			"due_to":        first(dueTo),
			"due_to_people": dueTo,
			"due_on":        task.GetDateTime("due_on"),
			"done_at":       now.UTC(),
			"prev_due_on":   task.GetDateTime("due_on"),
			"prev_turn":     task.GetString("turn"),
		})
		if err := tx.Save(c); err != nil {
			return err
		}
		if task.GetString("repeat") == RepeatOnce {
			task.Set("done", true)
		} else {
			task.Set("due_on", ruleOf(task).Next(due, DayIn(now, loc)).Stored(loc))
			if kind == KindDone && task.GetString("assign_mode") == AssignRotation {
				task.Set("turn", nextTurn(task.GetStringSlice("rotation"), first(dueTo), members))
			}
		}
		if err := tx.Save(task); err != nil {
			return err
		}
		if task.GetBool("done") {
			if err := purgeDoneUndated(tx, householdID, task.Id); err != nil {
				return err
			}
		}
		res.Task, res.Completion = task, c
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// Postpone moves the pending vez dueOn to the day to ("" = the day after the
// vez or after today, whichever is later), keeping the person and writing no
// history (D6). to must be after the vez, not before today and at most the
// vez that would follow it (a dated task done once, #173: at most
// MaxFirstDays from today). An undated task cannot be postponed. The caller
// authorizes.
func Postpone(app core.App, householdID, taskID, dueOn, to string, now time.Time) (*core.Record, error) {
	var out *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		loc, err := householdLocation(tx, householdID)
		if err != nil {
			return err
		}
		task, due, err := pendingTask(tx, householdID, taskID, dueOn, actionPostpone, loc)
		if err != nil {
			return err
		}
		today := DayIn(now, loc)
		from := maxDay(due, today)
		target := from.AddDays(1)
		if to = strings.TrimSpace(to); to != "" {
			var ok bool
			if target, ok = ParseDay(to); !ok {
				return apis.NewBadRequestError("Elige un día válido.", nil)
			}
		}
		if task.GetString("repeat") == RepeatOnce {
			if !target.After(due) || target.Before(today) || target.After(today.AddDays(MaxFirstDays)) {
				return apis.NewBadRequestError("Elige un día a partir de hoy, después de la fecha prevista y como mucho dentro de un año.", nil)
			}
		} else if limit := ruleOf(task).Next(due, from); !target.After(due) || target.Before(today) || target.After(limit) {
			return apis.NewBadRequestError("Elige un día entre hoy y la siguiente vez, después de la fecha prevista.", nil)
		}
		task.Set("due_on", target.Stored(loc))
		if err := tx.Save(task); err != nil {
			return err
		}
		out = task
		return nil
	})
	return out, err
}

// Undo removes a history entry and restores the due day and turn the task
// had before it (D13); undoing the mark of a task done once makes it pending
// again, with the day it had (none if undated; #173). Only the last entry of
// each task can be undone, and only while the task keeps its kind, done once
// or repeating (409 otherwise). The caller authorizes.
func Undo(app core.App, householdID, taskID, completionID string) (*core.Record, error) {
	if strings.TrimSpace(completionID) == "" {
		return nil, apis.NewBadRequestError("Indica qué marca quieres deshacer.", nil)
	}
	var out *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		task, err := findInHousehold(tx, colTasks, householdID, taskID)
		if err != nil {
			return err
		}
		if task == nil {
			return apis.NewNotFoundError(msgTaskNotFound, nil)
		}
		c, err := findInHousehold(tx, colCompletions, householdID, completionID)
		if err != nil {
			return err
		}
		if c == nil || c.GetString("task") != task.Id {
			return apis.NewNotFoundError("Esa marca ya no existe.", nil)
		}
		last, err := lastCompletion(tx, householdID, task.Id)
		if err != nil {
			return err
		}
		if last.Id != c.Id {
			return apis.NewApiError(409, "Solo se puede deshacer la última marca de cada tarea.", nil)
		}
		// A task done once is done only by its last mark; a mark without vez
		// is an undated one. If the task changed kind since (D7), there is
		// nothing coherent to restore.
		prev := c.GetDateTime("prev_due_on")
		once := task.GetString("repeat") == RepeatOnce
		if (once && !task.GetBool("done")) || (!once && prev.IsZero()) {
			return apis.NewApiError(409, "La tarea ha cambiado desde que se marcó; ya no se puede deshacer.", nil)
		}
		task.Set("due_on", prev)
		if once {
			// It is pending again, with the day it had.
			task.Set("done", false)
		} else {
			task.Set("turn", c.GetString("prev_turn"))
		}
		if err := tx.Save(task); err != nil {
			return err
		}
		if err := tx.Delete(c); err != nil {
			return err
		}
		out = task
		return nil
	})
	return out, err
}

// purgeDoneUndated keeps at most MaxDoneUndated done undated tasks in the
// household: the oldest ones by when they were marked (updated) are deleted
// with their history, never keep (the task just marked). Done undated tasks
// are outside MaxTasks (#150 D5), so without this their rows would grow
// without bound; rejecting the mark instead would block the household, and
// the web cannot list done undated tasks to delete them by hand.
func purgeDoneUndated(tx core.App, householdID, keep string) error {
	var old []*core.Record
	err := tx.RecordQuery(colTasks).
		AndWhere(dbx.HashExp{"household": householdID, "repeat": RepeatOnce, "done": true}).
		AndWhere(dbx.Not(dbx.HashExp{"id": keep})).
		OrderBy("updated DESC", "id DESC").
		Offset(MaxDoneUndated - 1).
		All(&old)
	if err != nil {
		return err
	}
	for _, r := range old {
		if err := tx.Delete(r); err != nil {
			return err
		}
	}
	return nil
}

func lastCompletion(app core.App, householdID, taskID string) (*core.Record, error) {
	var rows []*core.Record
	err := app.RecordQuery(colCompletions).
		AndWhere(dbx.HashExp{"household": householdID, "task": taskID}).
		OrderBy("done_at DESC", "created DESC", "rowid DESC").
		Limit(1).
		All(&rows)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, apis.NewNotFoundError("Esa marca ya no existe.", nil)
	}
	return rows[0], nil
}

// AgendaItem is one vez of a task: the pending one (Pending, Overdue when
// its day is before today) or a projected one, assuming each is done on its
// day. Assignees is whose it would be (the specific people or the turn;
// empty = anyone); Assignee is the first of them ("" = anyone), kept for the
// web deployed before #151.
type AgendaItem struct {
	Task       string   `json:"task"`
	Title      string   `json:"title"`
	Icon       string   `json:"icon"`
	Day        string   `json:"day"`
	DueOn      string   `json:"due_on"`
	AssignMode string   `json:"assign_mode"`
	Assignee   string   `json:"assignee"`
	Assignees  []string `json:"assignees"`
	Pending    bool     `json:"pending"`
	Overdue    bool     `json:"overdue"`
}

// UndatedItem is a pending undated task (not done, not paused): it has no day
// and is never in Items (D6).
type UndatedItem struct {
	Task       string   `json:"task"`
	Title      string   `json:"title"`
	Icon       string   `json:"icon"`
	AssignMode string   `json:"assign_mode"`
	Assignee   string   `json:"assignee"`
	Assignees  []string `json:"assignees"`
}

// Agenda is the answer of GET …/agenda.
type Agenda struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	Today    string        `json:"today"`
	Timezone string        `json:"timezone"`
	Items    []AgendaItem  `json:"items"`
	Undated  []UndatedItem `json:"undated"`
}

// BuildAgenda projects the veces of the household's active repeating tasks
// and the day of its pending dated tasks done once (#173)
// between from and to ("YYYY-MM-DD", both included, at most MaxAgendaDays;
// from defaults to today and to to from+6). An overdue pending vez is listed
// once (D3), when today is in the range. Paused tasks are left out (D12).
// Pending undated tasks go apart, in Undated, whatever the range. The caller
// authorizes.
func BuildAgenda(app core.App, householdID, from, to string, now time.Time) (*Agenda, error) {
	loc, err := householdLocation(app, householdID)
	if err != nil {
		return nil, err
	}
	today := DayIn(now, loc)
	start, end := today, Day{}
	bad := apis.NewBadRequestError("El periodo no es válido.", nil)
	if from != "" {
		var ok bool
		if start, ok = ParseDay(from); !ok {
			return nil, bad
		}
	}
	// A start far from today would only make the projection walk (and is
	// never needed by the web).
	if start.Before(today.AddDays(-MaxAgendaOffset)) || start.After(today.AddDays(MaxAgendaOffset)) {
		return nil, bad
	}
	end = start.AddDays(6)
	if to != "" {
		var ok bool
		if end, ok = ParseDay(to); !ok {
			return nil, bad
		}
	}
	if end.Before(start) || end.After(start.AddDays(MaxAgendaDays-1)) {
		return nil, apis.NewBadRequestError("El periodo debe ser de 1 a 31 días.", nil)
	}
	items, err := project(app, householdID, loc, today, start, end)
	if err != nil {
		return nil, err
	}
	undated, err := PendingUndated(app, householdID)
	if err != nil {
		return nil, err
	}
	return &Agenda{From: start.String(), To: end.String(), Today: today.String(), Timezone: loc.String(), Items: items, Undated: undated}, nil
}

// PendingUndated lists the household's undated tasks (done once, without a
// day) that are neither done nor paused, with whose they are, by title. For
// the agenda and the weekly notice.
func PendingUndated(app core.App, householdID string) ([]UndatedItem, error) {
	tasks, err := app.FindAllRecords(colTasks, dbx.HashExp{"household": householdID, "repeat": RepeatOnce, "due_on": "", "paused": false, "done": false})
	if err != nil {
		return nil, err
	}
	members, err := memberSet(app, householdID)
	if err != nil {
		return nil, err
	}
	out := make([]UndatedItem, 0, len(tasks))
	for _, t := range tasks {
		who := responsible(t, members)
		out = append(out, UndatedItem{
			Task: t.Id, Title: t.GetString("title"), Icon: t.GetString("icon"),
			AssignMode: t.GetString("assign_mode"), Assignee: first(who), Assignees: who,
		})
	}
	slices.SortFunc(out, func(a, b UndatedItem) int {
		return cmp.Or(cmp.Compare(a.Title, b.Title), cmp.Compare(a.Task, b.Task))
	})
	return out, nil
}

// DueToday is what is due today in the household, and whose it is: the
// pending vez of each active task with a day (repeating or dated once, #173)
// due today or overdue (undated tasks are never due, D3). For reminders (E8).
func DueToday(app core.App, householdID string, now time.Time) ([]AgendaItem, error) {
	loc, err := householdLocation(app, householdID)
	if err != nil {
		return nil, err
	}
	today := DayIn(now, loc)
	items, err := project(app, householdID, loc, today, today, today)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(it AgendaItem) bool { return !it.Pending }), nil
}

// project lists the veces in [start, end] of every active repeating task and
// the day of every pending dated task done once (#173), which has only that
// vez (overdue once past it, like a repeating one).
func project(app core.App, householdID string, loc *time.Location, today, start, end Day) ([]AgendaItem, error) {
	tasks, err := app.FindAllRecords(colTasks, dbx.HashExp{"household": householdID, "paused": false})
	if err != nil {
		return nil, err
	}
	members, err := memberSet(app, householdID)
	if err != nil {
		return nil, err
	}
	items := []AgendaItem{}
	for _, t := range tasks {
		rule := ruleOf(t)
		if rule.Repeat == RepeatOnce && (t.GetBool("done") || t.GetDateTime("due_on").IsZero()) {
			continue
		}
		rotation := t.GetStringSlice("rotation")
		mode := t.GetString("assign_mode")
		people := responsible(t, members)
		who := first(people)
		day := DayIn(t.GetDateTime("due_on").Time(), loc)
		// Each step moves at least one day, so this ends.
		for pending := true; !day.After(end); pending = false {
			overdue := pending && day.Before(today)
			in := !day.Before(start)
			if overdue {
				in = !today.Before(start) && !today.After(end)
			}
			if in {
				if mode == AssignRotation {
					people = []string{}
					if who != "" {
						people = []string{who}
					}
				}
				items = append(items, AgendaItem{
					Task: t.Id, Title: t.GetString("title"), Icon: t.GetString("icon"),
					Day: day.String(), DueOn: day.Stored(loc).Format("2006-01-02 15:04:05.000Z"),
					AssignMode: mode, Assignee: who, Assignees: people, Pending: pending, Overdue: overdue,
				})
			}
			if rule.Repeat == RepeatOnce {
				break
			}
			day = rule.Next(day, maxDay(day, today))
			if mode == AssignRotation {
				who = nextTurn(rotation, who, members)
			}
			// Every N days: jump straight to the first vez from start.
			if rule.Repeat == RepeatEveryDays && day.Before(start) {
				n := max(rule.IntervalDays, 1)
				k := (daysBetween(day, start) + n - 1) / n
				day = day.AddDays(k * n)
				if mode == AssignRotation {
					who = advanceTurn(rotation, who, members, k)
				}
			}
		}
	}
	slices.SortFunc(items, func(a, b AgendaItem) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.Title, b.Title), cmp.Compare(a.Task, b.Task))
	})
	return items, nil
}
