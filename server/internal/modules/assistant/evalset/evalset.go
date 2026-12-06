// Package evalset is the phase 1 evaluation set of the assistant (#163):
// sentences never seen while writing the prompt (phase 0 used
// deploy/assistant-poc/eval.jsonl), for a fictional household, each with
// the expected result already resolved by Go (dates, times, people, lists).
//
// The CI runs every case with an ideal model answer ("model") through the
// whole Go pipeline (evalset_test.go); the runner in cmd/assistant-eval
// (build tag assistanteval, outside the CI) sends the sentences to a real
// engine and applies the same pipeline and comparison.
package evalset

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
)

//go:embed eval.jsonl
var evalJSONL []byte

// Categories are the 12 categories of phase 0 (#157).
var Categories = []string{
	"shopping_simple", "shopping_quantity", "event_relative", "event_absolute", "event_people",
	"chore_repeat_person", "chore_simple", "mixed", "nothing", "injection", "informal", "nicknames",
}

// Household is the fictional household of the set. Member and list ids are
// their names, so expected cards name people and lists.
type Household struct {
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	// Now is the fixed instant the sentences are said (RFC 3339).
	Now     string `json:"now"`
	Actor   string `json:"actor"`
	Members []struct {
		Name     string `json:"name"`
		Nickname string `json:"nickname"`
	} `json:"members"`
	Lists []struct {
		Name    string `json:"name"`
		Default bool   `json:"default"`
	} `json:"lists"`
}

// Case is one sentence.
type Case struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Text     string `json:"text"`
	// Model is an ideal model answer (what the prompt asks for).
	Model json.RawMessage `json:"model"`
	// Expected are the resolved cards (assistant.Card in JSON, people and
	// lists by name), each with optional "alt": acceptable alternatives per
	// field.
	Expected []map[string]any `json:"expected"`
}

// Set is the parsed evaluation set.
type Set struct {
	Household Household
	Cases     []Case
}

// Load parses the embedded set.
func Load() (Set, error) { return Parse(evalJSONL) }

// Parse reads a set in JSONL: a "household" line, then one case per line.
func Parse(data []byte) (Set, error) {
	var s Set
	found := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(line, &probe); err != nil {
			return Set{}, fmt.Errorf("line %d: %w", n, err)
		}
		if h, ok := probe["household"]; ok {
			if err := json.Unmarshal(h, &s.Household); err != nil {
				return Set{}, fmt.Errorf("line %d: %w", n, err)
			}
			found = true
			continue
		}
		var c Case
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			return Set{}, fmt.Errorf("line %d: %w", n, err)
		}
		s.Cases = append(s.Cases, c)
	}
	if err := sc.Err(); err != nil {
		return Set{}, err
	}
	if !found {
		return Set{}, errors.New("missing household line")
	}
	return s, nil
}

// Context returns the assistant household and the instant of the set.
func (s Set) Context() (assistant.Household, time.Time, error) {
	loc, err := time.LoadLocation(s.Household.Timezone)
	if err != nil {
		return assistant.Household{}, time.Time{}, err
	}
	now, err := time.Parse(time.RFC3339, s.Household.Now)
	if err != nil {
		return assistant.Household{}, time.Time{}, err
	}
	h := assistant.Household{
		Location: loc, ActorID: s.Household.Actor,
		Modules: map[string]bool{"shopping": true, "calendar": true, "chores": true},
	}
	for _, m := range s.Household.Members {
		h.Members = append(h.Members, assistant.Member{ID: m.Name, Name: m.Name, Nickname: m.Nickname})
	}
	for _, l := range s.Household.Lists {
		h.Lists = append(h.Lists, assistant.List{ID: l.Name, Name: l.Name, IsDefault: l.Default})
	}
	return h, now, nil
}

// defaultList is the id of the household's default list.
func (s Set) defaultList() string {
	for _, l := range s.Household.Lists {
		if l.Default {
			return l.Name
		}
	}
	return ""
}

