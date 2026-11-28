package core

import "github.com/pocketbase/pocketbase/core"

// otpTemplate is the Spanish login-code email ({OTP} is the 6-digit code).
var otpTemplate = core.EmailTemplate{
	Subject: "Tu código de acceso a {APP_NAME}",
	Body: `<p>Hola:</p>
<p>Tu código para entrar en {APP_NAME} es:</p>
<p style="font-size:24px;letter-spacing:4px"><strong>{OTP}</strong></p>
<p>Caduca en 10 minutos y solo sirve una vez.</p>
<p><i>Si no has pedido este código, ignora este correo: nadie puede entrar sin él.</i></p>`,
}

// hubRateLimits go before PocketBase's defaults ("/api/hub/" must precede the
// "/api/" prefix rule). Limits are per client IP:
//   - users:requestOTP  5 req / 60 s (each one may send an email)
//   - users:authWithOTP 5 req / 180 s: same as PocketBase's internal per-code
//     limit, so a real and a fake otpId hit the same 429 (no oracle)
//   - /api/hub/         30 req / 60 s (core routes: join, access, members…)
var hubRateLimits = []core.RateLimitRule{
	{Label: "users:requestOTP", MaxRequests: 5, Duration: 60},
	{Label: "users:authWithOTP", MaxRequests: 5, Duration: 180},
	{Label: "/api/hub/", MaxRequests: 30, Duration: 60},
}

func init() {
	core.AppMigrations.Register(authUp, authDown, "1795910400_users_otp_auth.go")
}

func authUp(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	users.PasswordAuth.Enabled = false
	users.MFA.Enabled = false
	users.OTP.Enabled = true
	users.OTP.Length = 6
	users.OTP.Duration = 600
	users.OTP.EmailTemplate = otpTemplate
	users.AuthToken.Duration = 30 * 24 * 3600
	// The default new-location alert is in English and tells users to change a
	// password they do not have.
	users.AuthAlert.Enabled = false
	if err := app.Save(users); err != nil {
		return err
	}

	settings := app.Settings()
	settings.Meta.AppName = "Hub Familiar"
	settings.Meta.SenderName = "Hub Familiar"
	if settings.Meta.SenderAddress == "" {
		// Placeholder so the settings validate on a fresh install; the real
		// sender comes from SMTP_SENDER at startup.
		settings.Meta.SenderAddress = "noreply@example.com"
	}
	settings.RateLimits.Enabled = true
	settings.RateLimits.Rules = append(append([]core.RateLimitRule{}, hubRateLimits...), settings.RateLimits.Rules...)
	return app.Save(settings)
}

func authDown(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	users.PasswordAuth.Enabled = true
	users.OTP.Enabled = false
	users.AuthToken.Duration = 432000
	users.AuthAlert.Enabled = true
	if err := app.Save(users); err != nil {
		return err
	}

	settings := app.Settings()
	rules := settings.RateLimits.Rules[:0]
	for _, r := range settings.RateLimits.Rules {
		if !isHubRule(r) {
			rules = append(rules, r)
		}
	}
	settings.RateLimits.Rules = rules
	settings.RateLimits.Enabled = false
	return app.Save(settings)
}

func isHubRule(r core.RateLimitRule) bool {
	for _, h := range hubRateLimits {
		if h.Label == r.Label {
			return true
		}
	}
	return false
}
