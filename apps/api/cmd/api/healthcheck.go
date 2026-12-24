package main

import (
	"fmt"
	"net/http"
	"time"
)

// healthcheckCommand is the argument that makes the binary probe a running server instead of
// starting one. The runtime image is distroless (no shell, curl or wget), so the container
// healthcheck runs the API binary itself: `/app/api healthcheck`.
const healthcheckCommand = "healthcheck"

// healthcheckTimeout bounds one probe, so a hung server fails the check instead of blocking it.
const healthcheckTimeout = 2 * time.Second

// healthURL returns the local health endpoint for the configured port.
func healthURL(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/health", port)
}

// checkHealth requests url once and returns an error unless it answers 200.
func checkHealth(client *http.Client, url string) error {
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("health request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health returned status %d", resp.StatusCode)
	}
	return nil
}
