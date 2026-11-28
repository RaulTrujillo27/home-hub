package board

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/rules"
)

const collection = "board_notes"

// Colors is the closed palette of a note.
var Colors = []string{"yellow", "green", "blue", "pink", "purple", "gray"}

// Rules (all on top of rules.ModuleMember, so a disabled board blocks
// everything; decision D3 in #4):
//   - create: any member, as themself (author = caller);
//   - update: the author is fixed and the note cannot change household; text
//     and color only by the author, pinned by any member;
//   - delete: the author, an owner of the household or a platform admin who
//     is a member of it.
var (
	memberRule = rules.ModuleMember("household", ID)
	createRule = memberRule + ` && @request.body.author = @request.auth.id`
	updateRule = memberRule +
		` && (@request.body.author:isset = false || @request.body.author = author)` +
		` && (@request.body.household:isset = false || @request.body.household = household)` +
		` && (author = @request.auth.id || (@request.body.text:isset = false && @request.body.color:isset = false))`
	deleteRule = memberRule + ` && (author = @request.auth.id || ` + rules.OwnerOf("household") + ` || @request.auth.platform_role = "admin")`
)

func init() {
	core.AppMigrations.Register(notesUp, notesDown, "1796169600_board_notes.go")
}

func notesUp(app core.App) error {
	households, err := app.FindCollectionByNameOrId("households")
	if err != nil {
		return err
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	c := core.NewBaseCollection(collection)
	c.ListRule, c.ViewRule = &memberRule, &memberRule
	c.CreateRule, c.UpdateRule, c.DeleteRule = &createRule, &updateRule, &deleteRule
	c.Fields.Add(
		&core.RelationField{Name: "household", CollectionId: households.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "author", CollectionId: users.Id, Required: true, MaxSelect: 1, CascadeDelete: true},
		// At least one non-blank character.
		&core.TextField{Name: "text", Required: true, Min: 1, Max: 500, Pattern: `\S`},
		&core.SelectField{Name: "color", Values: Colors, Required: true, MaxSelect: 1},
		&core.BoolField{Name: "pinned"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	c.AddIndex("idx_board_notes_household", false, "household, pinned, created", "")
	return app.Save(c)
}

func notesDown(app core.App) error {
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		return err
	}
	return app.Delete(c)
}
