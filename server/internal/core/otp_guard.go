package core

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// IP-independent caps for 6-digit codes (PocketBase's own limits are per IP,
// so rotating IPs would bypass them). All windows equal the OTP lifetime.
const (
	maxFailsPerOTP  = 5  // checks per code; then it is deleted
	maxFailsPerUser = 10 // checks per user across codes; then all are deleted
	maxLiveOTPs     = 3  // beyond this the oldest live code is replaced
	maxMailsPerUser = 6  // OTP emails per user; beyond this a dummy otpId, no email
	otpWindow       = 10 * time.Minute
)

// invalidOTPMessage is PocketBase's own generic auth-with-otp error.
const invalidOTPMessage = "Invalid or expired OTP"

// counter is a count that resets once its window has elapsed.
type counter struct {
	n     int
	since time.Time
}

// otpCounters is kept in app.Store(), shared by all requests of an app.
type otpCounters struct {
	mu      sync.Mutex
	perOTP  map[string]counter
	perUser map[string]counter
	mails   map[string]counter
}

func countersOf(app core.App) *otpCounters {
	return app.Store().GetOrSet("hubOTPCounters", func() any {
		return &otpCounters{perOTP: map[string]counter{}, perUser: map[string]counter{}, mails: map[string]counter{}}
	}).(*otpCounters)
}

// purge drops expired entries so the maps stay bounded. Callers hold c.mu.
func (c *otpCounters) purge(now time.Time) {
	for _, m := range []map[string]counter{c.perOTP, c.perUser, c.mails} {
		for k, v := range m {
			if now.Sub(v.since) > otpWindow {
				delete(m, k)
			}
		}
	}
}

func bump(m map[string]counter, key string, now time.Time) int {
	v, ok := m[key]
	if !ok {
		v = counter{since: now}
	}
	v.n++
	m[key] = v
	return v.n
}

func dummyOTPResponse(e *core.RecordCreateOTPRequestEvent) error {
	return e.JSON(http.StatusOK, map[string]string{"otpId": core.GenerateDefaultRandomId()})
}

// capOTPRequests keeps request-otp from revealing whether an account exists
// while never locking a family member out: unknown emails get a dummy otpId
// (without PocketBase's error, which would log the email); real accounts always
// get a new code, replacing the oldest beyond maxLiveOTPs, up to maxMailsPerUser
// emails per window, after which they get a dummy otpId too.
func capOTPRequests(e *core.RecordCreateOTPRequestEvent) error {
	if e.Record == nil {
		return dummyOTPResponse(e)
	}
	c := countersOf(e.App)
	c.mu.Lock()
	now := time.Now()
	c.purge(now)
	overQuota := bump(c.mails, e.Record.Id, now) > maxMailsPerUser
	c.mu.Unlock()
	if overQuota {
		return dummyOTPResponse(e)
	}

	otps, err := e.App.FindAllOTPsByRecord(e.Record) // newest first
	if err != nil {
		return err
	}
	live := 0
	for _, o := range otps {
		if o.HasExpired(e.Collection.OTP.DurationTime()) {
			continue
		}
		if live++; live >= maxLiveOTPs {
			if err := e.App.Delete(o); err != nil {
				return err
			}
		}
	}
	return e.Next()
}

// guardOTPAttempts reserves an attempt before PocketBase checks the code, so
// concurrent bursts cannot exceed the caps; the reservation is released when
// the attempt did not fail with 400.
func guardOTPAttempts(e *core.RequestEvent) error {
	if e.Request.Method != http.MethodPost || !strings.HasSuffix(e.Request.URL.Path, "/auth-with-otp") {
		return e.Next()
	}
	var form struct {
		OTPId string `form:"otpId" json:"otpId"`
	}
	if e.BindBody(&form) != nil || form.OTPId == "" {
		return e.Next() // PocketBase reports the invalid body itself
	}
	otp, err := e.App.FindOTPById(form.OTPId)
	if errors.Is(err, sql.ErrNoRows) {
		return e.Next()
	}
	if err != nil {
		return err
	}

	c := countersOf(e.App)
	user := otp.RecordRef()
	c.mu.Lock()
	now := time.Now()
	c.purge(now)
	blocked := c.perOTP[otp.Id].n >= maxFailsPerOTP || c.perUser[user].n >= maxFailsPerUser
	if !blocked {
		bump(c.perOTP, otp.Id, now)
		bump(c.perUser, user, now)
	}
	c.mu.Unlock()
	if blocked {
		if err := burnOTPs(e.App, otp); err != nil {
			return err
		}
		return e.BadRequestError(invalidOTPMessage, nil)
	}

	err = e.Next()
	var apiErr *router.ApiError
	failed := errors.As(err, &apiErr) && apiErr.Status == http.StatusBadRequest
	c.mu.Lock()
	switch {
	case err == nil: // logged in: forget this user's failures
		delete(c.perOTP, otp.Id)
		delete(c.perUser, user)
	case !failed: // not a code check (e.g. 429): give the attempt back
		release(c.perOTP, otp.Id)
		release(c.perUser, user)
	default:
		blocked = c.perOTP[otp.Id].n >= maxFailsPerOTP || c.perUser[user].n >= maxFailsPerUser
	}
	c.mu.Unlock()
	if blocked {
		if burnErr := burnOTPs(e.App, otp); burnErr != nil {
			return burnErr
		}
	}
	return err
}

func release(m map[string]counter, key string) {
	if v, ok := m[key]; ok && v.n > 0 {
		v.n--
		m[key] = v
	}
}

// burnOTPs deletes the code, or all the user's codes once the user cap is hit.
func burnOTPs(app core.App, otp *core.OTP) error {
	c := countersOf(app)
	c.mu.Lock()
	userCapped := c.perUser[otp.RecordRef()].n >= maxFailsPerUser
	c.mu.Unlock()
	if !userCapped {
		err := app.Delete(otp)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // already deleted by a concurrent request
		}
		return err
	}
	record, err := app.FindRecordById(otp.CollectionRef(), otp.RecordRef())
	if err != nil {
		return err
	}
	otps, err := app.FindAllOTPsByRecord(record)
	if err != nil {
		return err
	}
	for _, o := range otps {
		if err := app.Delete(o); err != nil {
			return err
		}
	}
	return nil
}
