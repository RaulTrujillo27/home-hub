package core_test

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
)

// newBaseApp is a migrated app with the core hooks. Unlike tests.NewTestApp,
// it does not disable PocketBase's installer on its own.
func newBaseApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir(), EncryptionEnv: "pb_test_env"})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.ResetBootstrapState(); err != nil {
			t.Error(err)
		}
	})
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	if err := hubcore.Register(app); err != nil {
		t.Fatal(err)
	}
	return app
}

// serve triggers OnServe the way `serve` does (with PocketBase's default
// installer) and returns the installer left in place and the stdout output.
func serve(t *testing.T, app core.App) (installer func(core.App, *core.Record, string) error, out string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()

	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	se := &core.ServeEvent{App: app, Router: router, InstallerFunc: apis.DefaultInstallerFunc}
	trigErr := app.OnServe().Trigger(se, func(e *core.ServeEvent) error {
		installer = e.InstallerFunc
		return nil
	})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if trigErr != nil {
		t.Fatal(trigErr)
	}
	return installer, string(b)
}

// TestInstallerLinkNeverPrinted covers #71: on a new instance PocketBase
// would print a link with a superuser token (it ends up in docker logs). The
// hub disables it and only explains how to create the superuser by console.
func TestInstallerLinkNeverPrinted(t *testing.T) {
	app := newBaseApp(t)
	installer, out := serve(t, app)
	if installer != nil {
		t.Fatal("PocketBase's installer (link with token) is still enabled")
	}
	if !strings.Contains(out, "superuser upsert") {
		t.Fatalf("expected the console hint, got %q", out)
	}
	if strings.Contains(out, "pbinstall") || strings.Contains(out, "eyJ") {
		t.Fatalf("output must not contain an installer link or token: %q", out)
	}
	n, err := app.CountRecords(core.CollectionNameSuperusers)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("no installer superuser should be created, got %d superusers", n)
	}
}

// TestInstallerHintOnlyWithoutSuperuser: once a real superuser exists there
// is nothing to explain.
func TestInstallerHintOnlyWithoutSuperuser(t *testing.T) {
	app := newBaseApp(t)
	if _, err := hubcoreSuperuser(app); err != nil {
		t.Fatal(err)
	}
	if _, out := serve(t, app); out != "" {
		t.Fatalf("expected no output, got %q", out)
	}
}

// TestInstallerLeakedTokenInvalidated covers #71 for instances that already
// printed a link: the installer superuser's tokens stop working on serve.
func TestInstallerLeakedTokenInvalidated(t *testing.T) {
	app := newBaseApp(t)
	c, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		t.Fatal(err)
	}
	inst := core.NewRecord(c)
	inst.SetEmail(core.DefaultInstallerEmail)
	inst.SetRandomPassword()
	if err := app.Save(inst); err != nil {
		t.Fatal(err)
	}
	token, err := inst.NewStaticAuthToken(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.FindAuthRecordByToken(token, core.TokenTypeAuth); err != nil {
		t.Fatalf("precondition: the token should work before serve: %v", err)
	}
	serve(t, app)
	if _, err := app.FindAuthRecordByToken(token, core.TokenTypeAuth); err == nil {
		t.Fatal("the leaked installer token still authenticates after serve")
	}
}
