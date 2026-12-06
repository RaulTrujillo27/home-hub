package modules_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
	"github.com/raultrujillo27/home-hub/server/internal/modules/board"
	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
	"github.com/raultrujillo27/home-hub/server/internal/modules/expenses"
	"github.com/raultrujillo27/home-hub/server/internal/modules/meals"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

const modulePrefix = "github.com/raultrujillo27/home-hub/server/internal/modules/"

// forbiddenImports: modules reach push only through internal/core/notify.
var forbiddenImports = []string{"github.com/SherClockHolmes/webpush-go"}

// declaredDeps is what module m may import: its required and its optional
// dependencies (#161).
func declaredDeps(m modules.Module) []string {
	return append(slices.Clone(m.Dependencies()), modules.OptionalDependencies(m)...)
}

// mayImport tells whether module id may import module other.
func mayImport(deps map[string][]string, id, other string) bool {
	return other == id || slices.Contains(deps[id], other)
}

type importer struct {
	id       string
	deps     []string
	optional []string
}

func (m importer) ID() string                     { return m.id }
func (m importer) Dependencies() []string         { return m.deps }
func (m importer) OptionalDependencies() []string { return m.optional }
func (importer) Register(core.App) error          { return nil }

// Optional dependencies may be imported; anything undeclared may not.
func TestMayImport(t *testing.T) {
	deps := map[string][]string{"assistant": declaredDeps(importer{"assistant", []string{"board"}, []string{"shopping", "calendar"}})}
	for other, want := range map[string]bool{"assistant": true, "board": true, "shopping": true, "calendar": true, "chores": false, "expenses": false} {
		if got := mayImport(deps, "assistant", other); got != want {
			t.Errorf("assistant imports %s: %v, want %v", other, got, want)
		}
	}
	if mayImport(map[string][]string{"meals": declaredDeps(meals.Module{})}, "meals", "calendar") {
		t.Error("meals must not import calendar")
	}
}

// TestModuleImports: no module imports another one it does not declare as a
// dependency, required or optional (CLAUDE.md rule 4), nor the push
// transport (E8).
func TestModuleImports(t *testing.T) {
	deps := map[string][]string{}
	for _, m := range []modules.Module{assistant.Module{}, board.Module{}, calendar.Module{}, chores.Module{}, expenses.Module{}, meals.Module{}, shopping.Module{}} {
		deps[m.ID()] = declaredDeps(m)
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id := e.Name()
		if _, ok := deps[id]; !ok {
			t.Fatalf("module directory %q is not in this test's list", id)
		}
		files, err := filepath.Glob(filepath.Join(id, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range parsed.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				for _, bad := range forbiddenImports {
					if path == bad || strings.HasPrefix(path, bad+"/") {
						t.Errorf("%s imports %s", f, path)
					}
				}
				if other, ok := strings.CutPrefix(path, modulePrefix); ok {
					other, _, _ = strings.Cut(other, "/")
					if !mayImport(deps, id, other) {
						t.Errorf("%s imports module %q without declaring it as a dependency", f, other)
					}
				}
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no module files checked")
	}
}
