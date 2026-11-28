package modules

import (
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

type fake struct {
	id   string
	deps []string
}

func (f fake) ID() string                { return f.id }
func (f fake) Dependencies() []string    { return f.deps }
func (f fake) Register(_ core.App) error { return nil }

func ids(mods []Module) string {
	out := make([]string, len(mods))
	for i, m := range mods {
		out[i] = m.ID()
	}
	return strings.Join(out, ",")
}

func TestValidateOrdersDependenciesFirst(t *testing.T) {
	got, err := Validate([]Module{fake{"meals", []string{"shopping"}}, fake{"shopping", nil}, fake{"chores", nil}})
	if err != nil {
		t.Fatal(err)
	}
	if ids(got) != "shopping,meals,chores" {
		t.Fatalf("order = %s", ids(got))
	}
}

func TestValidateErrors(t *testing.T) {
	cases := map[string][]Module{
		"invalid id":   {fake{"Bad_ID", nil}},
		"duplicate id": {fake{"shopping", nil}, fake{"shopping", nil}},
		"unregistered": {fake{"meals", []string{"shopping"}}},
		"cycle":        {fake{"a1", []string{"b1"}}, fake{"b1", []string{"a1"}}},
	}
	for name, mods := range cases {
		if _, err := Validate(mods); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestValidateEmpty(t *testing.T) {
	got, err := Validate(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
