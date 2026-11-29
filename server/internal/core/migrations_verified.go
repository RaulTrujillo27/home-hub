package core

import "github.com/pocketbase/pocketbase/core"

// Accounts are born verified since #38 (NewUser): on PocketBase v0.40.6 the
// first OTP login of an unverified account marks it verified and rotates its
// tokenKey, closing every earlier session (e.g. one opened with an emergency
// access link). This marks the accounts created before as verified too. Only
// the backend creates accounts, always for an email given by an admin, an
// owner or the person redeeming a creation code, who then logs in by code.
// A plain UPDATE: tokenKey and sessions are left untouched. There is no down
// step (which accounts were unverified is not worth keeping).
func init() {
	core.AppMigrations.Register(markUsersVerifiedUp, nil, "1796342400_users_verified.go")
}

func markUsersVerifiedUp(app core.App) error {
	_, err := app.DB().NewQuery("UPDATE users SET verified = TRUE WHERE verified = FALSE").Execute()
	return err
}
