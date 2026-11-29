package core_test

import (
	"archive/zip"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/security"

	hubcore "github.com/raultrujillo27/home-hub/server/internal/core"
	"github.com/raultrujillo27/home-hub/server/internal/core/coretest"
)

// backupEnv is a complete production-like configuration. The secret is
// generated at runtime so no credential-like literal lives in the repo.
func backupEnv(secret string) map[string]string {
	return map[string]string{
		"HUB_BACKUP_CRON": "30 1 * * *", "HUB_BACKUP_MAX_KEEP": "14",
		"S3_ENDPOINT": "https://s3.eu-central-003.backblazeb2.example", "S3_BUCKET": "hub-backups-fixture",
		"S3_REGION": "eu-central-003", "S3_ACCESS_KEY": "fixture-key-id", "S3_SECRET": secret,
		"S3_FORCE_PATH_STYLE": "true",
	}
}

func without(m map[string]string, keys ...string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

func TestApplyBackups(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	secret := "fixture-" + security.RandomString(16)

	t.Run("configured from env", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		if err := hubcore.ApplyBackups(app, envMap(backupEnv(secret))); err != nil {
			t.Fatal(err)
		}
		b := app.Settings().Backups
		if b.Cron != "30 1 * * *" || b.CronMaxKeep != 14 {
			t.Errorf("cron = %q keep %d", b.Cron, b.CronMaxKeep)
		}
		s3 := b.S3
		if !s3.Enabled || s3.Endpoint != "https://s3.eu-central-003.backblazeb2.example" || s3.Bucket != "hub-backups-fixture" ||
			s3.Region != "eu-central-003" || s3.AccessKey != "fixture-key-id" || s3.Secret != secret || !s3.ForcePathStyle {
			t.Errorf("s3 config not applied (enabled=%v bucket=%q)", s3.Enabled, s3.Bucket)
		}
	})

	t.Run("max keep defaults to 14", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		if err := hubcore.ApplyBackups(app, envMap(without(backupEnv(secret), "HUB_BACKUP_MAX_KEEP", "S3_FORCE_PATH_STYLE"))); err != nil {
			t.Fatal(err)
		}
		if b := app.Settings().Backups; b.CronMaxKeep != 14 || b.S3.ForcePathStyle {
			t.Errorf("keep = %d, path style = %v", b.CronMaxKeep, b.S3.ForcePathStyle)
		}
	})

	t.Run("nothing set disables auto backups and S3", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		app.Settings().Backups.Cron = "0 0 * * *"
		app.Settings().Backups.S3.Enabled = true
		if err := hubcore.ApplyBackups(app, envMap(map[string]string{"S3_REGION": "auto"})); err != nil {
			t.Fatal(err)
		}
		if b := app.Settings().Backups; b.Cron != "" || b.S3.Enabled {
			t.Errorf("cron = %q, s3 enabled = %v", b.Cron, b.S3.Enabled)
		}
	})

	t.Run("cron without S3 keeps local backups", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		if err := hubcore.ApplyBackups(app, envMap(map[string]string{"HUB_BACKUP_CRON": "30 1 * * *"})); err != nil {
			t.Fatal(err)
		}
		if b := app.Settings().Backups; b.Cron != "30 1 * * *" || b.S3.Enabled {
			t.Errorf("cron = %q, s3 enabled = %v", b.Cron, b.S3.Enabled)
		}
	})

	t.Run("incomplete S3 names the missing variables, never the values", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		err := hubcore.ApplyBackups(app, envMap(without(backupEnv(secret), "S3_ENDPOINT", "S3_ACCESS_KEY")))
		if err == nil {
			t.Fatal("want error")
		}
		msg := err.Error()
		for _, want := range []string{"S3_ENDPOINT", "S3_ACCESS_KEY", "copias"} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q must mention %q", msg, want)
			}
		}
		for _, leak := range []string{secret, "hub-backups-fixture", "S3_BUCKET"} {
			if strings.Contains(msg, leak) {
				t.Errorf("error %q must not mention %q", msg, leak)
			}
		}
	})

	t.Run("invalid values fail without echoing them", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		pingSecret := "https://hc-ping.example/" + security.RandomString(12)
		for name, m := range map[string]map[string]string{
			"cron":          {"HUB_BACKUP_CRON": "every night"},
			"keep zero":     {"HUB_BACKUP_CRON": "30 1 * * *", "HUB_BACKUP_MAX_KEEP": "0"},
			"keep text":     {"HUB_BACKUP_CRON": "30 1 * * *", "HUB_BACKUP_MAX_KEEP": "many"},
			"endpoint":      without(backupEnv(secret), "S3_ENDPOINT"),
			"endpoint url":  merge(backupEnv(secret), "S3_ENDPOINT", "s3 at backblaze"),
			"path style":    merge(backupEnv(secret), "S3_FORCE_PATH_STYLE", "yes please"),
			"ping scheme":   {"HUB_BACKUP_PING_URL": "ftp://hc-ping.example/x"},
			"ping no host":  {"HUB_BACKUP_PING_URL": "https://"},
			"ping with sec": {"HUB_BACKUP_PING_URL": strings.Replace(pingSecret, "https://", "gopher://", 1)},
		} {
			err := hubcore.ApplyBackups(app, envMap(m))
			if err == nil {
				t.Errorf("%s: want error", name)
				continue
			}
			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "hc-ping.example") {
				t.Errorf("%s: error echoes a value: %q", name, err)
			}
		}
	})
}

