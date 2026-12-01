package core

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/raultrujillo27/home-hub/server/internal/core/notify"
)

const rateLimitMessage = "Demasiadas peticiones. Espera un momento y vuelve a intentarlo."

// NormalizeEmail returns the canonical form used for every account lookup.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// NewUser builds (without saving) a users record with a normalized email and a
// random crypto/rand password nobody knows: login is OTP only. It is born
// verified (#38): otherwise PocketBase's first OTP login verifies it and
// rotates tokenKey, closing earlier sessions (e.g. an emergency link's).
func NewUser(app core.App, email, name string) (*core.Record, error) {
	users, err := app.FindCachedCollectionByNameOrId("users")
	if err != nil {
		return nil, err
	}
	u := core.NewRecord(users)
	u.SetEmail(NormalizeEmail(email))
	u.Set("name", strings.TrimSpace(name))
	u.SetRandomPassword()
	u.SetVerified(true)
	return u, nil
}

// EnsureAdmin makes the user with this email a platform admin, creating it if
// needed. It never demotes anyone and does nothing when email is empty.
func EnsureAdmin(app core.App, email, name string) error {
	email = NormalizeEmail(email)
	if email == "" {
		app.Logger().Info("HUB_ADMIN_EMAIL vacío: no se crea ni promueve ningún admin de plataforma")
		return nil
	}
	u, err := app.FindAuthRecordByEmail("users", email)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if u, err = NewUser(app, email, name); err != nil {
			return err
		}
	case err != nil:
		return err
	case u.GetString("platform_role") == "admin":
		return nil
	}
	u.Set("platform_role", "admin")
	if err := app.Save(u); err != nil {
		return fmt.Errorf("admin inicial: %w", err)
	}
	app.Logger().Info("Admin de plataforma inicial asegurado", "userId", u.Id)
	return nil
}

// ApplySMTP configures the mailer from SMTP_* variables (in memory only, so
// the password never reaches the database). An empty SMTP_HOST disables it.
func ApplySMTP(app core.App, getenv func(string) string) error {
	s := app.Settings()
	host := strings.TrimSpace(getenv("SMTP_HOST"))
	if host == "" {
		s.SMTP.Enabled = false
		app.Logger().Warn("SMTP_HOST vacío: no se enviarán correos y el login con código por email no funcionará")
		return nil
	}
	port := 587
	if p := strings.TrimSpace(getenv("SMTP_PORT")); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("SMTP_PORT no es un puerto válido")
		}
		port = n
	}
	sender, err := mail.ParseAddress(strings.TrimSpace(getenv("SMTP_SENDER")))
	if err != nil {
		return errors.New("SMTP_SENDER debe ser un email válido, p. ej. \"Hub Familiar <hub@ejemplo.com>\"")
	}
	s.SMTP.Enabled = true
	s.SMTP.Host = host
	s.SMTP.Port = port
	s.SMTP.Username = getenv("SMTP_USER")
	s.SMTP.Password = getenv("SMTP_PASSWORD")
	s.SMTP.TLS = strings.EqualFold(strings.TrimSpace(getenv("SMTP_TLS")), "true")
	s.Meta.SenderAddress = sender.Address
	if sender.Name != "" {
		s.Meta.SenderName = sender.Name
	}
	if !s.SMTP.TLS && host != "localhost" && host != "127.0.0.1" && host != "::1" {
		app.Logger().Warn("SMTP_TLS no está activado: en producción usa el puerto 465 con SMTP_TLS=true; si no, la contraseña SMTP solo va cifrada si el servidor ofrece STARTTLS")
	}
	return nil
}

// applyEnv applies every setting that comes from the environment, in memory.
func applyEnv(app core.App, getenv func(string) string) error {
	if err := ApplySMTP(app, getenv); err != nil {
		return err
	}
	if err := ApplyTrustedProxy(app, getenv); err != nil {
		return err
	}
	return ApplyBackups(app, getenv)
}

// ConfigureFromEnv applies SMTP, the trusted proxy, backups, VAPID and the initial
// admin when the server starts (after migrations) and keeps env secrets out
// of the database. Invalid values stop the server with a Spanish message.
// Call it once from cmd/hub/main.go with os.Getenv.
func ConfigureFromEnv(app core.App, getenv func(string) string) {
	var serving atomic.Bool
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		serving.Store(true)
		// The reload applies the env (hook below) and makes PocketBase
		// reschedule its auto-backup job with the env cron: it only reads it
		// on bootstrap and on settings reload.
		if err := se.App.ReloadSettings(); err != nil {
			return err
		}
		if err := EnsureAdmin(se.App, getenv("HUB_ADMIN_EMAIL"), getenv("HUB_ADMIN_NAME")); err != nil {
			return err
		}
		return se.Next()
	})
	// A settings reload (e.g. a dashboard save) re-reads the DB: re-apply, but
	// only once serving, so migrations that save settings never persist env values.
	app.OnSettingsReload().BindFunc(func(e *core.SettingsReloadEvent) error {
		if err := e.Next(); err != nil || !serving.Load() {
			return err
		}
		return applyEnv(e.App, getenv)
	})
	// Env is the only source of SMTP and backup settings: any settings save
	// (dashboard, migrations) persists them without hosts or credentials.
	app.OnModelCreateExecute().BindFunc(stripEnvSettings)
	app.OnModelUpdateExecute().BindFunc(stripEnvSettings)
	// Heartbeat and VM update marker after each backup.
	RegisterBackupHooks(app, getenv, safePing())
	// VAPID_* (push): none → push disabled; partial or invalid → no start.
	notify.ConfigureFromEnv(app, getenv)
}

func stripEnvSettings(e *core.ModelEvent) error {
	s, ok := e.Model.(*core.Settings)
	if !ok {
		return e.Next()
	}
	// Persist a stripped clone; the settings being saved (possibly the live
	// app.Settings()) are never mutated. The reload after save re-applies env.
	clone, err := s.Clone()
	if err != nil {
		return err
	}
	clone.SMTP.Enabled, clone.SMTP.Host, clone.SMTP.Username, clone.SMTP.Password = false, "", "", ""
	clone.Backups.Cron, clone.Backups.S3 = "", core.S3Config{}
	e.Model = clone
	err = e.Next()
	e.Model = s
	return err
}

func registerAuthHooks(app core.App) {
	app.OnRecordRequestOTPRequest("users").BindFunc(capOTPRequests)

	// Translate every 429 (rate limits, too many OTP attempts) to Spanish.
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.Router.Bind(&hook.Handler[*core.RequestEvent]{
			Id:       "hubRateLimitMessage",
			Priority: apis.DefaultRateLimitMiddlewarePriority - 1,
			Func: func(e *core.RequestEvent) error {
				err := e.Next()
				var apiErr *router.ApiError
				if errors.As(err, &apiErr) && apiErr.Status == http.StatusTooManyRequests {
					return apis.NewTooManyRequestsError(rateLimitMessage, nil)
				}
				return err
			},
		})
		// After the session is loaded and PocketBase's per-IP limits.
		se.Router.Bind(&hook.Handler[*core.RequestEvent]{
			Id:       "hubUserRateLimit",
			Priority: apis.DefaultRateLimitMiddlewarePriority + 1,
			Func:     limitPerUser,
		})
		se.Router.BindFunc(guardOTPAttempts)
		return se.Next()
	})
}
