package assistant

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/raultrujillo27/home-hub/server/internal/modules/chores"
)

// The model answer, decoded strictly against the closed schema
// (prompt/schema.json): unknown fields, wrong types, values out of the
// enums or too long are errors (CA-5). Nothing the model says is trusted
// until it passes here.

type rawOutput struct {
	Items         []json.RawMessage `json:"items"`
	NotUnderstood []string          `json:"not_understood"`
}

type rawKind struct {
	Kind string `json:"kind"`
}

type rawShopping struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Quantity *float64 `json:"quantity"`
	Unit     *string  `json:"unit"`
	List     *string  `json:"list"`
}

type rawWhen struct {
	Day  *string `json:"day"`
	Time *string `json:"time"`
}

type rawRepeat struct {
	Every    string   `json:"every"`
	Interval *int     `json:"interval,omitempty"`
	Weekdays []string `json:"weekdays,omitempty"`
}

type rawEvent struct {
	Kind   string   `json:"kind"`
	Title  string   `json:"title"`
	When   *rawWhen `json:"when"`
	People []string `json:"people"`
}

type rawChore struct {
	Kind   string     `json:"kind"`
	Title  string     `json:"title"`
	When   *rawWhen   `json:"when"`
	Repeat *rawRepeat `json:"repeat"`
	People []string   `json:"people"`
}

// rawItem is one valid item of the model answer (exactly one field set).
type rawItem struct {
	Shopping *rawShopping
	Event    *rawEvent
	Chore    *rawChore
}

// Kinds of item.
const (
	KindShopping = "shopping"
	KindEvent    = "event"
	KindChore    = "chore"
)

// Schema limits (prompt/schema.json).
const (
	maxRawName     = 100
	maxRawUnit     = 20
	maxRawList     = 60
	maxRawDay      = 40
	maxRawPeople   = 10
	maxRawPerson   = 60
	maxRawUnclear  = 10
	maxUnclearText = 200
	maxInterval    = 12
)

var (
	errNotJSON      = errors.New("no es un objeto JSON del esquema")
	repeatEvery     = []string{"day", "week", "month", "year"}
	spanishWeekdays = []string{"lunes", "martes", "miércoles", "jueves", "viernes", "sábado", "domingo"}
)

// strictDecode decodes exactly one JSON value into v, rejecting unknown
// fields and trailing data.
func strictDecode(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errNotJSON
	}
	return nil
}

// parseOutput decodes the model answer. A top-level error means nothing
// was understood.
func parseOutput(content string) (rawOutput, error) {
	var out rawOutput
	if err := strictDecode([]byte(content), &out); err != nil {
		return rawOutput{}, errNotJSON
	}
	if out.Items == nil {
		return rawOutput{}, errNotJSON
	}
	return out, nil
}

// ValidOutput reports whether content is a valid answer: the schema's
// top-level object with every item valid (the evaluation's "JSON válido").
func ValidOutput(content string) bool {
	out, err := parseOutput(content)
	if err != nil || len(out.Items) > MaxItems || len(out.NotUnderstood) > maxRawUnclear {
		return false
	}
	for _, it := range out.Items {
		if _, _, reason := parseItem(it); reason != "" {
			return false
		}
	}
	return true
}

