package modules

import (
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

// optFake is a module with optional dependencies (#161).
type optFake struct {
	id       string
	deps     []string
	optional []string
}

func (f optFake) ID() string                     { return f.id }
func (f optFake) Dependencies() []string         { return f.deps }
func (f optFake) OptionalDependencies() []string { return f.optional }
func (f optFake) Register(_ core.App) error      { return nil }

func TestOptionalDependenciesOf(t *testing.T) {
	if got := OptionalDependencies(fake{"shopping", nil}); len(got) != 0 {
		t.Fatalf("module without optional deps = %v", got)
	}
	got := OptionalDependencies(optFake{"assistant", nil, []string{"shopping", "chores"}})
	if strings.Join(got, ",") != "shopping,chores" {
		t.Fatalf("optional = %v", got)
	}
}

// Optional dependencies are registered first too (so their services exist).
func TestValidateOrdersOptionalDependenciesFirst(t *testing.T) {
	got, err := Validate([]Module{optFake{"assistant", nil, []string{"shopping", "chores"}}, fake{"shopping", nil}, fake{"chores", nil}})
	if err != nil {
		t.Fatal(err)
	}
	if ids(got) != "shopping,chores,assistant" {
		t.Fatalf("order = %s", ids(got))
	}
}

func TestValidateOptionalErrors(t *testing.T) {
	cases := map[string]struct {
		mods []Module
		want []string
	}{
		"unregistered optional": {[]Module{optFake{"assistant", nil, []string{"shopping"}}}, []string{`"assistant"`, `"shopping"`, "unregistered"}},
		"optional cycle":        {[]Module{optFake{"a1", nil, []string{"b1"}}, optFake{"b1", nil, []string{"a1"}}}, []string{"cycle", "a1", "b1"}},
		"mixed cycle":           {[]Module{optFake{"a1", []string{"b1"}, nil}, optFake{"b1", nil, []string{"a1"}}}, []string{"cycle", "a1", "b1"}},
		"self optional":         {[]Module{optFake{"a1", nil, []string{"a1"}}}, []string{"cycle", "a1"}},
		"required and optional": {[]Module{optFake{"a1", []string{"b1"}, []string{"b1"}}, fake{"b1", nil}}, []string{`"a1"`, `"b1"`, "optional"}},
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
	if err := RegisterAll(nil, []Module{optFake{"assistant", nil, []string{"shopping"}}}); err == nil {
		t.Fatal("RegisterAll must fail before touching the app")
	}
}
