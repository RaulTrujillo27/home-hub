package notify

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	"github.com/raultrujillo27/home-hub/server/internal/platform/safehttp"
)

// Maintain runs the periodic housekeeping: rows left in "sending" by a crash
// become failed (never resent, D5) and, once a day, finished deliveries
// (sent, failed, skipped) older than 30 days are deleted.
func Maintain(app core.App) error {
	r := rt(app)
	now := r.clock()
	if err := failStale(app, now); err != nil {
		return err
	}
	r.mu.Lock()
	due := now.Sub(r.lastPrune) >= 24*time.Hour
	if due {
		r.lastPrune = now
	}
	r.mu.Unlock()
	if !due {
		return nil
	}
	// Only final statuses: a pending one (e.g. scheduled far ahead) is kept.
	_, err := app.NonconcurrentDB().NewQuery(`DELETE FROM {{` + colDeliveries + `}}
		WHERE [[created]] < {:cut} AND [[status]] IN ({:sent}, {:failed}, {:skipped})`).Bind(dbx.Params{
		"cut": dbTime(now.Add(-retention)), "sent": StatusSent, "failed": StatusFailed, "skipped": StatusSkipped,
	}).Execute()
	return err
}

func failStale(app core.App, now time.Time) error {
	_, err := app.NonconcurrentDB().NewQuery(`UPDATE {{` + colDeliveries + `}} SET [[status]] = {:failed}, [[updated]] = {:now}
		WHERE [[status]] = {:sending} AND [[updated]] < {:cut}`).Bind(dbx.Params{
		"failed": StatusFailed, "sending": StatusSending, "now": dbTime(now), "cut": dbTime(now.Add(-staleSending)),
	}).Execute()
	return err
}

// Dispatch sends the pending deliveries that are due, at most
// sendConcurrency at a time. Two passes never overlap: if one is running,
// Dispatch returns at once (the running pass or the next tick sends).
func Dispatch(app core.App) error {
	r := rt(app)
	if !r.dispatching.TryLock() {
		return nil
	}
	defer r.dispatching.Unlock()
	now := r.clock()
	if err := failStale(app, now); err != nil {
		return err
	}
	sender := r.currentSender()
	if sender == nil {
		return nil
	}
	rows, err := app.FindRecordsByFilter(colDeliveries, "status = {:s} && not_before <= {:now}", "not_before", dispatchBatch, 0,
		dbx.Params{"s": StatusPending, "now": dbTime(now)})
	if err != nil {
		return err
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
		sem  = make(chan struct{}, sendConcurrency)
	)
	for _, d := range rows {
		sem <- struct{}{}
		wg.Add(1)
		go func(d *core.Record) {
			defer func() { <-sem; wg.Done() }()
			if err := deliver(app, r, sender, d, now); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}(d)
	}
	wg.Wait()
	return errors.Join(errs...)
}

// stillWanted re-checks a delivery right before sending: the type still
// exists, it has not expired, the person is still a member of the household,
// the module is still enabled there and the person has not turned it off.
func stillWanted(app core.App, r *runtime, d *core.Record, now time.Time) (bool, error) {
	t, ok := r.typ(d.GetString("type"))
	if !ok || !d.GetDateTime("expires_at").Time().After(now) {
		return false, nil
	}
	user, household := d.GetString("user"), d.GetString("household")
	if ok, err := isMember(app, household, user); err != nil || !ok {
		return false, err
	}
	if ok, err := moduleEnabled(app, household, t.Module); err != nil || !ok {
		return false, err
	}
	return preferenceEnabled(app, user, t)
}