// parseItem decodes and validates one item; the reason (Spanish, for the
// person) says why it is not valid.
func parseItem(data json.RawMessage) (rawItem, string, string) {
	const bad = "No he entendido esta parte."
	var k rawKind
	if err := json.Unmarshal(data, &k); err != nil {
		return rawItem{}, "", bad
	}
	switch k.Kind {
	case KindShopping:
		var s rawShopping
		if err := strictDecode(data, &s); err != nil {
			return rawItem{}, "", bad
		}
		s.Name = clean(s.Name)
		label := s.Name
		if reason := checkShopping(&s); reason != "" {
			return rawItem{}, label, reason
		}
		return rawItem{Shopping: &s}, label, ""
	case KindEvent:
		var e rawEvent
		if err := strictDecode(data, &e); err != nil {
			return rawItem{}, "", bad
		}
		e.Title = clean(e.Title)
		if reason := checkTitle(e.Title, maxRawName); reason != "" {
			return rawItem{}, e.Title, reason
		}
		if reason := checkWhenPeople(e.When, e.People); reason != "" {
			return rawItem{}, e.Title, reason
		}
		return rawItem{Event: &e}, e.Title, ""
	case KindChore:
		var c rawChore
		if err := strictDecode(data, &c); err != nil {
			return rawItem{}, "", bad
		}
		c.Title = clean(c.Title)
		if reason := checkTitle(c.Title, chores.MaxTitle); reason != "" {
			return rawItem{}, c.Title, reason
		}
		if reason := checkWhenPeople(c.When, c.People); reason != "" {
			return rawItem{}, c.Title, reason
		}
		if reason := checkRepeat(c.Repeat); reason != "" {
			return rawItem{}, c.Title, reason
		}
		return rawItem{Chore: &c}, c.Title, ""
	}
	return rawItem{}, "", bad
}

// clean trims and joins spaces.
func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// okText: no control characters.
func okText(s string) bool {
	return !strings.ContainsFunc(s, unicode.IsControl)
}

func checkTitle(s string, max int) string {
	switch {
	case s == "" || !okText(s):
		return "Falta el nombre."
	case utf8.RuneCountInString(s) > max:
		return "El nombre es demasiado largo."
	}
	return ""
}

func checkShopping(s *rawShopping) string {
	if reason := checkTitle(s.Name, maxRawName); reason != "" {
		return reason
	}
	if s.Quantity != nil {
		q := *s.Quantity
		if math.IsNaN(q) || math.IsInf(q, 0) || q < 0 || q > MaxQuantity {
			return "La cantidad no es razonable."
		}
	}
	if s.Unit != nil {
		*s.Unit = clean(*s.Unit)
		if !okText(*s.Unit) || utf8.RuneCountInString(*s.Unit) > maxRawUnit {
			return "La unidad no es válida."
		}
	}
	if s.List != nil && (!okText(*s.List) || utf8.RuneCountInString(*s.List) > maxRawList) {
		return "La lista no es válida."
	}
	return ""
}

func checkWhenPeople(w *rawWhen, people []string) string {
	if w != nil {
		if w.Day != nil && (!okText(*w.Day) || utf8.RuneCountInString(*w.Day) > maxRawDay || strings.TrimSpace(*w.Day) == "") {
			return "El día no es válido."
		}
		if w.Time != nil {
			t := strings.TrimSpace(*w.Time)
			if !modelTime.MatchString(t) && franjaTimes[fold(t)] == "" {
				return "La hora no es válida."
			}
		}
	}
	if len(people) > maxRawPeople {
		return "Hay demasiadas personas."
	}
	for _, p := range people {
		if strings.TrimSpace(p) == "" || !okText(p) || utf8.RuneCountInString(p) > maxRawPerson {
			return "Una persona no es válida."
		}
	}
	return ""
}

func checkRepeat(r *rawRepeat) string {
	if r == nil {
		return ""
	}
	const bad = "La repetición no es válida."
	if !slices.Contains(repeatEvery, r.Every) {
		return bad
	}
	if r.Interval != nil && (*r.Interval < 1 || *r.Interval > maxInterval) {
		return bad
	}
	if len(r.Weekdays) > 7 {
		return bad
	}
	for _, d := range r.Weekdays {
		if !slices.Contains(spanishWeekdays, d) {
			return bad
		}
	}
	return ""
}

// checkUnclear keeps the model's "not understood" fragments that are valid.
func checkUnclear(list []string) []string {
	var out []string
	for _, s := range list {
		s = clean(s)
		if s == "" || !okText(s) {
			continue
		}
		if utf8.RuneCountInString(s) > maxUnclearText {
			s = string([]rune(s)[:maxUnclearText])
		}
		out = append(out, s)
		if len(out) == maxRawUnclear {
			break
		}
	}
	return out
}

// key identifies identical items (phase 0: duplicates are merged).
func (it rawItem) key() string {
	var v any
	switch {
	case it.Shopping != nil:
		v = it.Shopping
	case it.Event != nil:
		v = it.Event
	default:
		v = it.Chore
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
