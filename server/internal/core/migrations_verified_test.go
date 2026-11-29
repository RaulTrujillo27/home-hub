package core

import (
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

// TestMarkUsersVerified covers #38 for accounts created before the fix: the
// migration marks them verified without touching their tokenKey (it would
// close their sessions, the very thing #38 avoids).
func TestMarkUsersVerified(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir(), EncryptionEnv: "pb_test_env"})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.ResetBootstrapState(); err != nil {
			t.Error(err)
		}
	})
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	u, err := NewUser(app, "antigua@example.test", "Antigua")
	if err != nil {
		t.Fatal(err)
	}
	u.Set("platform_role", "user")
	u.SetVerified(false)
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	tokenKey := u.TokenKey()

	if err := markUsersVerifiedUp(app); err != nil {
		t.Fatal(err)
	}
	got, err := app.FindRecordById("users", u.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Verified() {
		t.Error("existing account not marked verified")
	}
	if got.TokenKey() != tokenKey {
		t.Error("tokenKey changed: existing sessions would be closed")
	}
}
