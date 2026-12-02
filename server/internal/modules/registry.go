// Package modules defines the pluggable module contract (docs/PRODUCT.md §6)
// and validates the set of registered modules at startup.
package modules

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/pocketbase/pocketbase/core"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
)

// Module is implemented by every package under internal/modules/<id>.
type Module interface {
	ID() string
	Dependencies() []string
	// Register binds hooks and, from OnServe, routes via Routes(se, id)
	// (/api/m/<id>/households/{householdId}/...). Migrations are registered
	// in the package init(), like the core ones.
	Register(app core.App) error
}

// OptionalDependent is implemented by modules with optional dependencies
// (#161): modules whose public Service they may use only in the households
// where those modules are enabled (hubcore.ModuleEnabled). Unlike
// Dependencies, enabling the module does not enable them and they can be
// disabled while it is enabled; the called Service answers 403 then.
type OptionalDependent interface {
	OptionalDependencies() []string
}

// OptionalDependencies returns the optional dependencies of m (nil if it
// declares none).
func OptionalDependencies(m Module) []string {
	if o, ok := m.(OptionalDependent); ok {
		return o.OptionalDependencies()
	}
	return nil
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// Validate checks ids, duplicates, missing dependencies and cycles (required
// and optional ones alike; a module may not declare the same one as both),
// and returns the modules in dependency order (dependencies first, optional
// ones included).
func Validate(mods []Module) ([]Module, error) {
	byID := make(map[string]Module, len(mods))
	for _, m := range mods {
		id := m.ID()
		if !idPattern.MatchString(id) {
			return nil, fmt.Errorf("modules: invalid id %q", id)
		}
		if _, dup := byID[id]; dup {
			return nil, fmt.Errorf("modules: duplicate id %q", id)
		}
		byID[id] = m
	}
	for _, m := range mods {
		for _, dep := range OptionalDependencies(m) {
			if slices.Contains(m.Dependencies(), dep) {
				return nil, fmt.Errorf("modules: %q declares %q as both required and optional dependency", m.ID(), dep)
			}
		}
	}

	const (
		unvisited = iota
		visiting
		done
	)
	state := make(map[string]int, len(mods))
	ordered := make([]Module, 0, len(mods))

	var visit func(id string, path []string) error
	visit = func(id string, path []string) error {
		switch state[id] {
		case done:
			return nil
		case visiting:
			return fmt.Errorf("modules: dependency cycle %v", append(path, id))
		}
		state[id] = visiting
		m := byID[id]
		for _, dep := range append(slices.Clone(m.Dependencies()), OptionalDependencies(m)...) {
			if _, ok := byID[dep]; !ok {
				return fmt.Errorf("modules: %q depends on unregistered module %q", id, dep)
			}
			if err := visit(dep, append(path, id)); err != nil {
				return err
			}
		}
		state[id] = done
		ordered = append(ordered, byID[id])
		return nil
	}

	for _, m := range mods {
		if err := visit(m.ID(), nil); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

// RegisterAll validates the modules and registers them in dependency order.
func RegisterAll(app core.App, mods []Module) error {
	ordered, err := Validate(mods)
	if err != nil {
		return err
	}
	// The core lists and toggles only the modules of this binary.
	catalog := make([]hubcore.ModuleInfo, len(ordered))
	for i, m := range ordered {
		catalog[i] = m
	}
	hubcore.SetModuleCatalog(app, catalog)
	for _, m := range ordered {
		if err := m.Register(app); err != nil {
			return fmt.Errorf("modules: register %q: %w", m.ID(), err)
		}
	}
	return nil
}
