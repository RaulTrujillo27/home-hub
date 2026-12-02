package core

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/core/activity"
)

// Modules per household (ARCHITECTURE §5). The catalog is the set of modules
// registered in this binary (modules.RegisterAll); household_modules stores
// which of them each household has enabled. Rows for modules that are no
// longer in the binary are ignored.

const (
	msgNoAccess          = "No tienes acceso a esta casa"
	msgModuleNotFound    = "Ese módulo no existe"
	msgModuleNotEnabled  = "Este módulo no está activado en esta casa"
	moduleCatalogKey     = "hub.moduleCatalog"
	moduleEventsRefModel = "modules"
)

// ModuleInfo is what the core needs to know about a registered module.
type ModuleInfo interface {
	ID() string
	Dependencies() []string
}

// HouseholdModule is the state of a registered module in a household.
type HouseholdModule struct {
	ID           string   `json:"id"`
	Dependencies []string `json:"dependencies"`
	Enabled      bool     `json:"enabled"`
	Settings     any      `json:"settings"`
}

// SetModuleCatalog stores the modules registered in this binary, already
// validated and in dependency order. Called by modules.RegisterAll.
func SetModuleCatalog(app core.App, mods []ModuleInfo) {
	app.Store().Set(moduleCatalogKey, slices.Clone(mods))
}

func moduleCatalog(app core.App) []ModuleInfo {
	mods, ok := app.Store().Get(moduleCatalogKey).([]ModuleInfo)
	if !ok {
		return nil
	}
	return mods
}

// AuthorizeRead checks that actor may read householdID's data: members, and
// platform admins for management screens (404 if the household does not
// exist). Everyone else gets the same 403 whether it exists or not.
func AuthorizeRead(app core.App, actor *core.Record, householdID string) error {
	if IsPlatformAdmin(actor) {
		_, err := AuthorizeManage(app, actor, householdID)
		return err
	}
	_, err := findMembership(app, householdID, actor.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return apis.NewForbiddenError(msgNoAccess, nil)
	}
	return err
}

// AuthorizeModule guards the /api/m/<moduleID>/households/{householdId}
// routes: a signed-in user (401), member of the household (403, the same
// whether it exists or not; platform admins included) with the module
// enabled there (403).
func AuthorizeModule(app core.App, auth *core.Record, householdID, moduleID string) error {
	if auth == nil || auth.Collection().Name != "users" {
		return apis.NewUnauthorizedError("Inicia sesión para continuar.", nil)
	}
	if _, err := findMembership(app, householdID, auth.Id); errors.Is(err, sql.ErrNoRows) {
		return apis.NewForbiddenError(msgNoAccess, nil)
	} else if err != nil {
		return err
	}
	_, err := app.FindFirstRecordByFilter("household_modules", "household = {:h} && module_id = {:m} && enabled = true",
		dbx.Params{"h": householdID, "m": moduleID})
	if errors.Is(err, sql.ErrNoRows) {
		return apis.NewForbiddenError(msgModuleNotEnabled, nil)
	}
	return err
}

