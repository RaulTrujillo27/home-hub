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

	"github.com/raultrujillo27/home-hub/server/internal/modules"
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

// TestModuleImports: no module imports another one it does not declare as a
// dependency (CLAUDE.md rule 4) nor the push transport (E8).
func TestModuleImports(t *testing.T) {
	deps := map[string][]string{}
	for _, m := range []modules.Module{board.Module{}, calendar.Module{}, chores.Module{}, expenses.Module{}, meals.Module{}, shopping.Module{}} {
		deps[m.ID()] = m.Dependencies()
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
					if other != id && !slices.Contains(deps[id], other) {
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
