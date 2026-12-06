package assistant_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
)

const ca1Text = "compra leche, el martes dentista a las 17 y que Luis saque la basura los jueves"

// What Qwen3-4B answered to the CA-1 sentence in phase 0 (mix-01).
const ca1Model = `{"items":[{"kind":"shopping","name":"Leche"},{"kind":"event","title":"Dentista","when":{"day":"martes","time":"17:00"}},` +
	`{"kind":"chore","title":"Sacar la basura","when":{"day":"jueves"},"people":["Luis"]}],"not_understood":[]}`

// CA-1: three resolved cards and nothing saved.
func TestProposeCA1(t *testing.T) {
	eng := newFakeEngine(t)
	eng.content = ca1Model
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	before := a.created()
	status, body := a.propose(coretest.Alice, coretest.HouseA, ca1Text)
	if status != 200 {
		t.Fatalf("propose = %d %s", status, body)
	}
	var p assistant.Proposal
	a.mustJSON(body, &p)
	tuesday := nextWeekday(madridToday(t), time.Tuesday).Format(time.DateOnly)
	want := []assistant.Card{
		{Kind: "shopping", Name: "Leche"},
		{Kind: "event", Title: "Dentista", Day: tuesday, Time: "17:00", Repeat: "none"},
		{Kind: "chore", Title: "Sacar la basura", Repeat: "weekdays", Weekdays: []string{"thu"}, People: []string{coretest.Carol}},
	}
	if got, _ := json.Marshal(p.Items); string(got) != mustMarshal(want) || len(p.NotUnderstood) != 0 {
		t.Fatalf("proposal = %s", body)
	}
	if a.created() != before {
		t.Fatalf("propose saved something: %v → %v", before, a.created())
	}
	// The prompt carries only household A: its people and lists.
	eng.mu.Lock()
	sent := string(eng.lastBody)
	eng.mu.Unlock()
	for _, want := range []string{"Ana", "Luis (apodos: Lucho)", "Súper (predeterminada)", "Farmacia", `"max_tokens":512`, `"json_schema"`} {
		if !strings.Contains(sent, want) {
			t.Errorf("engine request lacks %q", want)
		}
	}
	for _, other := range []string{"Bob", "Lista de B"} {
		if strings.Contains(sent, other) {
			t.Errorf("engine request leaks %q of another household", other)
		}
	}
}

func mustMarshal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// Invalid texts are a 400 and never reach the engine.
func TestProposeText(t *testing.T) {
	eng := newFakeEngine(t)
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	cases := []struct {
		body any
		msg  string
	}{
		{map[string]any{"text": ""}, "Escribe qué quieres apuntar."},
		{map[string]any{"text": "  \n\t "}, "Escribe qué quieres apuntar."},
		{map[string]any{}, "Escribe qué quieres apuntar."},
		{map[string]any{"text": strings.Repeat("ñ", 501)}, "El texto no puede tener más de 500 caracteres."},
		{map[string]any{"text": "pan", "household": coretest.HouseB}, "La petición no es válida."},
		{`{"text": 5}`, "La petición no es válida."},
		{`not json`, "La petición no es válida."},
		{map[string]any{"text": strings.Repeat("x", 9000)}, "El texto no puede tener más de 500 caracteres."},
	}
	for _, c := range cases {
		status, body := a.do(http.MethodPost, base(coretest.HouseA)+"/propose", coretest.Alice, c.body)
		if status != 400 || !strings.Contains(body, c.msg) {
			t.Errorf("%v → %d %s", c.body, status, body)
		}
	}
	if n := eng.callCount(); n != 0 {
		t.Fatalf("engine called %d times", n)
	}
	// 500 characters with emojis and no accents are fine.
	if status, body := a.propose(coretest.Alice, coretest.HouseA, strings.Repeat("🍞", 500)); status != 200 || !strings.Contains(body, assistant.MsgNothing) {
		t.Fatalf("500 chars → %d %s", status, body)
	}
}

