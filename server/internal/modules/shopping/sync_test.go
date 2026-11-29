package shopping_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

func rev(r opResult) int {
	v, _ := r.Record["rev"].(float64)
	return int(v)
}

func TestSyncCreateIsIdempotent(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	alice := coretest.Alice
	op := createOp("op-create-0001", "itemnew00000001", map[string]any{"name": "  Leche  ", "quantity": 1.5, "unit": "l", "category": "dairy_eggs", "note": "sin lactosa"})

	res := a.sync(coretest.HouseA, alice, op)
	wantStatus(t, "first create", res[0], "applied")
	r := res[0].Record
	if r["id"] != "itemnew00000001" || r["name"] != "Leche" || r["quantity"] != 1.5 || r["unit"] != "l" || r["list"] != listSuperA ||
		r["added_by"] != alice || r["source"] != "manual" || r["household"] != coretest.HouseA || rev(res[0]) != 1 {
		t.Fatalf("created record = %v", r)
	}

	// Same operation again, and another operation with the same item id.
	res = a.sync(coretest.HouseA, alice, op, createOp("op-create-0002", "itemnew00000001", map[string]any{"name": "Leche"}))
	wantStatus(t, "resent op", res[0], "already_applied")
	wantStatus(t, "same id, new op", res[1], "already_applied")
	if res[0].Record["id"] != "itemnew00000001" {
		t.Fatalf("already_applied without state: %v", res[0])
	}
	if n := a.count("shopping_items", dbx.HashExp{"id": "itemnew00000001"}); n != 1 {
		t.Fatalf("items with that id = %d", n)
	}
	// Two members adding "Leche" with their own ids: two items (D7).
	res = a.sync(coretest.HouseA, coretest.Carol, createOp("op-create-0003", "itemnew00000002", map[string]any{"name": "Leche"}))
	wantStatus(t, "duplicate by name", res[0], "applied")
}

func TestSyncUpdateAndDeleteAreIdempotent(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)

	first := updateOp("op-upd-a-0001", itemBreadA, 1, map[string]any{"name": "Pan integral"})
	wantStatus(t, "alice renames", a.sync(coretest.HouseA, coretest.Alice, first)[0], "applied")
	wantStatus(t, "carol renames later", a.sync(coretest.HouseA, coretest.Carol, updateOp("op-upd-c-0001", itemBreadA, 2, map[string]any{"name": "Pan de molde"}))[0], "applied")
	res := a.sync(coretest.HouseA, coretest.Alice, first)
	wantStatus(t, "alice resends", res[0], "already_applied")
	if got := a.item(itemBreadA).GetString("name"); got != "Pan de molde" || res[0].Record["name"] != "Pan de molde" {
		t.Fatalf("a replayed update overwrote a newer one: %q", got)
	}
	if got := a.item(itemBreadA).GetInt("rev"); got != 3 {
		t.Fatalf("rev = %d, want 3", got)
	}

	del := deleteOp("op-del-a-0001", itemBreadA)
	res = a.sync(coretest.HouseA, coretest.Alice, del, del)
	wantStatus(t, "delete", res[0], "applied")
	wantStatus(t, "delete resent", res[1], "already_applied")
	if !res[0].Deleted || res[0].Record != nil || a.item(itemBreadA) != nil {
		t.Fatalf("delete result = %+v", res[0])
	}
	// A create replay after the delete does not bring it back (D1).
	res = a.sync(coretest.HouseA, coretest.Carol, createOp("op-recreate-01", itemBreadA, map[string]any{"name": "Pan"}))
	wantStatus(t, "recreate deleted id", res[0], "rejected")
	if a.item(itemBreadA) != nil {
		t.Fatal("deleted item came back")
	}
}