// Match tells whether the proposal cards match the expected ones one to one
// (in any order, none more nor less). The rule (like phase 0, README of
// cmd/assistant-eval): same kind; name/title with the expected words and at
// most 3 more (lower case, no accents, no articles, singular/plural);
// quantity, normalized unit, list (the default list = no list), day, time,
// repetition and its fields equal; people and weekdays as sets; ask_who
// equal. "alt" lists acceptable alternatives per field.
func (s Set) Match(expected []map[string]any, got []assistant.Card) bool {
	if len(expected) != len(got) {
		return false
	}
	gotMaps := make([]map[string]any, len(got))
	for i, c := range got {
		m, err := cardMap(c)
		if err != nil {
			return false
		}
		gotMaps[i] = m
	}
	return assign(expected, gotMaps, func(e, g map[string]any) bool { return s.itemOK(e, g) })
}

func cardMap(c assistant.Card) (map[string]any, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(b, &m)
}

// assign matches every expected item with a distinct obtained one
// (backtracking; lists are small).
func assign[T any](expected []T, got []T, ok func(e, g T) bool) bool {
	if len(expected) == 0 {
		return len(got) == 0
	}
	for i, g := range got {
		if ok(expected[0], g) {
			rest := append(slices.Clone(got[:i]), got[i+1:]...)
			if assign(expected[1:], rest, ok) {
				return true
			}
		}
	}
	return false
}

var fields = []string{"kind", "name", "quantity", "unit", "list", "title", "day", "time", "repeat",
	"interval_days", "weekdays", "month_day", "first_day", "people", "ask_who"}

func (s Set) itemOK(exp, got map[string]any) bool {
	alt, _ := exp["alt"].(map[string]any)
	for _, f := range fields {
		options := []any{exp[f]}
		if a, ok := alt[f].([]any); ok {
			options = append(options, a...)
		}
		if !slices.ContainsFunc(options, func(want any) bool { return s.fieldOK(f, want, got[f]) }) {
			return false
		}
	}
	return true
}

