package core

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// installerHint replaces PocketBase's installer link, which carries a 30-min
// superuser token and would stay in stdout/docker logs (#71).
const installerHint = "No hay ningún superusuario. Créalo por consola: hub superuser upsert EMAIL CONTRASEÑA (ver deploy/README.md)."

// registerInstallerGuard disables PocketBase's installer on serve: no link
// with a token is printed and no installer superuser is created. Tokens an
// older run may already have printed are invalidated.
func registerInstallerGuard(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.InstallerFunc = nil
		if err := invalidateInstallerSuperuser(se.App); err != nil {
			return err
		}
		n, err := se.App.CountRecords(core.CollectionNameSuperusers,
			dbx.Not(dbx.HashExp{"email": core.DefaultInstallerEmail}))
		if err != nil {
			return err
		}
		if n == 0 {
			fmt.Println(installerHint)
		}
		return se.Next()
	})
}

// invalidateInstallerSuperuser rotates the token key of PocketBase's
// installer superuser, if any, so a link printed before can no longer be
// used. It is not deleted: PocketBase refuses to delete the only superuser,
// and it removes it by itself once a real superuser is created.
func invalidateInstallerSuperuser(app core.App) error {
	rec, err := app.FindAuthRecordByEmail(core.CollectionNameSuperusers, core.DefaultInstallerEmail)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("installer superuser: %w", err)
	}
	rec.RefreshTokenKey()
	if err := app.Save(rec); err != nil {
		return fmt.Errorf("invalidate installer superuser: %w", err)
	}
	return nil
}
