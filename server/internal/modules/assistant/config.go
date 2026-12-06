package assistant

import (
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Configuration (docs/modules/core.md, environment variables).
const (
	envURL     = "HUB_ASSISTANT_URL"
	envTimeout = "HUB_ASSISTANT_TIMEOUT"

	// DefaultTimeout is the total time one proposal may take (CA-9).
	DefaultTimeout = 60 * time.Second
	minTimeout     = 5 * time.Second
	maxTimeout     = 10 * time.Minute
)

var osGetenv = os.Getenv

// Options configure the assistant.
type Options struct {
	// URL is the base URL of the llama.cpp server on the internal network
	// (e.g. http://assistant-llm:8080). Empty = assistant not available.
	// Only http, no credentials, query nor fragment: it is fixed by the
	// operator and never chosen by a user.
	URL string
	// Timeout is the total time of one proposal (0 = DefaultTimeout).
	Timeout time.Duration
	// Now is the clock (nil = time.Now): dates and usage limits.
	Now func() time.Time
}

// OptionsFromEnv reads HUB_ASSISTANT_URL and HUB_ASSISTANT_TIMEOUT
// (seconds, or a Go duration like "90s"). Errors name the variable, never
// its value.
func OptionsFromEnv(getenv func(string) string) (Options, error) {
	o := Options{URL: strings.TrimSpace(getenv(envURL))}
	if raw := strings.TrimSpace(getenv(envTimeout)); raw != "" {
		d, err := parseTimeout(raw)
		if err != nil {
			return Options{}, err
		}
		o.Timeout = d
	}
	return o, nil
}

func parseTimeout(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil {
		n, nerr := strconv.Atoi(raw)
		if nerr != nil {
			return 0, errors.New(envTimeout + " debe ser un número de segundos o una duración como 90s")
		}
		d = time.Duration(n) * time.Second
	}
	if d < minTimeout || d > maxTimeout {
		return 0, errors.New(envTimeout + " debe estar entre 5s y 10m")
	}
	return d, nil
}

// checkURL validates the engine base URL ("" is valid: not available) and
// returns it without a trailing slash.
func checkURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return "", errors.New(envURL + " no es una URL válida")
	case u.Scheme != "http":
		return "", errors.New(envURL + " solo admite http:// (red interna)")
	case u.User != nil:
		return "", errors.New(envURL + " no puede llevar credenciales")
	case u.Host == "" || u.Hostname() == "":
		return "", errors.New(envURL + " no lleva servidor")
	case u.RawQuery != "" || u.Fragment != "" || u.Opaque != "":
		return "", errors.New(envURL + " no puede llevar consulta ni fragmento")
	case u.Path != "" && u.Path != "/":
		return "", errors.New(envURL + " debe ser la URL base del servidor, sin ruta")
	}
	return "http://" + u.Host, nil
}
