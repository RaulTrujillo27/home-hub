package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/cron"

	"github.com/raultrujillo27/home-hub/server/internal/platform/safehttp"
)

const defaultBackupMaxKeep = 14

// backupStateDir holds hub files that must not travel inside backups.
const backupStateDir = ".hub_state"

// BackupMarkerPath is touched after every successful backup. The VM update
// timer only applies a new image when it is recent (deploy/README.md).
func BackupMarkerPath(dataDir string) string {
	return filepath.Join(dataDir, backupStateDir, "last_backup_ok")
}

// ApplyBackups configures automatic backups from the environment, in memory
// only (credentials never reach the database, see stripEnvSettings):
//   - HUB_BACKUP_CRON (UTC; empty disables auto backups) and HUB_BACKUP_MAX_KEEP;
//   - S3_* for the bucket: all or nothing; with none the copies stay in pb_data;
//   - HUB_BACKUP_PING_URL is only validated here (RegisterBackupHooks uses it).
//
// Errors name the variables, never their values.
func ApplyBackups(app core.App, getenv func(string) string) error {
	env := func(k string) string { return strings.TrimSpace(getenv(k)) }
	b := &app.Settings().Backups

	cronExpr := env("HUB_BACKUP_CRON")
	keep := defaultBackupMaxKeep
	if cronExpr != "" {
		if _, err := cron.NewSchedule(cronExpr); err != nil {
			return errors.New(`HUB_BACKUP_CRON no es una expresión cron válida (p. ej. "30 1 * * *", en UTC)`)
		}
		if v := env("HUB_BACKUP_MAX_KEEP"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1000 {
				return errors.New("HUB_BACKUP_MAX_KEEP debe ser un número entre 1 y 1000")
			}
			keep = n
		}
	}

	s3 := core.S3Config{}
	vars := []string{"S3_ENDPOINT", "S3_BUCKET", "S3_REGION", "S3_ACCESS_KEY", "S3_SECRET"}
	// S3_REGION alone (the template ships "auto") does not request S3.
	if env("S3_ENDPOINT") != "" || env("S3_BUCKET") != "" || env("S3_ACCESS_KEY") != "" || env("S3_SECRET") != "" {
		var missing []string
		for _, k := range vars {
			if env(k) == "" {
				missing = append(missing, k)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("configuración de copias de seguridad incompleta: faltan %s", strings.Join(missing, ", "))
		}
		if !isHTTPURL(env("S3_ENDPOINT")) {
			return errors.New("S3_ENDPOINT debe ser una URL https, p. ej. https://s3.eu-central-003.backblazeb2.com")
		}
		pathStyle := false
		if v := env("S3_FORCE_PATH_STYLE"); v != "" {
			var err error
			if pathStyle, err = strconv.ParseBool(v); err != nil {
				return errors.New("S3_FORCE_PATH_STYLE debe ser true o false")
			}
		}
		s3 = core.S3Config{
			Enabled: true, Endpoint: env("S3_ENDPOINT"), Bucket: env("S3_BUCKET"), Region: env("S3_REGION"),
			AccessKey: env("S3_ACCESS_KEY"), Secret: getenv("S3_SECRET"), ForcePathStyle: pathStyle,
		}
	}

	if v := env("HUB_BACKUP_PING_URL"); v != "" && !isHTTPURL(v) {
		return errors.New("HUB_BACKUP_PING_URL debe ser una URL https (la de ping de Healthchecks.io)")
	}

	b.Cron, b.CronMaxKeep, b.S3 = cronExpr, keep, s3
	switch {
	case cronExpr == "":
		app.Logger().Info("HUB_BACKUP_CRON vacío: no se hacen copias de seguridad automáticas")
	case !s3.Enabled:
		app.Logger().Warn("Copias automáticas sin S3: se guardan solo en el disco del servidor (pb_data/backups)")
	}
	return nil
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// RegisterBackupHooks, after each backup (automatic or manual):
//   - success: refreshes BackupMarkerPath and pings HUB_BACKUP_PING_URL;
//   - failure: pings HUB_BACKUP_PING_URL + "/fail" (Healthchecks.io), which
//     alerts at once; the missing daily ping alerts too.
//
// The marker directory is excluded from the backup itself. A failed ping is
// logged (without the URL, which identifies the check) and never fails the
// backup: the backup is already stored.
func RegisterBackupHooks(app core.App, getenv func(string) string, ping func(ctx context.Context, url string) error) {
	app.OnBackupCreate().BindFunc(func(e *core.BackupEvent) error {
		e.Exclude = append(e.Exclude, backupStateDir)
		err := e.Next()
		if err == nil {
			if mErr := touchBackupMarker(e.App.DataDir()); mErr != nil {
				return fmt.Errorf("copia creada, pero no se pudo actualizar la marca de copia correcta: %w", mErr)
			}
		}
		pingURL := strings.TrimSpace(getenv("HUB_BACKUP_PING_URL"))
		if pingURL == "" {
			return err
		}
		target := pingURL
		if err != nil {
			target = strings.TrimRight(pingURL, "/") + "/fail"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if pErr := ping(ctx, target); pErr != nil {
			e.App.Logger().Error("No se pudo avisar del resultado de la copia de seguridad a HUB_BACKUP_PING_URL",
				"backupOk", err == nil, "error", redactURLError(pErr).Error())
		}
		return err
	})
}

func touchBackupMarker(dataDir string) error {
	p := BackupMarkerPath(dataDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644)
}

// redactURLError drops the URL that net/http adds to transport errors.
func redactURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// safePing sends the heartbeat through safehttp (CLAUDE.md rule 7).
func safePing() func(ctx context.Context, url string) error {
	c := safehttp.New(safehttp.Options{Timeout: 10 * time.Second, MaxBytes: 4 << 10})
	return func(ctx context.Context, u string) error {
		_, err := c.Get(ctx, u)
		return err
	}
}
