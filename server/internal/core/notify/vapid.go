package notify

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"

	"github.com/pocketbase/pocketbase/core"
)

// VAPID identifies this server to the push services (RFC 8292). The private
// key lives only in memory: it is unexported and String/GoString omit it,
// so it never reaches logs, responses nor errors.
type VAPID struct {
	PublicKey string // base64url (no padding), uncompressed P-256 point
	Subject   string // mailto:… or https://…
	private   string // base64url (no padding), 32-byte scalar
}

func (v VAPID) String() string {
	return fmt.Sprintf("VAPID{PublicKey: %s, Subject: %s}", v.PublicKey, v.Subject)
}

// GoString keeps %#v from printing the private key.
func (v VAPID) GoString() string { return v.String() }

func decodeB64URL(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}

// LoadVAPID reads VAPID_PUBLIC_KEY, VAPID_PRIVATE_KEY and VAPID_SUBJECT
// (D14). Without keys it returns nil (push disabled; a subject alone, as in
// the .env template, does not request push). With only some of them, or an
// invalid one, it returns an error that names the variables, never their
// values.
func LoadVAPID(getenv func(string) string) (*VAPID, error) {
	env := func(k string) string { return strings.TrimSpace(getenv(k)) }
	pub, priv, subject := env("VAPID_PUBLIC_KEY"), env("VAPID_PRIVATE_KEY"), env("VAPID_SUBJECT")
	if pub == "" && priv == "" {
		return nil, nil
	}
	var missing []string
	for _, k := range []string{"VAPID_PUBLIC_KEY", "VAPID_PRIVATE_KEY", "VAPID_SUBJECT"} {
		if env(k) == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("configuración de avisos push incompleta: faltan %s (genera las claves con «hub vapid-keys»)", strings.Join(missing, ", "))
	}
	pubBytes, err := decodeB64URL(pub)
	if err != nil {
		return nil, errors.New("VAPID_PUBLIC_KEY no es una clave pública P-256 en base64url")
	}
	pk, err := ecdh.P256().NewPublicKey(pubBytes)
	if err != nil {
		return nil, errors.New("VAPID_PUBLIC_KEY no es una clave pública P-256 en base64url")
	}
	privBytes, err := decodeB64URL(priv)
	if err != nil || len(privBytes) != 32 {
		return nil, errors.New("VAPID_PRIVATE_KEY no es una clave privada P-256 en base64url")
	}
	sk, err := ecdh.P256().NewPrivateKey(privBytes)
	if err != nil {
		return nil, errors.New("VAPID_PRIVATE_KEY no es una clave privada P-256 en base64url")
	}
	if !sk.PublicKey().Equal(pk) {
		return nil, errors.New("VAPID_PUBLIC_KEY no corresponde a VAPID_PRIVATE_KEY: genera las dos juntas con «hub vapid-keys»")
	}
	if !validSubject(subject) {
		return nil, errors.New("VAPID_SUBJECT debe ser mailto:<tu email> o una URL https (Apple rechaza los no válidos)")
	}
	return &VAPID{
		PublicKey: base64.RawURLEncoding.EncodeToString(pubBytes),
		Subject:   subject,
		private:   base64.RawURLEncoding.EncodeToString(privBytes),
	}, nil
}

func validSubject(s string) bool {
	if rest, ok := strings.CutPrefix(s, "mailto:"); ok {
		a, err := mail.ParseAddress(rest)
		return err == nil && a.Address == rest && strings.Contains(rest[strings.LastIndex(rest, "@")+1:], ".")
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// applyVAPID loads the keys and enables or disables push accordingly.
func applyVAPID(app core.App, getenv func(string) string, logger *slog.Logger) error {
	v, err := LoadVAPID(getenv)
	if err != nil {
		return err
	}
	Configure(app, v)
	if v == nil {
		logger.Info("Sin claves VAPID: los avisos push están desactivados (genéralas con «hub vapid-keys»)")
		return nil
	}
	logger.Info("Avisos push activados")
	return nil
}

// ConfigureFromEnv applies VAPID_* when the server starts: push stays
// disabled without keys and an incomplete or invalid configuration stops the
// server with a Spanish message naming the variable. Call it once from the
// core's ConfigureFromEnv.
func ConfigureFromEnv(app core.App, getenv func(string) string) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := applyVAPID(se.App, getenv, se.App.Logger()); err != nil {
			return err
		}
		return se.Next()
	})
}

// WriteVAPIDKeys writes a new key pair as .env lines (`hub vapid-keys`). The
// caller prints it to stdout only.
func WriteVAPIDKeys(w io.Writer) error {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n",
		base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(k.Bytes()))
	return err
}
