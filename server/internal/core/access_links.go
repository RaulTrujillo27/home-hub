package core

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
	"github.com/spf13/cobra"
)

// AccessLinkTTL is how long an emergency access link stays valid.
const AccessLinkTTL = 24 * time.Hour

// invalidAccessLink is the single answer for any unusable link (unknown, used
// or expired), so the response never tells which one it was.
const invalidAccessLink = "Enlace no válido o caducado"

// CreateAccessLink issues a one-use emergency access link for userID
// (ARCHITECTURE §3.5) and returns it as <AppLink>/access#<token> with its expiry. The token goes in
// the fragment, which browsers never send, so it cannot reach request logs
// (URL or Referer). Only its sha256 is stored; the plain value exists only in
// the result.
// Issuing a link deletes the user's previous unused links. A missing user
// returns an error wrapping sql.ErrNoRows.
func CreateAccessLink(app core.App, userID, createdBy string) (string, time.Time, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	var expires time.Time
	token := base64.RawURLEncoding.EncodeToString(raw)
	err := app.RunInTransaction(func(tx core.App) error {
		user, err := tx.FindRecordById("users", userID)
		if err != nil {
			return err
		}
		stale, err := tx.FindRecordsByFilter("access_links", "user = {:u} && used_at = ''", "", 0, 0, dbx.Params{"u": user.Id})
		if err != nil {
			return err
		}
		for _, l := range stale {
			if err := tx.Delete(l); err != nil {
				return err
			}
		}
		links, err := tx.FindCachedCollectionByNameOrId("access_links")
		if err != nil {
			return err
		}
		l := core.NewRecord(links)
		l.Set("user", user.Id)
		l.Set("created_by", createdBy)
		l.Set("token_hash", hashToken(token))
		l.Set("expires_at", time.Now().UTC().Add(AccessLinkTTL).Truncate(time.Millisecond)) // stored precision
		if err := tx.Save(l); err != nil {
			return err
		}
		expires = l.GetDateTime("expires_at").Time()
		return nil
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return AppLink(app) + "/access#" + token, expires, nil
}

// RedeemAccessLink consumes the link token and returns its user. The link is
// marked used with a conditional UPDATE inside the transaction, so of several
// concurrent redemptions exactly one wins; the rest get the generic 400.
func RedeemAccessLink(app core.App, token string) (*core.Record, error) {
	if token == "" {
		return nil, apis.NewBadRequestError(invalidAccessLink, nil)
	}
	var user *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		now := types.NowDateTime().String()
		hash := hashToken(token)
		res, err := tx.DB().NewQuery(
			"UPDATE access_links SET used_at = {:now}, updated = {:now}" +
				" WHERE token_hash = {:hash} AND used_at = '' AND expires_at > {:now}",
		).Bind(dbx.Params{"now": now, "hash": hash}).Execute()
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return apis.NewBadRequestError(invalidAccessLink, nil)
		}
		link, err := tx.FindFirstRecordByData("access_links", "token_hash", hash)
		if err != nil {
			return err
		}
		user, err = tx.FindRecordById("users", link.GetString("user"))
		return err
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// PrintAccessLink creates an access link for the account with this email and
// writes it to w only: it never goes through the app logger nor email, so it
// works with SMTP down. The link is recorded as created by the user itself.
func PrintAccessLink(app core.App, w io.Writer, email string) error {
	user, err := app.FindAuthRecordByEmail("users", NormalizeEmail(email))
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("No existe ninguna cuenta con ese email")
	}
	if err != nil {
		return err
	}
	link, _, err := CreateAccessLink(app, user.Id, user.Id)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, link)
	return err
}

// NewAccessLinkCommand returns the `access-link <email>` console command, for
// an operator (e.g. the admin without email) to get a link from the server.
// Register it once from cmd/hub/main.go.
func NewAccessLinkCommand(app core.App) *cobra.Command {
	return &cobra.Command{
		Use:          "access-link <email>",
		Short:        "Imprime en la consola un enlace de acceso de emergencia (24 h, un solo uso)",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errors.New("Indica el email de la cuenta: access-link <email>")
			}
			return PrintAccessLink(app, cmd.OutOrStdout(), args[0])
		},
	}
}