// Backups travel to S3 and the ping URL identifies the check: plain http
// is rejected, naming the variable but never its value.
func TestApplyBackupsRequiresHTTPS(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	secret := "fixture-" + security.RandomString(16)
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"s3 endpoint": {merge(backupEnv(secret), "S3_ENDPOINT", "http://s3.plain-fixture.example"), "S3_ENDPOINT"},
		"ping url":    {map[string]string{"HUB_BACKUP_PING_URL": "http://hc-ping.example/plain-check"}, "HUB_BACKUP_PING_URL"},
	} {
		err := hubcore.ApplyBackups(app, envMap(tc.env))
		if err == nil {
			t.Errorf("%s: want error", name)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, tc.want) || !strings.Contains(msg, "https") {
			t.Errorf("%s: error %q must name %s and require https", name, msg, tc.want)
		}
		for _, leak := range []string{secret, "plain-fixture", "hc-ping.example", "plain-check"} {
			if strings.Contains(msg, leak) {
				t.Errorf("%s: error %q echoes a value", name, msg)
			}
		}
	}
}

func merge(m map[string]string, k, v string) map[string]string {
	out := without(m)
	out[k] = v
	return out
}

// Invalid backup settings stop `serve` with a Spanish message and no secret.
func TestConfigureFromEnvValidatesBackupsOnServe(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	app := w.App(t)
	defer app.Cleanup()
	secret := "fixture-" + security.RandomString(16)
	hubcore.ConfigureFromEnv(app, envMap(without(backupEnv(secret), "S3_BUCKET")))
	r, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	err = app.OnServe().Trigger(&core.ServeEvent{App: app, Router: r}, func(*core.ServeEvent) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "S3_BUCKET") || strings.Contains(err.Error(), secret) {
		t.Fatalf("serve error = %v", err)
	}
}

// On serve the env backup schedule replaces whatever the database had and
// PocketBase's auto-backup job is (re)loaded with it.
func TestBackupCronLoadedOnServe(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	secret := "fixture-" + security.RandomString(16)
	s := tests.ApiScenario{
		Name: "health", Method: http.MethodGet, URL: "/api/health", ExpectedStatus: 200, ExpectedContent: []string{`"code":200`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := w.App(t)
			hubcore.ConfigureFromEnv(app, envMap(backupEnv(secret)))
			return app
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			for _, j := range app.Cron().Jobs() {
				if j.Id() == "__pbAutoBackup__" {
					if j.Expression() != "30 1 * * *" {
						t.Errorf("auto backup cron = %q", j.Expression())
					}
					return
				}
			}
			t.Error("auto backup job not scheduled")
		},
	}
	s.Test(t)
}

func TestSettingsSaveDoesNotPersistS3Secret(t *testing.T) {
	var token string
	w := coretest.NewWorld(t, func(app core.App) error {
		su, err := hubcoreSuperuser(app)
		if err != nil {
			return err
		}
		token, err = su.NewAuthToken()
		return err
	})
	secret := "fixture-" + security.RandomString(16)
	s := tests.ApiScenario{
		Name: "dashboard settings save", Method: http.MethodPatch, URL: "/api/settings",
		Body:    coretest.Body(t, map[string]any{"meta": map[string]any{"appName": "Otro nombre"}}),
		Headers: map[string]string{"Authorization": token}, ExpectedStatus: 200, ExpectedContent: []string{`"appName":"Otro nombre"`},
		NotExpectedContent: []string{secret},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := w.App(t)
			hubcore.ConfigureFromEnv(app, envMap(backupEnv(secret)))
			return app
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			var raw string
			if err := app.DB().NewQuery("SELECT value FROM _params WHERE id = 'settings'").Row(&raw); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(raw, "Otro nombre") {
				t.Fatalf("settings row not readable: %q", raw)
			}
			for _, v := range []string{secret, "fixture-key-id", "hub-backups-fixture", "backblazeb2.example"} {
				if strings.Contains(raw, v) {
					t.Errorf("_params persists env backup value %q", v)
				}
			}
			if b := app.Settings().Backups; !b.S3.Enabled || b.S3.Secret != secret || b.Cron != "30 1 * * *" {
				t.Errorf("env backups must stay applied in memory: enabled=%v cron=%q", b.S3.Enabled, b.Cron)
			}
		},
	}
	s.Test(t)
}

