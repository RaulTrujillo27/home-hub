package main

import (
	"fmt"
	"net/http"
	"time"
)

// defaultHealthURL is the hub inside its own container (deploy/Dockerfile).
const defaultHealthURL = "http://127.0.0.1:8090/api/health"

// healthcheckURL returns the URL of `hub healthcheck [url]`.
func healthcheckURL(args []string) string {
	if len(args) > 2 && args[2] != "" {
		return args[2]
	}
	return defaultHealthURL
}

// healthcheck backs the Docker HEALTHCHECK (the image has no shell or curl):
// the timezone database must be available and the local API must answer 200.
// It only calls the hub itself, never an external URL, so it does not need
// safehttp (which rejects loopback on purpose).
func healthcheck(url string) error {
	if _, err := time.LoadLocation("Europe/Madrid"); err != nil {
		return fmt.Errorf("zonas horarias no disponibles: %w", err)
	}
	c := &http.Client{Timeout: 5 * time.Second}
	res, err := c.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("estado %d", res.StatusCode)
	}
	return nil
}