// Conflicts between two members of the house (Alice and Carol), both offline
// on revision 1 of the item.
func TestSyncConflicts(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)
	alice, carol := coretest.Alice, coretest.Carol

	// Different fields merge.
	wantStatus(t, "alice name", a.sync(coretest.HouseA, alice, updateOp("op-merge-a-01", itemBreadA, 1, map[string]any{"name": "Pan integral"}))[0], "applied")
	res := a.sync(coretest.HouseA, carol, updateOp("op-merge-c-01", itemBreadA, 1, map[string]any{"quantity": 2}))
	wantStatus(t, "carol quantity", res[0], "applied")
	if res[0].Record["name"] != "Pan integral" || res[0].Record["quantity"] != 2.0 {
		t.Fatalf("merge = %v", res[0].Record)
	}

	// Same field: the last one to reach the server wins.
	a.sync(coretest.HouseA, carol, updateOp("op-lww-c-0001", itemBreadA, 1, map[string]any{"note": "de Carol"}))
	a.sync(coretest.HouseA, alice, updateOp("op-lww-a-0001", itemBreadA, 1, map[string]any{"note": "de Alice"}))
	if got := a.item(itemBreadA).GetString("note"); got != "de Alice" {
		t.Fatalf("note = %q, want the last arrival", got)
	}

	// Check wins over an uncheck that did not see it.
	base := a.item(itemBreadA).GetInt("rev")
	res = a.sync(coretest.HouseA, alice, updateOp("op-chk-a-0001", itemBreadA, base, map[string]any{"checked": true}))
	wantStatus(t, "alice checks", res[0], "applied")
	if res[0].Record["checked_by"] != alice || !strings.HasSuffix(res[0].Record["checked_at"].(string), "Z") {
		t.Fatalf("checked state = %v", res[0].Record)
	}
	res = a.sync(coretest.HouseA, carol, updateOp("op-unchk-c-01", itemBreadA, base, map[string]any{"checked": false, "unit": "barra"}))
	wantStatus(t, "carol unchecks unseen", res[0], "applied")
	if len(res[0].Ignored) != 1 || res[0].Ignored[0] != "checked" {
		t.Fatalf("ignored = %v", res[0].Ignored)
	}
	bread := a.item(itemBreadA)
	if !bread.GetBool("checked") || bread.GetString("checked_by") != alice || bread.GetString("unit") != "barra" {
		t.Fatalf("after unseen uncheck: %v", bread.FieldsData())
	}
	// An uncheck that saw the check applies.
	res = a.sync(coretest.HouseA, carol, updateOp("op-unchk-c-02", itemBreadA, rev(res[0]), map[string]any{"checked": false}))
	wantStatus(t, "carol unchecks seen", res[0], "applied")
	bread = a.item(itemBreadA)
	if bread.GetBool("checked") || bread.GetString("checked_by") != "" || !bread.GetDateTime("checked_at").IsZero() || len(res[0].Ignored) != 0 {
		t.Fatalf("after seen uncheck: %v", bread.FieldsData())
	}

	// D1: delete wins over an offline edit, and the editor is told why.
	wantStatus(t, "alice deletes", a.sync(coretest.HouseA, alice, deleteOp("op-d1-a-00001", itemMilkA))[0], "applied")
	res = a.sync(coretest.HouseA, carol, updateOp("op-d1-c-00001", itemMilkA, 1, map[string]any{"quantity": 3}))
	wantStatus(t, "edit after delete", res[0], "rejected")
	if !res[0].Deleted || res[0].DeletedBy != alice || res[0].Reason != "Otra persona borró este producto." || res[0].Record != nil {
		t.Fatalf("D1 result = %+v", res[0])
	}
	if a.item(itemMilkA) != nil {
		t.Fatal("edit resurrected a deleted item")
	}
	// Edit first, delete later: still deleted.
	a.sync(coretest.HouseA, carol, updateOp("op-d1-c-00002", itemBreadA, 1, map[string]any{"quantity": 4}))
	wantStatus(t, "delete after edit", a.sync(coretest.HouseA, alice, deleteOp("op-d1-a-00002", itemBreadA))[0], "applied")
	if a.item(itemBreadA) != nil {
		t.Fatal("delete did not win")
	}
}

