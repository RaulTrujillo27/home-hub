// Package assistant is the household assistant module (#157, phase 1 #163):
// a member writes one sentence ("compra leche, el martes dentista a las 17 y
// que Luis saque la basura los jueves") and a local language model, served
// by llama.cpp on the internal network, turns it into proposals for the
// shopping list, the calendar and the chores. Nothing is saved until the
// person confirms.
//
// The model only extracts expressions ("martes", "17:00", "Luis") in a
// closed JSON schema; Go validates them strictly, resolves dates in the
// household's timezone and people among its members (proposal.go), and
// confirm creates through the public Services of the target modules, which
// are optional dependencies (#161): the assistant only offers the ones
// enabled in the household.
//
// The module has no collections: the text, the model answer and the
// proposals live only in memory and are never logged (CA-10). The API
// contract is in docs/modules/assistant.md.
package assistant

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/modules/calendar"
	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
	"github.com/raultrujillo27/home-hub/server/internal/modules/shopping"
)

// ID is the module id.
const ID = "assistant"

// Limits (#157).
const (
	// MaxText is the longest sentence, in characters.
	MaxText = 500
	// MaxItems is the most cards of one proposal or confirmation.
	MaxItems = 20
	// MaxQuantity is the largest quantity the model may propose.
	MaxQuantity = 1000
	// MaxTokens is the most tokens the model may generate.
	MaxTokens = 512
	// MaxResponseBytes bounds the engine answer read by the hub.
	MaxResponseBytes = 64 << 10
)

// Module plugs the assistant into cmd/hub/main.go. Options nil reads the
// configuration from the environment (HUB_ASSISTANT_URL,
// HUB_ASSISTANT_TIMEOUT); tests pass their own.
type Module struct {
	Options *Options
}

// ID implements modules.Module.
func (Module) ID() string { return ID }

// Dependencies implements modules.Module: none is required.
func (Module) Dependencies() []string { return nil }

// OptionalDependencies implements modules.OptionalDependent: the assistant
// proposes only for the target modules enabled in each household.
func (Module) OptionalDependencies() []string {
	return []string{shopping.ID, calendar.ID, chores.ID}
}

// Register implements modules.Module. An invalid configuration stops the
// server at startup.
func (m Module) Register(app core.App) error {
	opts, err := m.options()
	if err != nil {
		return err
	}
	svc, err := NewService(opts)
	if err != nil {
		return err
	}
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		bindRoutes(se, svc)
		return se.Next()
	})
	return nil
}

func (m Module) options() (Options, error) {
	if m.Options != nil {
		return *m.Options, nil
	}
	return OptionsFromEnv(osGetenv)
}
