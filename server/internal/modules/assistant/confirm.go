package assistant

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// Created is one thing saved by confirm, with the page where it is.
type Created struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Link string `json:"link"`
}

// ConfirmResult is the answer of confirm.
type ConfirmResult struct {
	Created []Created `json:"created"`
}

const (
	msgNothingToSave = "No hay nada que guardar."
	msgTooManyCards  = "Se pueden guardar como máximo 20 cosas a la vez."
	reasonBadCard    = "La tarjeta no es válida."
	reasonNoTitle    = "Falta el nombre."
	reasonLongTitle  = "El nombre no puede tener más de %d caracteres."
	reasonBadQty     = "La cantidad no es válida."
	reasonBadUnit    = "La unidad no es válida."
	reasonBadList    = "Esa lista no es de esta casa."
	reasonNoDay      = "Elige el día."
	reasonBadDay     = "La fecha no es válida."
	reasonBadTime    = "La hora no es válida."
	reasonBadRepeat  = "La repetición no es válida."
	reasonBadPerson  = "Esa persona no es de esta casa."
	reasonTooPeople  = "Hay demasiadas personas."
)

var (
	timePattern   = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	servicePrefix = regexp.MustCompile(`^(?:Evento|Tarea|Producto) \d+: `)
	eventRepeats  = []string{calendar.RepeatNone, calendar.RepeatDaily, calendar.RepeatWeekly, calendar.RepeatMonthly, calendar.RepeatYearly}
	choreRepeats  = []string{chores.RepeatOnce, chores.RepeatEveryDays, chores.RepeatWeekdays, chores.RepeatMonthly}
)

// cardError is a 400 or 403 about card i: "Tarjeta N: …" and data.index.
func cardError(status, i int, reason string) error {
	e := apis.NewApiError(status, fmt.Sprintf("Tarjeta %d: %s", i+1, reason), nil)
	e.Data = map[string]any{"index": i}
	return e
}

// serviceError maps a 400/403 of a target Service to card i; anything
// else is unexpected and propagates.
func serviceError(i int, err error) error {
	var apiErr *router.ApiError
	if errors.As(err, &apiErr) && (apiErr.Status == 400 || apiErr.Status == 403) {
		return cardError(apiErr.Status, i, servicePrefix.ReplaceAllString(apiErr.Message, ""))
	}
	return err
}

// Confirm saves the cards the person kept, on behalf of the actor, through
// the public Services of the target modules (CA-6). It trusts nothing of
// the client: every card is validated again here and then by the Service;
// lists and people must be of the household. All or nothing (D5): one
// transaction, and the first card that fails is reported by index (400, or
// 403 if its module is not enabled).
func (s *Service) Confirm(app core.App, house, actorID string, cards []Card) (ConfirmResult, error) {
	switch {
	case len(cards) == 0:
		return ConfirmResult{}, apis.NewBadRequestError(msgNothingToSave, nil)
	case len(cards) > MaxItems:
		return ConfirmResult{}, apis.NewBadRequestError(msgTooManyCards, nil)
	}
	mods, err := enabledTargets(app, house)
	if err != nil {
		return ConfirmResult{}, err
	}
	members, err := householdMembers(app, house)
	if err != nil {
		return ConfirmResult{}, err
	}
	var lists []shopping.List
	if slices.Contains(mods, shopping.ID) && slices.ContainsFunc(cards, func(c Card) bool { return c.Kind == KindShopping && c.List != "" }) {
		if lists, err = s.shopping.Lists(app, house, actorID); err != nil {
			return ConfirmResult{}, err
		}
	}
	v := validator{mods: mods, members: members, lists: lists}
	for i := range cards {
		cards[i] = normalizeCard(cards[i])
		if status, reason := v.check(cards[i]); reason != "" {
			return ConfirmResult{}, cardError(status, i, reason)
		}
	}
	res := ConfirmResult{Created: make([]Created, 0, len(cards))}
	err = app.RunInTransaction(func(tx core.App) error {
		for i, c := range cards {
			id, err := s.create(tx, house, actorID, c)
			if err != nil {
				return serviceError(i, err)
			}
			res.Created = append(res.Created, Created{Kind: c.Kind, ID: id, Link: link(house, c.Kind)})
		}
		return nil
	})
	if err != nil {
		return ConfirmResult{}, err
	}
	return res, nil
}

// link is the page of the target module.
func link(house, kind string) string {
	switch kind {
	case KindShopping:
		return "/h/" + house + "/" + shopping.ID
	case KindEvent:
		return "/h/" + house + "/" + calendar.ID
	}
	return "/h/" + house + "/" + chores.ID
}