func deliver(app core.App, r *runtime, sender Sender, d *core.Record, now time.Time) error {
	wanted, err := stillWanted(app, r, d, now)
	if err != nil {
		return err
	}
	if !wanted {
		_, err := setStatus(app, d.Id, StatusPending, StatusSkipped, now, nil)
		return err
	}
	// Claim before sending: whatever happens next, it is never sent twice.
	claimed, err := app.NonconcurrentDB().NewQuery(`UPDATE {{` + colDeliveries + `}} SET [[status]] = {:sending}, [[attempts]] = [[attempts]] + 1, [[updated]] = {:now}
		WHERE [[id]] = {:id} AND [[status]] = {:pending}`).Bind(dbx.Params{
		"sending": StatusSending, "pending": StatusPending, "now": dbTime(now), "id": d.Id,
	}).Execute()
	if err != nil {
		return err
	}
	if n, err := claimed.RowsAffected(); err != nil || n == 0 {
		return err
	}
	attempts := d.GetInt("attempts") + 1

	subs, err := app.FindAllRecords(colSubscriptions, dbx.HashExp{"user": d.GetString("user")})
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		_, err := setStatus(app, d.Id, StatusSending, StatusSkipped, now, nil)
		return err
	}
	expires := d.GetDateTime("expires_at").Time()
	opts := SendOptions{TTL: expires.Sub(now), Urgency: Urgency(d.GetString("urgency")), Topic: d.GetString("topic")}
	var anyOK, anyRetry bool
	var errs []error
	for _, s := range subs {
		out, err := sendOne(app, r, sender, s, []byte(d.GetString("payload")), opts, now, d.GetString("type"))
		errs = append(errs, err)
		switch out {
		case outcomeOK:
			anyOK = true
		case outcomeRetry:
			anyRetry = true
		}
	}
	// The status is settled even if a subscription could not be updated.
	switch {
	case anyOK:
		_, err = setStatus(app, d.Id, StatusSending, StatusSent, now, map[string]any{"sent_at": dbTime(now)})
	case anyRetry && attempts < maxAttempts && now.Add(backoff(attempts)).Before(expires):
		_, err = setStatus(app, d.Id, StatusSending, StatusPending, now, map[string]any{"not_before": dbTime(now.Add(backoff(attempts)))})
	default:
		_, err = setStatus(app, d.Id, StatusSending, StatusFailed, now, nil)
	}
	return errors.Join(append(errs, err)...)
}

func backoff(attempts int) time.Duration { return time.Duration(attempts) * time.Minute }