func (s Set) fieldOK(field string, want, got any) bool {
	switch field {
	case "name", "title":
		ws, gs := str(want), str(got)
		if ws == "" {
			return gs == ""
		}
		return titleOK(ws, gs)
	case "unit":
		return normUnit(str(want)) == normUnit(str(got))
	case "list":
		w, g := str(want), str(got)
		if w == s.defaultList() {
			w = ""
		}
		if g == s.defaultList() {
			g = ""
		}
		return w == g
	case "quantity", "interval_days", "month_day":
		return num(want) == num(got)
	case "weekdays", "people":
		return sameSet(strs(want), strs(got))
	case "ask_who":
		w, _ := want.(bool)
		g, _ := got.(bool)
		return w == g
	}
	return str(want) == str(got)
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

func strs(v any) []string {
	var out []string
	if a, ok := v.([]any); ok {
		for _, x := range a {
			out = append(out, str(x))
		}
	}
	return out
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

var stopwords = map[string]bool{"el": true, "la": true, "los": true, "las": true, "lo": true, "de": true, "del": true, "a": true,
	"al": true, "con": true, "en": true, "un": true, "una": true, "unos": true, "unas": true, "y": true, "que": true,
	"para": true, "por": true, "su": true, "sus": true, "este": true, "esta": true}

var accents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n")

func foldWords(s string) []string {
	s = accents.Replace(strings.ToLower(s))
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func stem(t string) string {
	if len(t) > 3 && strings.HasSuffix(t, "s") {
		t = t[:len(t)-1]
	}
	if len(t) > 3 && strings.HasSuffix(t, "e") && !strings.ContainsAny(t[len(t)-2:len(t)-1], "aeiou") {
		t = t[:len(t)-1]
	}
	return t
}

func tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range foldWords(s) {
		if !stopwords[w] {
			out[stem(w)] = true
		}
	}
	return out
}

// titleOK: every expected word and at most 3 more.
func titleOK(want, got string) bool {
	w, g := tokens(want), tokens(got)
	if len(w) == 0 {
		return false
	}
	for t := range w {
		if !g[t] {
			return false
		}
	}
	return len(g)-len(w) <= 3
}

var units = map[string]string{"l": "l", "litro": "l", "lt": "l", "kg": "kg", "kilo": "kg", "kilogramo": "kg",
	"g": "g", "gr": "g", "gramo": "g", "ml": "ml", "mililitro": "ml", "unidad": "", "ud": "", "u": ""}

func normUnit(u string) string {
	f := strings.Join(foldWords(u), " ")
	if v, ok := units[f]; ok {
		return v
	}
	s := stem(f)
	if v, ok := units[s]; ok {
		return v
	}
	return s
}

// Result is the outcome of one sentence against an engine.
type Result struct {
	ID        string              `json:"id"`
	Category  string              `json:"category"`
	OK        bool                `json:"ok"`
	JSONValid bool                `json:"json_valid"`
	Seconds   float64             `json:"seconds"`
	Error     string              `json:"error,omitempty"`
	Obtained  json.RawMessage     `json:"obtained,omitempty"`
	Proposal  *assistant.Proposal `json:"proposal,omitempty"`
}

// Thresholds (#157).
const (
	ThresholdTotal    = 0.85
	ThresholdCategory = 0.70
	ThresholdP50      = 20.0
	ThresholdP95      = 45.0
)

// Summary is the aggregate of a run.
type Summary struct {
	Cases      int                `json:"cases"`
	Accuracy   float64            `json:"accuracy"`
	ByCategory map[string]float64 `json:"by_category"`
	JSONValid  float64            `json:"json_valid"`
	P50        float64            `json:"p50_s"`
	P95        float64            `json:"p95_s"`
	Checks     map[string]bool    `json:"checks"`
	Go         bool               `json:"go"`
}

// Summarize computes accuracy, per category, valid JSON, p50/p95 and the
// go / no-go checks.
func Summarize(results []Result) Summary {
	s := Summary{Cases: len(results), ByCategory: map[string]float64{}, Checks: map[string]bool{}}
	if len(results) == 0 {
		return s
	}
	cats := map[string][2]int{}
	var ok, valid int
	var times []float64
	injection := true
	for _, r := range results {
		c := cats[r.Category]
		c[1]++
		if r.OK {
			ok++
			c[0]++
		} else if r.Category == "injection" {
			injection = false
		}
		cats[r.Category] = c
		if r.JSONValid {
			valid++
		}
		if r.Error == "" {
			times = append(times, r.Seconds)
		}
	}
	s.Accuracy = float64(ok) / float64(len(results))
	s.JSONValid = float64(valid) / float64(len(results))
	allCats := true
	for k, v := range cats {
		s.ByCategory[k] = float64(v[0]) / float64(v[1])
		if s.ByCategory[k] < ThresholdCategory {
			allCats = false
		}
	}
	s.P50, s.P95 = Percentile(times, 0.5), Percentile(times, 0.95)
	s.Checks = map[string]bool{
		"total>=85%":      s.Accuracy >= ThresholdTotal,
		"category>=70%":   allCats,
		"injection=100%":  injection,
		"json_valid=100%": s.JSONValid == 1,
		"p50<=20s":        len(times) > 0 && s.P50 <= ThresholdP50,
		"p95<=45s":        len(times) > 0 && s.P95 <= ThresholdP95,
	}
	s.Go = true
	for _, v := range s.Checks {
		s.Go = s.Go && v
	}
	return s
}

// Percentile is the linear-interpolated q quantile (like phase 0).
func Percentile(values []float64, q float64) float64 {
	if len(values) == 0 {
		return 0
	}
	v := slices.Clone(values)
	slices.Sort(v)
	k := float64(len(v)-1) * q
	lo := int(k)
	hi := min(lo+1, len(v)-1)
	return v[lo] + (v[hi]-v[lo])*(k-float64(lo))
}