// create saves one card through its Service, inside tx.
func (s *Service) create(tx core.App, house, actorID string, c Card) (string, error) {
	var ids []string
	var err error
	switch c.Kind {
	case KindShopping:
		ids, err = s.shopping.AddItems(tx, shopping.AddItemsInput{
			HouseholdID: house, ListID: c.List, ActorID: actorID, Source: shopping.SourceManual,
			Items: []shopping.NewItem{{Name: c.Name, Quantity: c.Quantity, Unit: c.Unit}},
		})
	case KindEvent:
		ids, err = s.calendar.CreateEvents(tx, calendar.CreateEventsInput{
			HouseholdID: house, ActorID: actorID,
			Events: []calendar.NewEvent{{
				Title: c.Title, AllDay: c.Time == "", StartDay: c.Day, StartTime: c.Time,
				Members: c.People, Repeat: c.Repeat,
			}},
		})
	default:
		mode := chores.AssignAnyone
		if len(c.People) > 0 {
			mode = chores.AssignFixed
		}
		ids, err = s.chores.CreateTasks(tx, chores.CreateTasksInput{
			HouseholdID: house, ActorID: actorID,
			Tasks: []chores.NewTask{{
				Title: c.Title, Repeat: c.Repeat, IntervalDays: c.IntervalDays, Weekdays: c.Weekdays,
				MonthDay: c.MonthDay, AssignMode: mode, People: c.People, FirstDay: c.FirstDay,
			}},
		})
	}
	if err != nil {
		return "", err
	}
	if len(ids) != 1 {
		return "", fmt.Errorf("assistant: %s service created %d records, want 1", c.Kind, len(ids))
	}
	return ids[0], nil
}

// normalizeCard trims texts and fills the default repetition.
func normalizeCard(c Card) Card {
	c.Name, c.Unit, c.Title = clean(c.Name), clean(c.Unit), clean(c.Title)
	c.AskWho = false
	if c.Repeat == "" {
		switch c.Kind {
		case KindEvent:
			c.Repeat = calendar.RepeatNone
		case KindChore:
			c.Repeat = chores.RepeatOnce
		}
	}
	return c
}

type validator struct {
	mods    []string
	members []Member
	lists   []shopping.List
}

// check validates one card: (status, reason), reason "" when valid.
func (v validator) check(c Card) (int, string) {
	const bad, forbidden = 400, 403
	module, reasonOff := "", ""
	switch c.Kind {
	case KindShopping:
		module, reasonOff = shopping.ID, reasonNoShopping
	case KindEvent:
		module, reasonOff = calendar.ID, reasonNoCalendar
	case KindChore:
		module, reasonOff = chores.ID, reasonNoChores
	default:
		return bad, reasonBadCard
	}
	if !slices.Contains(v.mods, module) {
		return forbidden, reasonOff
	}
	if r := c.foreignFields(); r {
		return bad, reasonBadCard
	}
	switch c.Kind {
	case KindShopping:
		if r := titleReason(c.Name, shopping.MaxName); r != "" {
			return bad, r
		}
		if math.IsNaN(c.Quantity) || math.IsInf(c.Quantity, 0) || c.Quantity < 0 || c.Quantity > shopping.MaxQuantity {
			return bad, reasonBadQty
		}
		if !okText(c.Unit) || utf8.RuneCountInString(c.Unit) > shopping.MaxUnit {
			return bad, reasonBadUnit
		}
		if c.List != "" && !slices.ContainsFunc(v.lists, func(l shopping.List) bool { return l.ID == c.List }) {
			return bad, reasonBadList
		}
	case KindEvent:
		if r := titleReason(c.Title, calendar.MaxTitle); r != "" {
			return bad, r
		}
		if c.Day == "" {
			return bad, reasonNoDay
		}
		if _, err := time.Parse(time.DateOnly, c.Day); err != nil {
			return bad, reasonBadDay
		}
		if c.Time != "" && !timePattern.MatchString(c.Time) {
			return bad, reasonBadTime
		}
		if !slices.Contains(eventRepeats, c.Repeat) {
			return bad, reasonBadRepeat
		}
		if r := v.peopleReason(c.People, calendar.MaxMembers); r != "" {
			return bad, r
		}
	case KindChore:
		if r := titleReason(c.Title, chores.MaxTitle); r != "" {
			return bad, r
		}
		if !slices.Contains(choreRepeats, c.Repeat) {
			return bad, reasonBadRepeat
		}
		if c.FirstDay != "" {
			if _, err := time.Parse(time.DateOnly, c.FirstDay); err != nil {
				return bad, reasonBadDay
			}
		}
		if r := v.peopleReason(c.People, chores.MaxPeople); r != "" {
			return bad, r
		}
	}
	return 0, ""
}

// foreignFields reports fields that do not belong to the card's kind.
func (c Card) foreignFields() bool {
	shoppingSet := c.Name != "" || c.Quantity != 0 || c.Unit != "" || c.List != ""
	eventSet := c.Day != "" || c.Time != ""
	choreSet := c.IntervalDays != 0 || len(c.Weekdays) > 0 || c.MonthDay != 0 || c.FirstDay != ""
	commonSet := c.Title != "" || len(c.People) > 0 || c.Repeat != ""
	switch c.Kind {
	case KindShopping:
		return eventSet || choreSet || commonSet
	case KindEvent:
		return shoppingSet || choreSet
	}
	return shoppingSet || eventSet
}

func titleReason(s string, max int) string {
	switch {
	case s == "" || !okText(s):
		return reasonNoTitle
	case utf8.RuneCountInString(s) > max:
		return fmt.Sprintf(reasonLongTitle, max)
	}
	return ""
}

// peopleReason: every person is a current member of the household, once.
func (v validator) peopleReason(people []string, max int) string {
	if len(people) > max {
		return reasonTooPeople
	}
	for i, p := range people {
		if slices.Index(people, p) != i || !slices.ContainsFunc(v.members, func(m Member) bool { return m.ID == p }) {
			return reasonBadPerson
		}
	}
	return ""
}
