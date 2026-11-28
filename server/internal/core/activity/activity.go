// Package activity records the household activity feed (ARCHITECTURE §5).
// Module services call Record; the core records its own events (members
// added/removed, modules enabled/disabled) with an empty module id.
package activity

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pocketbase/pocketbase/core"
)

// MaxSummary is the maximum summary length in runes; longer ones are cut.
const MaxSummary = 200

var (
	actionPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)
	modulePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
)

// Ref points to what the event is about (e.g. {"board_notes", id}). Both
// fields are optional.
type Ref struct {
	Collection string
	ID         string
}

// Record saves an event in household's feed. actor is the user id ("" for
// system events), module the module id ("" for core events) and action a
// snake_case verb (e.g. "note_created"). summary is shown to every member of
// the household: write only data they can already see, never tokens, codes
// or emails. Pass the transaction app when called inside one.
func Record(app core.App, household, actor, module, action string, ref Ref, summary string) error {
	if household == "" {
		return fmt.Errorf("activity: household is required")
	}
	if !actionPattern.MatchString(action) {
		return fmt.Errorf("activity: invalid action %q", action)
	}
	if module != "" && !modulePattern.MatchString(module) {
		return fmt.Errorf("activity: invalid module id %q", module)
	}
	summary = strings.TrimSpace(summary)
	if strings.IndexFunc(summary, unicode.IsControl) >= 0 {
		return fmt.Errorf("activity: summary contains control characters")
	}
	if utf8.RuneCountInString(summary) > MaxSummary {
		summary = string([]rune(summary)[:MaxSummary])
	}
	c, err := app.FindCachedCollectionByNameOrId("activity")
	if err != nil {
		return err
	}
	r := core.NewRecord(c)
	r.Load(map[string]any{
		"household":      household,
		"actor":          actor,
		"module_id":      module,
		"action":         action,
		"ref_collection": ref.Collection,
		"ref_id":         ref.ID,
		"summary":        summary,
	})
	return app.Save(r)
}
