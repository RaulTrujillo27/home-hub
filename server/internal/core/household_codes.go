package core

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// Household creation codes (ARCHITECTURE §3.4, path B). Only the sha256 of a
// code is stored; the plain value is returned once, when it is created.

const (
	defaultCodeDays = 14
	maxCodeDays     = 90
	maxCodeLen      = 128
)

// HouseholdCodeInfo is what the admin sees of a code: never its hash.
type HouseholdCodeInfo struct {
	ID        string `json:"id"`
	Created   string `json:"created"`
	CreatedBy string `json:"created_by"`
	ExpiresAt string `json:"expires_at"`
	Status    string `json:"status"` // active | used | revoked | expired
	UsedBy    string `json:"used_by"`
	UsedAt    string `json:"used_at"`
	Household string `json:"household"`
}

// JoinInput is the body of POST /api/hub/join.
type JoinInput struct {
	Code      string         `json:"code"`
	Email     string         `json:"email"`
	Name      string         `json:"name"`
	Household HouseholdInput `json:"household"`
}

// errInvalidCode is the single answer for an unknown, used, revoked or
// expired code: it never says why.
func errInvalidCode() error { return apis.NewBadRequestError("Código no válido", nil) }

func requireAdmin(actor *core.Record) error {
	if !IsPlatformAdmin(actor) {
		return apis.NewForbiddenError("Solo el admin de plataforma puede gestionar los códigos de creación", nil)
	}
	return nil
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// CreateHouseholdCode generates a single-use code valid for expiresInDays
// (default 14, at most 90) and returns its plain value and its record.
func CreateHouseholdCode(app core.App, actor *core.Record, expiresInDays *int) (string, *core.Record, error) {
	if err := requireAdmin(actor); err != nil {
		return "", nil, err
	}
	days := defaultCodeDays
	if expiresInDays != nil {
		days = *expiresInDays
	}
	if days < 1 || days > maxCodeDays {
		return "", nil, apis.NewBadRequestError("La caducidad debe estar entre 1 y 90 días", nil)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	code := base64.RawURLEncoding.EncodeToString(buf)
	c, err := app.FindCachedCollectionByNameOrId("household_codes")
	if err != nil {
		return "", nil, err
	}
	r := core.NewRecord(c)
	r.Load(map[string]any{
		"code_hash":  hashCode(code),
		"created_by": actor.Id,
		"expires_at": time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour),
	})
	if err := app.Save(r); err != nil {
		return "", nil, err
	}
	return code, r, nil
}

// ListHouseholdCodes returns every code, newest first.
func ListHouseholdCodes(app core.App, actor *core.Record) ([]HouseholdCodeInfo, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	records, err := app.FindRecordsByFilter("household_codes", "", "-created", 0, 0)
	if err != nil {
		return nil, err
	}
	out := make([]HouseholdCodeInfo, 0, len(records))
	for _, r := range records {
		out = append(out, HouseholdCodeInfo{
			ID:        r.Id,
			Created:   r.GetString("created"),
			CreatedBy: r.GetString("created_by"),
			ExpiresAt: r.GetString("expires_at"),
			Status:    codeStatus(r),
			UsedBy:    r.GetString("used_by"),
			UsedAt:    r.GetString("used_at"),
			Household: r.GetString("household"),
		})
	}
	return out, nil
}

// RevokeHouseholdCode marks a code as revoked. Revoking twice is a no-op.
func RevokeHouseholdCode(app core.App, actor *core.Record, id string) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	r, err := app.FindRecordById("household_codes", id)
	if errors.Is(err, sql.ErrNoRows) {
		return apis.NewNotFoundError("El código no existe", nil)
	}
	if err != nil || r.GetBool("revoked") {
		return err
	}
	r.Set("revoked", true)
	return app.Save(r)
}

func codeStatus(r *core.Record) string {
	switch {
	case !r.GetDateTime("used_at").IsZero():
		return "used"
	case r.GetBool("revoked"):
		return "revoked"
	case !r.GetDateTime("expires_at").Time().After(time.Now()):
		return "expired"
	default:
		return "active"
	}
}

// Join redeems a household creation code: in one transaction it finds or
// creates the account (an existing one is not modified), creates the household
// with that account as owner, marks the code as used and records the
// "household_created" activity event. It returns nothing
// about the account, so callers cannot tell whether the email already existed.
func Join(app core.App, in JoinInput) error {
	email, name, err := validateAccount(in.Email, in.Name)
	if err != nil {
		return err
	}
	house, err := in.Household.validate()
	if err != nil {
		return err
	}
	code := strings.TrimRight(strings.TrimSpace(in.Code), "=")
	if code == "" || len(code) > maxCodeLen {
		return errInvalidCode()
	}
	hash := hashCode(code)
	return app.RunInTransaction(func(tx core.App) error {
		c, err := tx.FindFirstRecordByData("household_codes", "code_hash", hash)
		if errors.Is(err, sql.ErrNoRows) {
			return errInvalidCode()
		}
		if err != nil {
			return err
		}
		if codeStatus(c) != "active" {
			return errInvalidCode()
		}
		u, _, err := findOrCreateUser(tx, email, name)
		if err != nil {
			return err
		}
		h, err := saveHousehold(tx, house, u.Id)
		if err != nil {
			return err
		}
		mc, err := tx.FindCachedCollectionByNameOrId("memberships")
		if err != nil {
			return err
		}
		m := core.NewRecord(mc)
		m.Load(map[string]any{"user": u.Id, "household": h.Id, "role": "owner"})
		if err := tx.Save(m); err != nil {
			return err
		}
		if err := claimCode(tx, c.Id, u.Id, h.Id); err != nil {
			return err
		}
		return activity.Record(tx, h.Id, u.Id, "", "household_created",
			activity.Ref{Collection: "households", ID: h.Id}, "Ha creado la casa")
	})
}

// claimCode marks the code as used only if it is still unused, not revoked
// and not expired. The condition is part of the UPDATE itself, so of two
// concurrent redemptions exactly one changes the row; the other rolls back.
func claimCode(tx core.App, codeID, userID, householdID string) error {
	now := types.NowDateTime().String()
	res, err := tx.DB().NewQuery(`UPDATE {{household_codes}}
		SET [[used_by]] = {:user}, [[used_at]] = {:now}, [[household]] = {:household}, [[updated]] = {:now}
		WHERE [[id]] = {:id} AND [[used_at]] = '' AND NOT [[revoked]] AND [[expires_at]] > {:now}`).
		Bind(dbx.Params{"user": userID, "household": householdID, "now": now, "id": codeID}).
		Execute()
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errInvalidCode()
	}
	return nil
}