// setStatus moves delivery id from status from to status to (and extra
// columns), only if it is still in from.
func setStatus(app core.App, id, from, to string, now time.Time, extra map[string]any) (bool, error) {
	params := dbx.Params{"to": to, "now": dbTime(now), "id": id, "from": from}
	set := "[[status]] = {:to}, [[updated]] = {:now}"
	for k, v := range extra {
		set += ", [[" + k + "]] = {:x_" + k + "}"
		params["x_"+k] = v
	}
	res, err := app.NonconcurrentDB().NewQuery(`UPDATE {{` + colDeliveries + `}} SET ` + set + ` WHERE [[id]] = {:id} AND [[status]] = {:from}`).Bind(params).Execute()
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

type outcome int

const (
	outcomeOK outcome = iota
	outcomeGone
	outcomeRetry
	outcomeFail
)

// sendOne sends to one device and handles the answer: 2xx updates last_ok;
// 404/410 delete the subscription; 429/5xx and network errors are retried;
// anything else fails. Logs never carry the endpoint nor the payload. The
// error is only for database failures.
func sendOne(app core.App, r *runtime, sender Sender, sub *core.Record, payload []byte, opts SendOptions, now time.Time, typ string) (outcome, error) {
	log := app.Logger().With(slog.String("subscription", sub.Id), slog.String("type", typ))
	r.mu.RLock()
	allow := r.allowHost
	r.mu.RUnlock()
	if _, err := checkEndpoint(sub.GetString("endpoint"), allow); err != nil {
		log.Warn("push: suscripción con un servicio de avisos no permitido")
		return outcomeFail, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	err := sender.Send(ctx, Subscription{Endpoint: sub.GetString("endpoint"), P256dh: sub.GetString("p256dh"), Auth: sub.GetString("auth")}, payload, opts)
	var se *StatusError
	switch {
	case err == nil:
		_, err := app.NonconcurrentDB().NewQuery(`UPDATE {{` + colSubscriptions + `}} SET [[last_ok]] = {:now} WHERE [[id]] = {:id}`).
			Bind(dbx.Params{"now": dbTime(now), "id": sub.Id}).Execute()
		return outcomeOK, err
	case errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusGone):
		// The browser dropped it (app removed, permission revoked…). Raw and
		// idempotent: parallel deliveries may hit the same subscription.
		_, err := app.NonconcurrentDB().NewQuery(`DELETE FROM {{` + colSubscriptions + `}} WHERE [[id]] = {:id}`).
			Bind(dbx.Params{"id": sub.Id}).Execute()
		return outcomeGone, err
	case errors.As(err, &se) && (se.Code == http.StatusTooManyRequests || se.Code >= 500):
		log.Warn("push: el servicio de avisos pide reintentar", slog.Int("status", se.Code))
		return outcomeRetry, nil
	case errors.As(err, &se):
		log.Warn("push: el servicio de avisos rechazó el envío", slog.Int("status", se.Code))
		return outcomeFail, nil
	case errors.Is(err, safehttp.ErrBlockedDestination) || errors.Is(err, safehttp.ErrBlockedScheme):
		log.Warn("push: destino bloqueado por safehttp")
		return outcomeFail, nil
	default:
		log.Warn("push: error de red al enviar", slog.String("error", err.Error()))
		return outcomeRetry, nil
	}
}

const (
	msgDisabled   = "Los avisos no están configurados en este servidor."
	msgTestWait   = "Espera un minuto antes de enviar otro aviso de prueba."
	msgNoDevices  = "No tienes ningún dispositivo con los avisos activados."
	testPushTitle = "Aviso de prueba"
	testPushBody  = "Si ves esto, los avisos funcionan en este dispositivo."
)

// SendTest sends a test notice to the devices of user only, at most once a
// minute (D12), and returns how many devices accepted it.
func SendTest(app core.App, user string) (int, error) {
	r := rt(app)
	sender := r.currentSender()
	if sender == nil {
		return 0, apis.NewBadRequestError(msgDisabled, nil)
	}
	now := r.clock()
	// Check and reserve the minute under one lock, so concurrent requests
	// cannot both pass; released again if there is nothing to send to.
	r.mu.Lock()
	last, seen := r.lastTest[user]
	if seen && now.Sub(last) < time.Minute {
		r.mu.Unlock()
		return 0, apis.NewTooManyRequestsError(msgTestWait, nil)
	}
	r.lastTest[user] = now
	r.mu.Unlock()
	release := func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if seen {
			r.lastTest[user] = last
		} else {
			delete(r.lastTest, user)
		}
	}
	subs, err := app.FindAllRecords(colSubscriptions, dbx.HashExp{"user": user})
	if err != nil {
		release()
		return 0, err
	}
	if len(subs) == 0 {
		release()
		return 0, apis.NewBadRequestError(msgNoDevices, nil)
	}
	p, err := buildPayload(testPushTitle, testPushBody, "/", "hub-test")
	if err != nil {
		return 0, err
	}
	// In parallel (sendConcurrency at a time), each send bounded by
	// sendTimeout: the request takes at most ~3 × sendTimeout for 10 devices.
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		sent int
		errs []error
		sem  = make(chan struct{}, sendConcurrency)
	)
	for _, s := range subs {
		sem <- struct{}{}
		wg.Add(1)
		go func(s *core.Record) {
			defer func() { <-sem; wg.Done() }()
			out, err := sendOne(app, r, sender, s, []byte(p), SendOptions{TTL: 10 * time.Minute, Urgency: UrgencyHigh}, now, "test")
			mu.Lock()
			defer mu.Unlock()
			errs = append(errs, err)
			if out == outcomeOK {
				sent++
			}
		}(s)
	}
	wg.Wait()
	return sent, errors.Join(errs...)
}