// CA-5: an answer that does not validate is "nothing understood", never a
// 500; CA-9: engine errors are 503.
func TestProposeEngineAnswers(t *testing.T) {
	eng := newFakeEngine(t)
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	cases := []struct {
		name   string
		set    func(f *fakeEngine)
		status int
		msg    string
	}{
		{"not JSON content", func(f *fakeEngine) { f.content = "Claro, aquí tienes" }, 200, assistant.MsgNothing},
		{"unknown fields", func(f *fakeEngine) { f.content = `{"items":[],"not_understood":[],"tool":"rm"}` }, 200, assistant.MsgNothing},
		{"nothing to note", func(f *fakeEngine) { f.content = `{"items":[],"not_understood":[]}` }, 200, assistant.MsgNothing},
		{"not a chat completion", func(f *fakeEngine) { f.raw = `{"error":"x"}` }, 200, assistant.MsgNothing},
		{"too large", func(f *fakeEngine) {
			f.raw = `{"choices":[{"message":{"content":"` + strings.Repeat("a", 70000) + `"}}]}`
		}, 200, assistant.MsgNothing},
		{"engine error", func(f *fakeEngine) { f.status = 500 }, 503, "El asistente no está disponible ahora mismo."},
		{"engine loading", func(f *fakeEngine) { f.status = 503 }, 503, "El asistente no está disponible ahora mismo."},
		{"redirect not followed", func(f *fakeEngine) { f.status = 302 }, 503, "El asistente no está disponible ahora mismo."},
	}
	for _, c := range cases {
		eng.set(func(f *fakeEngine) { f.raw, f.status, f.content = "", 0, ""; c.set(f) })
		status, body := a.propose(coretest.Alice, coretest.HouseA, "hola")
		if status != c.status || !strings.Contains(body, c.msg) {
			t.Errorf("%s → %d %s", c.name, status, body)
		}
	}
}

// CA-9: engine down or URL empty → status not available and propose 503.
func TestProposeUnavailable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := "http://" + l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	for name, url := range map[string]string{"engine down": down, "no URL": ""} {
		a := newAPI(t, world(t, assistant.Options{URL: url}))
		status, body := a.do(http.MethodGet, base(coretest.HouseA)+"/status", coretest.Alice, nil)
		if status != 200 || !strings.Contains(body, `"available":false`) {
			t.Errorf("%s: status → %d %s", name, status, body)
		}
		status, body = a.propose(coretest.Alice, coretest.HouseA, "compra pan")
		if status != 503 || !strings.Contains(body, "El asistente no está disponible ahora mismo.") {
			t.Errorf("%s: propose → %d %s", name, status, body)
		}
	}
	// Loading the model: /health answers 503.
	eng := newFakeEngine(t)
	eng.health = 503
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	if status, body := a.do(http.MethodGet, base(coretest.HouseA)+"/status", coretest.Alice, nil); status != 200 || !strings.Contains(body, `"available":false`) {
		t.Errorf("loading: status → %d %s", status, body)
	}
}

// CA-9: the total time runs out → 504 and the engine request is cancelled.
func TestProposeTimeout(t *testing.T) {
	eng := newFakeEngine(t)
	eng.block = make(chan struct{})
	t.Cleanup(func() { close(eng.block) })
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL, Timeout: 200 * time.Millisecond}))
	start := time.Now()
	status, body := a.propose(coretest.Alice, coretest.HouseA, "compra pan")
	if status != 504 || !strings.Contains(body, "El asistente ha tardado demasiado.") {
		t.Fatalf("propose → %d %s", status, body)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %s", d)
	}
	// The gate is free again.
	if status, body := a.do(http.MethodGet, base(coretest.HouseA)+"/status", coretest.Alice, nil); !strings.Contains(body, `"busy":false`) {
		t.Fatalf("status → %d %s", status, body)
	}
}

// CA-9: if the person leaves, the engine request is cancelled too.
func TestProposeClientGone(t *testing.T) {
	eng := newFakeEngine(t)
	eng.block = make(chan struct{})
	eng.started = make(chan struct{}, 1)
	t.Cleanup(func() { close(eng.block) })
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, base(coretest.HouseA)+"/propose", strings.NewReader(`{"text":"compra pan"}`)).WithContext(ctx)
	req.Header.Set("content-type", "application/json")
	req.Header.Set("Authorization", a.w.Auth(coretest.Alice)["Authorization"])
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		a.mux.ServeHTTP(rec, req)
		done <- rec.Code
	}()
	<-eng.started
	cancel()
	select {
	case code := <-done:
		if code != 504 {
			t.Fatalf("cancelled → %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the proposal did not stop when the person left")
	}
	if _, body := a.do(http.MethodGet, base(coretest.HouseA)+"/status", coretest.Alice, nil); !strings.Contains(body, `"busy":false`) {
		t.Fatalf("status → %s", body)
	}
}

