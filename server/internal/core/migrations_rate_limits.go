package core

import "github.com/pocketbase/pocketbase/core"

// The /api/hub/ rate limit becomes per person (#60). PocketBase's limits are
// always per IP, so after this migration they only cover what is anonymous:
//   - /api/hub/join and /api/hub/access: 30 req / 60 s per IP, with or
//     without a session (exact labels win over the "/api/hub/" prefix);
//   - /api/hub/ (any other route) 30 req / 60 s per IP, guests only.
//
// Signed-in requests to the other /api/hub/ routes are limited per user by
// limitHubPerUser (rate_limit.go).
var anonymousHubRateLimits = []core.RateLimitRule{
	{Label: "/api/hub/join", MaxRequests: 30, Duration: 60},
	{Label: "/api/hub/access", MaxRequests: 30, Duration: 60},
}

func init() {
	core.AppMigrations.Register(hubRateLimitsUp, hubRateLimitsDown, "1796256000_hub_rate_limit_per_user.go")
}

func hubRateLimitsUp(app core.App) error {
	settings := app.Settings()
	rules := make([]core.RateLimitRule, 0, len(settings.RateLimits.Rules)+len(anonymousHubRateLimits))
	for _, r := range anonymousHubRateLimits {
		if !hasRateLimitLabel(settings.RateLimits.Rules, r.Label) {
			rules = append(rules, r)
		}
	}
	for _, r := range settings.RateLimits.Rules {
		if r.Label == "/api/hub/" && r.Audience == core.RateLimitRuleAudienceAll {
			r.Audience = core.RateLimitRuleAudienceGuest
		}
		rules = append(rules, r)
	}
	settings.RateLimits.Rules = rules
	return app.Save(settings)
}

func hubRateLimitsDown(app core.App) error {
	settings := app.Settings()
	rules := settings.RateLimits.Rules[:0]
	for _, r := range settings.RateLimits.Rules {
		if hasRateLimitLabel(anonymousHubRateLimits, r.Label) {
			continue
		}
		if r.Label == "/api/hub/" && r.Audience == core.RateLimitRuleAudienceGuest {
			r.Audience = core.RateLimitRuleAudienceAll
		}
		rules = append(rules, r)
	}
	settings.RateLimits.Rules = rules
	return app.Save(settings)
}

func hasRateLimitLabel(rules []core.RateLimitRule, label string) bool {
	for _, r := range rules {
		if r.Label == label {
			return true
		}
	}
	return false
}