// Invalid or forbidden operations are rejected one by one with a Spanish
// reason; the rest of the batch is applied.
func TestSyncRejectionsDoNotAbortBatch(t *testing.T) {
	w := shoppingWorld(t, true)
	a := newAPI(t, w)

	res := a.sync(coretest.HouseA, coretest.Alice,
		createOp("op-bad-00001", "itembad00000001", map[string]any{"name": "   "}),
		updateOp("op-bad-00002", itemB, 1, map[string]any{"name": "De A"}),
		createOp("op-good-0001", "itemgood0000001", map[string]any{"name": "Huevos", "category": "dairy_eggs"}),
		createOp("op-bad-00003", "NOT-AN-ID", map[string]any{"name": "Algo"}),
		map[string]any{"opId": "op-bad-00004", "type": "explode", "id": itemBreadA},
		updateOp("op-bad-00005", itemBreadA, 1, map[string]any{"added_by": coretest.Carol}),
		createOp("op-bad-00006", "itembad00000006", map[string]any{"name": "Algo", "category": "jewels"}),
		createOp("op-bad-00007", "itembad00000007", map[string]any{"name": "Algo", "quantity": -1}),
		createOp("op-bad-00008", "itembad00000008", map[string]any{"name": strings.Repeat("a", 101)}),
		createOp("op-bad-00009", itemB, map[string]any{"name": "Robar id"}),
		updateOp("op-bad-00010", itemBreadA, 1, map[string]any{"color": "red"}),
		map[string]any{"type": "delete", "id": itemBreadA},
		updateOp("op-bad-00011", itemBreadA, 1, map[string]any{}),
		createOp("op-bad-00012", "itembad00000012", map[string]any{"name": "Algo", "note": strings.Repeat("n", 301)}),
		createOp("op-bad-00013", "itembad00000013", map[string]any{"name": "Algo", "unit": strings.Repeat("u", 21)}),
		updateOp("op-bad-00014", itemBreadA, 1, map[string]any{"checked": "yes"}),
	)
	reasons := map[int]string{
		0:  "El nombre es obligatorio.",
		1:  "Este producto ya no existe.",
		3:  "El identificador del producto no es válido.",
		4:  "Tipo de operación desconocido.",
		5:  "El campo «added_by» no se puede modificar.",
		6:  "Categoría no válida.",
		7:  "La cantidad debe estar entre 0 y 99999.",
		8:  "El nombre no puede tener más de 100 caracteres.",
		9:  "El identificador del producto no es válido.",
		10: "Campo desconocido: «color».",
		11: "La operación no tiene un identificador válido.",
		12: "La operación no indica ningún cambio.",
		13: "La nota no puede tener más de 300 caracteres.",
		14: "La unidad no puede tener más de 20 caracteres.",
		15: "El campo «checked» no es válido.",
	}
	for i, r := range res {
		if i == 2 {
			wantStatus(t, "valid op", r, "applied")
			continue
		}
		wantStatus(t, reasons[i], r, "rejected")
		if r.Reason != reasons[i] {
			t.Fatalf("op %d reason = %q, want %q", i, r.Reason, reasons[i])
		}
	}
	if a.item("itemgood0000001") == nil {
		t.Fatal("valid op not applied")
	}
	if b := a.item(itemB); b.GetString("name") != "Cosa de B" || b.GetString("household") != coretest.HouseB {
		t.Fatal("house B item changed")
	}
	if bread := a.item(itemBreadA); bread.GetString("added_by") != coretest.Alice || bread.GetInt("rev") != 1 {
		t.Fatalf("bread changed: %v", bread.FieldsData())
	}
	if n := a.count("shopping_items", dbx.HashExp{"household": coretest.HouseA}); n != 4 {
		t.Fatalf("items in A = %d, want 4", n)
	}

	// Whole-request errors.
	ops := make([]map[string]any, 101)
	for i := range ops {
		ops[i] = deleteOp("op-many-"+strings.Repeat("x", 5), itemBreadA)
	}
	if status, body := a.do(http.MethodPost, routeURL(coretest.HouseA, "/sync"), coretest.Alice, map[string]any{"ops": ops}); status != 400 || !strings.Contains(body, "como máximo 100") {
		t.Fatalf("too many ops: %d %s", status, body)
	}
	if status, _ := a.do(http.MethodPost, routeURL(coretest.HouseA, "/sync"), coretest.Alice, map[string]any{"ops": "nope"}); status != 400 {
		t.Fatalf("bad body: %d", status)
	}
}