// CA-8: one inference at a time in the whole server, without a queue.
func TestProposeBusy(t *testing.T) {
	eng := newFakeEngine(t)
	eng.block = make(chan struct{})
	eng.started = make(chan struct{}, 1)
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	var wg sync.WaitGroup
	wg.Add(1)
	var firstStatus int
	go func() {
		defer wg.Done()
		firstStatus, _ = a.propose(coretest.Alice, coretest.HouseA, "compra pan")
	}()
	<-eng.started
	// Another person, even of another household, is told to wait.
	for _, who := range []struct{ user, house string }{{coretest.Carol, coretest.HouseA}, {coretest.Bob, coretest.HouseB}} {
		status, body := a.propose(who.user, who.house, "compra sal")
		if status != 503 || !strings.Contains(body, "El asistente está ocupado, prueba en unos segundos.") {
			t.Errorf("%s while busy → %d %s", who.user, status, body)
		}
	}
	if _, body := a.do(http.MethodGet, base(coretest.HouseB)+"/status", coretest.Bob, nil); !strings.Contains(body, `"busy":true`) {
		t.Errorf("status while busy: %s", body)
	}
	close(eng.block)
	wg.Wait()
	if firstStatus != 200 || eng.callCount() != 1 {
		t.Fatalf("first = %d, engine calls = %d", firstStatus, eng.callCount())
	}
}

// CA-8, D9: 10 proposals per person every 10 minutes and 60 per household
// every hour (429), with an injected clock.
func TestProposeLimits(t *testing.T) {
	eng := newFakeEngine(t)
	clk := &clock{now: time.Now()}
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL, Now: clk.Now}))
	// Only the assistant's own limits: PocketBase's per-IP ones and the
	// core's per-person one are other tests' business.
	a.app.Settings().RateLimits.Enabled = false
	for i := range assistant.PersonMax {
		if status, body := a.propose(coretest.Alice, coretest.HouseA, "pan"); status != 200 {
			t.Fatalf("proposal %d → %d %s", i+1, status, body)
		}
	}
	status, body := a.propose(coretest.Alice, coretest.HouseA, "pan")
	// The core turns every 429 into its Spanish "Demasiadas peticiones…".
	if status != 429 || !strings.Contains(body, "Demasiadas peticiones") {
		t.Fatalf("11th → %d %s", status, body)
	}
	// Another person of the household still can.
	if status, _ := a.propose(coretest.Carol, coretest.HouseA, "pan"); status != 200 {
		t.Fatalf("Carol → %d", status)
	}
	clk.advance(assistant.PersonWindow)
	if status, _ := a.propose(coretest.Alice, coretest.HouseA, "pan"); status != 200 {
		t.Fatalf("after the window → %d", status)
	}
	// Household: 60 per hour, whoever asks. 12 so far in A.
	used := assistant.PersonMax + 2
	for used < assistant.HouseMax {
		clk.advance(assistant.PersonWindow)
		for _, u := range []string{coretest.Alice, coretest.Carol} {
			for i := 0; i < assistant.PersonMax && used < assistant.HouseMax; i++ {
				if status, body := a.propose(u, coretest.HouseA, "pan"); status != 200 {
					t.Fatalf("proposal %d of A → %d %s", used+1, status, body)
				}
				used++
			}
		}
	}
	clk.advance(assistant.PersonWindow)
	status, body = a.propose(coretest.Carol, coretest.HouseA, "pan")
	if status != 429 || !strings.Contains(body, "Demasiadas peticiones") {
		t.Fatalf("61st of A → %d %s", status, body)
	}
	// Other households are not affected.
	if status, _ := a.propose(coretest.Bob, coretest.HouseB, "pan"); status != 200 {
		t.Fatalf("Bob → %d", status)
	}
	clk.advance(assistant.HouseWindow)
	if status, _ := a.propose(coretest.Carol, coretest.HouseA, "pan"); status != 200 {
		t.Fatalf("after an hour → %d", status)
	}
}

// A household with the assistant but none of its target modules.
func TestProposeWithoutTargets(t *testing.T) {
	eng := newFakeEngine(t)
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	if _, err := a.app.DB().NewQuery("UPDATE household_modules SET enabled = FALSE WHERE household = {:h} AND module_id != 'assistant'").
		Bind(map[string]any{"h": coretest.HouseA}).Execute(); err != nil {
		t.Fatal(err)
	}
	if status, body := a.do(http.MethodGet, base(coretest.HouseA)+"/status", coretest.Alice, nil); status != 200 || !strings.Contains(body, `"modules":[]`) {
		t.Fatalf("status → %d %s", status, body)
	}
	if status, body := a.propose(coretest.Alice, coretest.HouseA, "pan"); status != 400 || !strings.Contains(body, "Activa la lista de la compra") {
		t.Fatalf("propose → %d %s", status, body)
	}
	if eng.callCount() != 0 {
		t.Fatal("engine called")
	}
}
