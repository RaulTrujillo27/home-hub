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

// The startup error must name the modules involved.
func TestValidateErrorMessages(t *testing.T) {
	cases := map[string]struct {
		mods []Module
		want []string
	}{
		"unregistered": {[]Module{fake{"meals", []string{"shopping"}}}, []string{`"meals"`, `"shopping"`, "unregistered"}},
		"cycle":        {[]Module{fake{"a1", []string{"b1"}}, fake{"b1", []string{"c1"}}, fake{"c1", []string{"a1"}}}, []string{"cycle", "a1", "b1", "c1"}},
		"self cycle":   {[]Module{fake{"a1", []string{"a1"}}}, []string{"cycle", "a1"}},
	}
	for name, c := range cases {
		_, err := Validate(c.mods)
		if err == nil {
			t.Errorf("%s: expected error", name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %q should mention %q", name, err, w)
			}
		}
	}
}

func TestRegisterAllFailsOnInvalidSet(t *testing.T) {
	if err := RegisterAll(nil, []Module{fake{"meals", []string{"shopping"}}}); err == nil {
		t.Fatal("RegisterAll must fail before touching the app")
	}
}

func TestValidateEmpty(t *testing.T) {
	got, err := Validate(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
