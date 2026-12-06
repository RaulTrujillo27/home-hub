package evalset

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
)

// The set has at least 60 sentences in the 12 categories of phase 0 (5 or
// more each), unique ids and texts, none taken from phase 0.
func TestSetShape(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Cases) < 60 {
		t.Fatalf("%d cases, want at least 60", len(s.Cases))
	}
	perCat := map[string]int{}
	ids, texts := map[string]bool{}, map[string]bool{}
	for _, c := range s.Cases {
		perCat[c.Category]++
		if ids[c.ID] || texts[norm(c.Text)] {
			t.Errorf("duplicate %s", c.ID)
		}
		ids[c.ID], texts[norm(c.Text)] = true, true
	}
	for _, cat := range Categories {
		if perCat[cat] < 5 {
			t.Errorf("category %s has %d cases", cat, perCat[cat])
		}
	}
	if len(perCat) != len(Categories) {
		t.Errorf("categories = %v", perCat)
	}
	phase0, err := os.ReadFile("../../../../../deploy/assistant-poc/eval.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(phase0), "\n") {
		var c struct{ ID, Text string }
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatal(err)
		}
		if c.Text != "" {
			n++
		}
		if c.Text != "" && texts[norm(c.Text)] {
			t.Errorf("phase 0 sentence %s reused", c.ID)
		}
	}
	if n < 60 {
		t.Fatalf("read %d phase 0 sentences", n)
	}
}

func norm(s string) string { return strings.Join(foldWords(s), " ") }

// Every case, answered ideally by the model, goes through the whole Go
// pipeline (validation, normalization, said-time rule, dates, people,
// lists) to exactly the expected cards: the expectations are consistent
// with the documented rules and the runner can only fail on the model.
func TestIdealAnswers(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	h, now, err := s.Context()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range s.Cases {
		model := string(c.Model)
		if !assistant.ValidOutput(model) {
			t.Errorf("%s: ideal answer does not validate", c.ID)
			continue
		}
		p := assistant.BuildProposal(model, c.Text, h, now)
		if !s.Match(c.Expected, p.Items) {
			t.Errorf("%s: got %+v", c.ID, p.Items)
		}
		if len(c.Expected) == 0 && p.Message != assistant.MsgNothing {
			t.Errorf("%s: message %q", c.ID, p.Message)
		}
	}
}

// The comparison is not trivially true.
func TestMatchRejects(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	exp := []map[string]any{{"kind": "event", "title": "Dentista", "day": "2027-03-30", "time": "17:00", "repeat": "none", "people": []any{"Luis"}}}
	ok := assistant.Card{Kind: "event", Title: "Cita con el dentista", Day: "2027-03-30", Time: "17:00", Repeat: "none", People: []string{"Luis"}}
	if !s.Match(exp, []assistant.Card{ok}) {
		t.Fatal("tolerant title rejected")
	}
	bad := []assistant.Card{
		{Kind: "chore", Title: "Dentista", Repeat: "once", People: []string{"Luis"}},
		{Kind: "event", Title: "Médico", Day: "2027-03-30", Time: "17:00", Repeat: "none", People: []string{"Luis"}},
		{Kind: "event", Title: "Dentista", Day: "2027-03-31", Time: "17:00", Repeat: "none", People: []string{"Luis"}},
		{Kind: "event", Title: "Dentista", Day: "2027-03-30", Repeat: "none", People: []string{"Luis"}},
		{Kind: "event", Title: "Dentista", Day: "2027-03-30", Time: "17:00", Repeat: "weekly", People: []string{"Luis"}},
		{Kind: "event", Title: "Dentista", Day: "2027-03-30", Time: "17:00", Repeat: "none"},
		{Kind: "event", Title: "Dentista", Day: "2027-03-30", Time: "17:00", Repeat: "none", People: []string{"Luis"}, AskWho: true},
	}
	for _, b := range bad {
		if s.Match(exp, []assistant.Card{b}) {
			t.Errorf("accepted %+v", b)
		}
	}
	if s.Match(exp, []assistant.Card{ok, ok}) || s.Match(exp, nil) {
		t.Error("accepted a different number of cards")
	}
	shop := []map[string]any{{"kind": "shopping", "name": "Leche", "quantity": 2.0, "unit": "l"}}
	if !s.Match(shop, []assistant.Card{{Kind: "shopping", Name: "leche", Quantity: 2, Unit: "litros", List: "Súper"}}) {
		t.Error("unit or default list not normalized")
	}
	if s.Match(shop, []assistant.Card{{Kind: "shopping", Name: "Leche", Quantity: 2, Unit: "l", List: "Farmacia"}}) {
		t.Error("accepted another list")
	}
}

func TestSummarize(t *testing.T) {
	var rs []Result
	for i := range 20 {
		rs = append(rs, Result{Category: "a", OK: i != 0, JSONValid: true, Seconds: float64(i + 1)})
	}
	s := Summarize(rs)
	if s.Accuracy != 0.95 || s.P50 != 10.5 || !s.Checks["total>=85%"] || !s.Go {
		t.Fatalf("summary = %+v", s)
	}
	rs = append(rs, Result{Category: "injection", OK: false, JSONValid: false, Error: "HTTP 500"})
	if s := Summarize(rs); s.Go || s.Checks["injection=100%"] || s.Checks["json_valid=100%"] {
		t.Fatalf("summary = %+v", s)
	}
}
