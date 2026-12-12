package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/gmail"
)

var frontendPathPattern = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)+$`)

// gmailFrontendBaseURL composes the frontend return address for the Gmail
// OAuth callback from the public origin plus the optional mount path
// (NET_WORTH_ESTIMATOR_FRONTEND_PATH, paired with the frontend build's
// FRONTEND_BASEPATH). Trailing slashes are trimmed; the result must be
// empty or a slash-led sequence of URL-safe segments.
func gmailFrontendBaseURL(publicURL, frontendPath string) (string, error) {
	path := strings.TrimRight(frontendPath, "/")
	if path != "" && !frontendPathPattern.MatchString(path) {
		return "", fmt.Errorf("NET_WORTH_ESTIMATOR_FRONTEND_PATH must be empty or a slash-led path of URL-safe segments: %q", frontendPath)
	}
	return strings.TrimRight(publicURL, "/") + path, nil
}

// configureGmail builds the Gmail OAuth service from the environment. Empty
// client credentials leave the service unconfigured: consent endpoints
// report 503 and the integrations list shows Gmail disconnected, so a
// deployment without Google verification never starts a consent flow.
// Production needs a verified OAuth client (the Gmail connection gates production on
// provider verification/privacy review, not on this change). frontendBaseURL is the
// composed return address from gmailFrontendBaseURL, shared with the API config so
// the service's non-empty gate and the callback redirect cannot drift apart.
func configureGmail(frontendBaseURL string) *gmail.Service {
	return gmail.New(gmail.Config{
		ClientID:        os.Getenv("NET_WORTH_ESTIMATOR_GMAIL_CLIENT_ID"),
		ClientSecret:    os.Getenv("NET_WORTH_ESTIMATOR_GMAIL_CLIENT_SECRET"),
		RedirectURL:     os.Getenv("NET_WORTH_ESTIMATOR_GMAIL_REDIRECT_URL"),
		FrontendBaseURL: frontendBaseURL,
	})
}
