package shopping

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

// TypeItemsAdded is the push notice type of products added by others (E8,
// #141). Off by default: each person turns it on.
const TypeItemsAdded = ID + ".items_added"

// itemsAddedTTL: a grouped notice older than this is not sent (D6).
const itemsAddedTTL = 2 * time.Hour

// maxNamedActors is how many people the text names ("Ana, Luis y 2 más").
const maxNamedActors = 2

func registerPush(app core.App) error {
	if err := notify.RegisterType(app, notify.Type{
		ID: TypeItemsAdded, Module: ID, Label: "Cambios en la lista de la compra", Default: false, Format: formatItemsAdded,
	}); err != nil {
		return err
	}
	app.OnRecordAfterCreateSuccess(colItems).BindFunc(notifyItemAdded)
	return nil
}

// notifyItemAdded publishes every new item (sync or Service, so also those
// that meals adds) as a grouped notice to the rest of the household: the
// core adds them up per person (2 min of calm, at most one every 30 min per
// person and household, D9). Checking or deleting items never notifies.
func notifyItemAdded(e *core.RecordEvent) error {
	if err := e.Next(); err != nil {
		return err
	}
	household := e.Record.GetString("household")
	members, err := e.App.FindAllRecords("memberships", dbx.HashExp{"household": household})
	if err != nil {
		return err
	}
	recipients := make([]string, 0, len(members))
	for _, m := range members {
		recipients = append(recipients, m.GetString("user"))
	}
	return notify.Publish(e.App, notify.Notice{
		Household:  household,
		Type:       TypeItemsAdded,
		Recipients: recipients,
		Actor:      e.Record.GetString("added_by"),
		Group:      "shopping:" + household,
		Count:      1,
		URL:        "/h/" + household + "/" + ID,
		Tag:        "shopping-" + household,
		Topic:      "shopping-" + household,
		ExpiresAt:  notify.Now(e.App).Add(itemsAddedTTL),
	})
}

// formatItemsAdded: title "<casa> · Compra"; body "Ana ha añadido 4 cosas a
// Compra semanal" / "Ana y Luis han añadido 6 cosas". Names are the
// nicknames in the household (else the account name, never the email); the
// list is named only when all the grouped items are in the same one. Never
// product names (analysis §6).
func formatItemsAdded(app core.App, g notify.GroupState) (string, string, error) {
	h, err := app.FindRecordById("households", g.Household)
	if err != nil {
		return "", "", err
	}
	names := make([]string, 0, len(g.Actors))
	for _, a := range g.Actors {
		n, err := memberName(app, g.Household, a)
		if err != nil {
			return "", "", err
		}
		names = append(names, n)
	}
	var who string
	switch n := len(names); {
	case n == 0:
		who = "Alguien ha"
	case n == 1:
		who = names[0] + " ha"
	case n <= maxNamedActors:
		who = strings.Join(names[:n-1], ", ") + " y " + names[n-1] + " han"
	default:
		who = fmt.Sprintf("%s y %d más han", strings.Join(names[:maxNamedActors], ", "), n-maxNamedActors)
	}
	what := "1 cosa"
	if g.Count != 1 {
		what = fmt.Sprintf("%d cosas", g.Count)
	}
	body := who + " añadido " + what
	list, err := groupList(app, g)
	if err != nil {
		return "", "", err
	}
	if list != "" {
		body += " a " + list
	}
	return h.GetString("name") + " · Compra", body, nil
}

// memberName is how the household sees a person: the nickname, else the
// account name; "Alguien" if they left or have neither.
func memberName(app core.App, household, user string) (string, error) {
	m, err := app.FindFirstRecordByFilter("memberships", "household = {:h} && user = {:u}", dbx.Params{"h": household, "u": user})
	if errors.Is(err, sql.ErrNoRows) {
		return "Alguien", nil
	}
	if err != nil {
		return "", err
	}
	if n := strings.TrimSpace(m.GetString("nickname")); n != "" {
		return n, nil
	}
	u, err := app.FindRecordById("users", user)
	if err != nil {
		return "", err
	}
	if n := strings.TrimSpace(u.GetString("name")); n != "" {
		return n, nil
	}
	return "Alguien", nil
}

// groupList is the name of the list of the grouped items when they are all
// in one: the newest g.Count items the actors added in the household (each
// one is published once, after it is saved). "" otherwise.
func groupList(app core.App, g notify.GroupState) (string, error) {
	if len(g.Actors) == 0 || g.Count < 1 {
		return "", nil
	}
	actors := make([]any, len(g.Actors))
	for i, a := range g.Actors {
		actors[i] = a
	}
	var lists []string
	err := app.DB().Select("list").From(colItems).
		Where(dbx.HashExp{"household": g.Household}).AndWhere(dbx.In("added_by", actors...)).
		OrderBy("created DESC", "id DESC").Limit(int64(g.Count)).Column(&lists)
	if err != nil {
		return "", err
	}
	if len(lists) == 0 {
		return "", nil
	}
	for _, l := range lists[1:] {
		if l != lists[0] {
			return "", nil
		}
	}
	list, err := findInHousehold(app, colLists, g.Household, lists[0])
	if err != nil || list == nil {
		return "", err
	}
	return list.GetString("name"), nil
}