// ModuleEnabled tells whether moduleID is registered in this binary and
// enabled in householdID (false for unknown households or modules). It does
// not authorize anyone: modules use it to decide what to offer, e.g. for
// their optional dependencies (#161); the Service they then call checks the
// actor again.
func ModuleEnabled(app core.App, householdID, moduleID string) (bool, error) {
	if householdID == "" || !slices.ContainsFunc(moduleCatalog(app), func(m ModuleInfo) bool { return m.ID() == moduleID }) {
		return false, nil
	}
	n, err := app.CountRecords("household_modules", dbx.HashExp{"household": householdID, "module_id": moduleID, "enabled": true})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ListHouseholdModules returns every registered module with its state in the
// household (dependency order). The caller authorizes.
func ListHouseholdModules(app core.App, householdID string) ([]HouseholdModule, error) {
	rows, err := householdModuleRows(app, householdID)
	if err != nil {
		return nil, err
	}
	catalog := moduleCatalog(app)
	out := make([]HouseholdModule, 0, len(catalog))
	for _, m := range catalog {
		hm := HouseholdModule{ID: m.ID(), Dependencies: slices.Clone(m.Dependencies())}
		if hm.Dependencies == nil {
			hm.Dependencies = []string{}
		}
		if r := rows[m.ID()]; r != nil {
			hm.Enabled, hm.Settings = r.GetBool("enabled"), r.Get("settings")
		}
		out = append(out, hm)
	}
	return out, nil
}

// SetHouseholdModule enables or disables moduleID in household, in a single
// transaction and idempotently (decisions D1/D2 in #4):
//   - enabling also enables its inactive dependencies (transitively);
//   - disabling is refused while an enabled module depends on it.
//
// The caller authorizes (owner or platform admin). Each change is recorded in
// the activity feed as a core event.
func SetHouseholdModule(app core.App, household, actor *core.Record, moduleID string, enabled bool) error {
	catalog := moduleCatalog(app)
	byID := make(map[string]ModuleInfo, len(catalog))
	for _, m := range catalog {
		byID[m.ID()] = m
	}
	if _, ok := byID[moduleID]; !ok {
		return apis.NewNotFoundError(msgModuleNotFound, nil)
	}
	return app.RunInTransaction(func(tx core.App) error {
		rows, err := householdModuleRows(tx, household.Id)
		if err != nil {
			return err
		}
		active := func(id string) bool { return rows[id] != nil && rows[id].GetBool("enabled") }
		if enabled {
			for _, id := range withDependencies(byID, moduleID) {
				if active(id) {
					continue
				}
				if err := saveModuleState(tx, household.Id, rows[id], id, true); err != nil {
					return err
				}
				if err := activity.Record(tx, household.Id, actor.Id, "", "module_enabled",
					activity.Ref{Collection: moduleEventsRefModel, ID: id}, fmt.Sprintf("Ha activado el módulo «%s»", id)); err != nil {
					return err
				}
			}
			return nil
		}
		if !active(moduleID) {
			return nil
		}
		var users []string
		for _, m := range catalog {
			if active(m.ID()) && slices.Contains(m.Dependencies(), moduleID) {
				users = append(users, m.ID())
			}
		}
		if len(users) > 0 {
			return apis.NewBadRequestError(fmt.Sprintf("No se puede desactivar «%s» porque lo usan estos módulos activos: %s. Desactívalos antes.",
				moduleID, strings.Join(users, ", ")), nil)
		}
		if err := saveModuleState(tx, household.Id, rows[moduleID], moduleID, false); err != nil {
			return err
		}
		return activity.Record(tx, household.Id, actor.Id, "", "module_disabled",
			activity.Ref{Collection: moduleEventsRefModel, ID: moduleID}, fmt.Sprintf("Ha desactivado el módulo «%s»", moduleID))
	})
}

// withDependencies returns id and its transitive dependencies, dependencies
// first. The catalog is acyclic (validated at startup).
func withDependencies(byID map[string]ModuleInfo, id string) []string {
	var out []string
	seen := map[string]bool{}
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, dep := range byID[id].Dependencies() {
			visit(dep)
		}
		out = append(out, id)
	}
	visit(id)
	return out
}

func householdModuleRows(app core.App, householdID string) (map[string]*core.Record, error) {
	records, err := app.FindAllRecords("household_modules", dbx.HashExp{"household": householdID})
	if err != nil {
		return nil, err
	}
	rows := make(map[string]*core.Record, len(records))
	for _, r := range records {
		rows[r.GetString("module_id")] = r
	}
	return rows, nil
}

// saveModuleState updates the existing row or creates it.
func saveModuleState(tx core.App, householdID string, row *core.Record, moduleID string, enabled bool) error {
	if row == nil {
		c, err := tx.FindCachedCollectionByNameOrId("household_modules")
		if err != nil {
			return err
		}
		row = core.NewRecord(c)
		row.Load(map[string]any{"household": householdID, "module_id": moduleID})
	}
	row.Set("enabled", enabled)
	return tx.Save(row)
}
