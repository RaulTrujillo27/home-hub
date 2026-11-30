package expenses

import (
	"fmt"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// DeleteCategory moves every entry of categoryID to moveTo ("" = the
// household's default category, "Otros") and deletes the category, all in
// one transaction (D2 in #8): entries are never deleted nor left without a
// category. It returns how many entries were moved. The caller authorizes;
// actorID becomes updated_by of the moved entries.
func DeleteCategory(app core.App, householdID, categoryID, moveTo, actorID string) (int, error) {
	moved := 0
	err := app.RunInTransaction(func(tx core.App) error {
		if err := ensureDefaultCategories(tx, householdID); err != nil {
			return err
		}
		category, err := findInHousehold(tx, colCategories, householdID, categoryID)
		if err != nil {
			return err
		}
		if category == nil {
			return apis.NewNotFoundError("La categoría no existe.", nil)
		}
		if category.GetBool("is_default") {
			return apis.NewBadRequestError(fmt.Sprintf("La categoría «%s» no se puede borrar.", category.GetString("name")), nil)
		}
		var target *core.Record
		switch {
		case moveTo == category.Id:
			return apis.NewBadRequestError("Elige otra categoría a la que mover los gastos.", nil)
		case moveTo == "":
			target, err = tx.FindFirstRecordByFilter(colCategories, "household = {:h} && is_default = true", dbx.Params{"h": householdID})
		default:
			target, err = findInHousehold(tx, colCategories, householdID, moveTo)
		}
		if err != nil {
			return err
		}
		if target == nil {
			return apis.NewBadRequestError("La categoría de destino no existe.", nil)
		}
		entries, err := tx.FindAllRecords(colEntries, dbx.HashExp{"household": householdID, "category": category.Id})
		if err != nil {
			return err
		}
		for _, e := range entries {
			e.Set("category", target.Id)
			e.Set("updated_by", actorID)
			if err := tx.Save(e); err != nil {
				return err
			}
		}
		moved = len(entries)
		return tx.Delete(category)
	})
	if err != nil {
		return 0, err
	}
	return moved, nil
}