// After each backup: heartbeat to HUB_BACKUP_PING_URL (Healthchecks style,
// "/fail" on error) and a local marker the VM update timer checks.
func TestBackupHeartbeat(t *testing.T) {
	w := coretest.NewWorld(t, nil)
	const pingURL = "https://hc-ping.example/backup-check"
	type recorder struct{ urls []string }
	pinger := func(r *recorder, err error) func(context.Context, string) error {
		return func(_ context.Context, u string) error {
			r.urls = append(r.urls, u)
			return err
		}
	}

	t.Run("success pings and writes the marker outside the backup", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		r := &recorder{}
		hubcore.RegisterBackupHooks(app, envMap(map[string]string{"HUB_BACKUP_PING_URL": pingURL}), pinger(r, nil))
		before := time.Now().Add(-time.Second)
		for _, name := range []string{"first.zip", "second.zip"} {
			if err := app.CreateBackup(context.Background(), name); err != nil {
				t.Fatal(err)
			}
		}
		if len(r.urls) != 2 || r.urls[0] != pingURL || r.urls[1] != pingURL {
			t.Errorf("pings = %v", r.urls)
		}
		st, err := os.Stat(hubcore.BackupMarkerPath(app.DataDir()))
		if err != nil {
			t.Fatal(err)
		}
		if st.ModTime().Before(before) {
			t.Errorf("marker not refreshed: %v", st.ModTime())
		}
		zr, err := zip.OpenReader(filepath.Join(app.DataDir(), core.LocalBackupsDirName, "second.zip"))
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		marker := filepath.ToSlash(filepath.Dir(must(filepath.Rel(app.DataDir(), hubcore.BackupMarkerPath(app.DataDir())))))
		for _, f := range zr.File {
			if strings.HasPrefix(f.Name, marker) {
				t.Errorf("backup contains the marker: %s", f.Name)
			}
		}
	})

	t.Run("failure pings /fail and writes no marker", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		r := &recorder{}
		hubcore.RegisterBackupHooks(app, envMap(map[string]string{"HUB_BACKUP_PING_URL": pingURL + "/"}), pinger(r, nil))
		app.OnBackupCreate().BindFunc(func(*core.BackupEvent) error { return errors.New("bucket full") })
		if err := app.CreateBackup(context.Background(), "broken.zip"); err == nil {
			t.Fatal("want backup error")
		}
		if len(r.urls) != 1 || r.urls[0] != pingURL+"/fail" {
			t.Errorf("pings = %v", r.urls)
		}
		if _, err := os.Stat(hubcore.BackupMarkerPath(app.DataDir())); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("marker must not exist: %v", err)
		}
	})

	t.Run("no URL: no ping, marker still written", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		r := &recorder{}
		hubcore.RegisterBackupHooks(app, envMap(nil), pinger(r, nil))
		if err := app.CreateBackup(context.Background(), "quiet.zip"); err != nil {
			t.Fatal(err)
		}
		if len(r.urls) != 0 {
			t.Errorf("pings = %v", r.urls)
		}
		if _, err := os.Stat(hubcore.BackupMarkerPath(app.DataDir())); err != nil {
			t.Error(err)
		}
	})

	t.Run("a failed heartbeat does not fail the backup", func(t *testing.T) {
		app := w.App(t)
		defer app.Cleanup()
		r := &recorder{}
		hubcore.RegisterBackupHooks(app, envMap(map[string]string{"HUB_BACKUP_PING_URL": pingURL}), pinger(r, errors.New("timeout")))
		if err := app.CreateBackup(context.Background(), "ok.zip"); err != nil {
			t.Fatalf("backup must succeed: %v", err)
		}
		if len(r.urls) != 1 {
			t.Errorf("pings = %v", r.urls)
		}
	})
}

func must(s string, err error) string {
	if err != nil {
		panic(err)
	}
	return s
}
