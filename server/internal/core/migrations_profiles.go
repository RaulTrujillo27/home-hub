package core

import "github.com/pocketbase/pocketbase/core"

// usersUpdateRule: only the user themself, and never the account fields
// (email, verified, emailVisibility, password) nor avatar (uploads are out of
// scope until an issue covers them). platform_role is hidden, so PocketBase
// drops it from non-superuser bodies before the rule runs: its isset check only
// takes effect if the field is ever unhidden (defence in depth).
const usersUpdateRule = `id = @request.auth.id` +
	` && @request.body.email:isset = false` +
	` && @request.body.verified:isset = false` +
	` && @request.body.emailVisibility:isset = false` +
	` && @request.body.password:isset = false` +
	` && @request.body.avatar:isset = false` +
	` && @request.body.platform_role:isset = false`

func init() {
	core.AppMigrations.Register(profilesUp, profilesDown, "1795996800_users_profile_rules.go")
}

func profilesUp(app core.App) error {
	return setUserProfileRules(app, ptr(usersUpdateRule), true)
}

func profilesDown(app core.App) error {
	return setUserProfileRules(app, nil, false)
}

// setUserProfileRules sets users.updateRule and hides platform_role so that
// co-members cannot see who is platform admin (the backend still reads it).
func setUserProfileRules(app core.App, updateRule *string, hidden bool) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	users.UpdateRule = updateRule
	users.Fields.GetByName("platform_role").SetHidden(hidden)
	return app.Save(users)
}
