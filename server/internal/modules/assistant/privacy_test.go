package assistant_test

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/tools/logger"

	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
)

// secret stands for what a person writes.
const secret = "zq-secreto-7731"

// CA-10: the text (and the model answer) never reach the hub logs, the
// error messages nor any collection, whatever the outcome.
func TestTextNeverStoredNorLogged(t *testing.T) {
	var stdlog bytes.Buffer
	log.SetOutput(&stdlog)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	eng := newFakeEngine(t)
	a := newAPI(t, world(t, assistant.Options{URL: eng.srv.URL}))
	a.app.Settings().Logs.MaxDays = 1 // test apps do not keep logs by default
	text := "compra leche " + secret
	var responses []string
	expect := func(what string, status int, body string, want int) {
		t.Helper()
		if status != want {
			t.Fatalf("%s → %d %s", what, status, body)
		}
		responses = append(responses, body)
	}

	eng.content = `{"items":[{"kind":"shopping","name":"Leche"},{"kind":"event","title":"` + secret + `","when":{"day":"` + secret + `","time":"` + secret + `"}}],"not_understood":[]}`
	status, body := a.propose(coretest.Alice, coretest.HouseA, text)
	expect("propose", status, body, 200)

	eng.set(func(f *fakeEngine) { f.content = "no es JSON " + secret })
	status, body = a.propose(coretest.Alice, coretest.HouseA, text)
	expect("propose, answer not JSON", status, body, 200)

	eng.set(func(f *fakeEngine) { f.raw = `{"choices":[]} ` + secret })
	status, body = a.propose(coretest.Alice, coretest.HouseA, text)
	expect("propose, bad envelope", status, body, 200)

	eng.set(func(f *fakeEngine) { f.raw, f.status = "", 500 })
	status, body = a.propose(coretest.Alice, coretest.HouseA, text)
	expect("propose, engine error", status, body, 503)

	status, body = a.propose(coretest.Alice, coretest.HouseA, strings.Repeat(secret+" ", 40))
	expect("propose, too long", status, body, 400)

	status, body = a.do("POST", base(coretest.HouseA)+"/propose", coretest.Alice, `{"text":"`+secret+`","x":1}`)
	expect("propose, bad body", status, body, 400)

	status, body = a.propose(coretest.Bob, coretest.HouseA, text)
	expect("propose, other household", status, body, 403)

	status, body = a.confirm(coretest.Alice, coretest.HouseA, []card{{"kind": "chore", "title": secret + strings.Repeat("x", 60)}})
	expect("confirm, long title", status, body, 400)

	status, body = a.confirm(coretest.Alice, coretest.HouseA, []card{{"kind": "event", "title": "Cena", "day": secret}})
	expect("confirm, bad day", status, body, 400)

	for _, r := range responses {
		if strings.Contains(r, `"status"`) && strings.Contains(r, secret) {
			t.Errorf("an error echoes the text: %s", r)
		}
	}

	// Hub logs: PocketBase's request log and the standard log. PocketBase
	// queues each request log from a goroutine after the response, so flush
	// and read until every propose request is there (or give up).
	h, ok := a.app.Logger().Handler().(*logger.BatchHandler)
	if !ok {
		t.Fatal("unexpected logger")
	}
	var rows []dbx.NullStringMap
	proposeLogs := 0
	for deadline := time.Now().Add(5 * time.Second); ; {
		if err := h.WriteAll(context.WithValue(context.Background(), logger.BlockKey, true)); err != nil {
			t.Fatal(err)
		}
		rows = nil
		if err := a.app.AuxDB().NewQuery("SELECT message, data FROM _logs").All(&rows); err != nil {
			t.Fatal(err)
		}
		proposeLogs = 0
		for _, r := range rows {
			if strings.Contains(fmt.Sprint(r), "/propose") {
				proposeLogs++
			}
		}
		if proposeLogs >= 6 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, r := range rows {
		if line := fmt.Sprint(r); strings.Contains(line, secret) {
			t.Errorf("log contains the text: %s", line)
		}
	}
	if proposeLogs < 6 {
		t.Fatalf("only %d propose requests logged of %d: the check would prove nothing", proposeLogs, len(rows))
	}
	if strings.Contains(stdlog.String(), secret) {
		t.Errorf("standard log contains the text")
	}

	// No collection holds it (nothing of the proposals is saved).
	collections, err := a.app.FindAllCollections()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range collections {
		if c.IsView() {
			continue
		}
		var rows []dbx.NullStringMap
		if err := a.app.DB().Select("*").From(c.Name).All(&rows); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if strings.Contains(fmt.Sprint(r), secret) {
				t.Errorf("collection %s holds the text", c.Name)
			}
		}
	}
}
