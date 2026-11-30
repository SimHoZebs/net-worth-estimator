// Package identity owns provider-independent OIDC login and application sessions.
package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"net/url"
	"strings"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
)

type Config struct {
	Provider, Issuer, InternalURL, ClientID, ClientSecret string
	PublicURL, AccountURL                                 string
	// GuestSubject is the normal immutable provider subject used for anonymous
	// requests. It is an ordinary preprovisioned account with the same
	// users/<64hex> data path. Casbin owns its persistent assignment.
	// It must be configured; there is no literal fallback.
	GuestSubject string
	// Store is the application-owned identity storage. The composition root
	// provides the adapter.
	Store                 store.IdentityStore
	Lifetime              time.Duration
	RecheckInterval       time.Duration
	ResolveAccess         func(context.Context, string) (authorization.Scope, error)
	RequireResourceHeader bool
	// Impersonate, when non-nil, names an optional admin observation branch.
	// It receives the verified principal and the raw Waypoint-Resource
	// header; returning handled with an error rejects the request, and
	// returning handled with a synthesized principal and scope makes the
	// rest of the boundary treat the caller as that scope's user. Returning
	// handled=false falls through to the standard own-resource resolution.
	// Unset disables the branch entirely; the composition root sets it only
	// when NET_WORTH_ESTIMATOR_ADMIN_SUBJECT is configured.
	Impersonate func(ctx context.Context, p Principal, resourceHeader string) (Principal, authorization.Scope, bool, error)
	// AllowPrivateHTTP opts into plain-HTTP app and issuer origins. The
	// operator owns the network boundary and must expose plain HTTP only on
	// a trusted LAN.
	AllowPrivateHTTP bool
	// BrowserOrigins maps additional app origins to browser-facing provider origins.
	// Issuer and InternalURL remain the server-side identity and transport boundary.
	BrowserOrigins map[string]string
}

// FromEnv keeps identity configuration separate from financial-server settings.
func FromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		Provider:     getenv("NET_WORTH_ESTIMATOR_AUTH_PROVIDER"),
		Issuer:       getenv("NET_WORTH_ESTIMATOR_AUTH_ISSUER"),
		InternalURL:  getenv("NET_WORTH_ESTIMATOR_AUTH_INTERNAL_URL"),
		ClientID:     getenv("NET_WORTH_ESTIMATOR_AUTH_CLIENT_ID"),
		ClientSecret: getenv("NET_WORTH_ESTIMATOR_AUTH_CLIENT_SECRET"),
		PublicURL:    getenv("NET_WORTH_ESTIMATOR_PUBLIC_URL"),
		AccountURL:   getenv("NET_WORTH_ESTIMATOR_AUTH_ACCOUNT_URL"),
		GuestSubject: getenv("NET_WORTH_ESTIMATOR_GUEST_SUBJECT"),
		Lifetime:     7 * 24 * time.Hour, RecheckInterval: 30 * time.Second,
		RequireResourceHeader: true,
		AllowPrivateHTTP:      authorization.AllowPrivateHTTP(getenv),
	}
	if c.Provider == "" {
		c.Provider = "better-auth"
	}
	if c.Provider == "" || c.Provider != strings.TrimSpace(c.Provider) || strings.ContainsRune(c.Provider, '\x00') {
		return c, fmt.Errorf("AUTH_PROVIDER must be a non-empty, trimmed label without NUL characters")
	}
	if v := getenv("NET_WORTH_ESTIMATOR_AUTH_SESSION_LIFETIME"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return c, fmt.Errorf("AUTH_SESSION_LIFETIME must be a positive Go duration")
		}
		c.Lifetime = d
	}
	if v := getenv("NET_WORTH_ESTIMATOR_AUTH_RECHECK_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second || d > 5*time.Minute {
			return c, fmt.Errorf("AUTH_RECHECK_INTERVAL must be between 1s and 5m")
		}
		c.RecheckInterval = d
	}
	for _, field := range []struct {
		name, value string
		origin      bool
	}{
		{"AUTH_ISSUER", c.Issuer, false}, {"PUBLIC_URL", c.PublicURL, true},
	} {
		if err := validateURL(field.value, field.origin, c.AllowPrivateHTTP); err != nil {
			return c, fmt.Errorf("%s: %w", field.name, err)
		}
		u, _ := url.Parse(field.value)
		if u.Scheme == "http" && !authorization.IsLoopbackHost(u.Hostname()) && !c.AllowPrivateHTTP {
			return c, fmt.Errorf("%s requires HTTPS outside loopback (set NET_WORTH_ESTIMATOR_ALLOW_PRIVATE_HTTP=1 to allow plain HTTP on a trusted LAN)", field.name)
		}
	}
	if c.InternalURL != "" {
		if err := validateURL(c.InternalURL, false, c.AllowPrivateHTTP); err != nil {
			return c, fmt.Errorf("AUTH_INTERNAL_URL: %w", err)
		}
		u, _ := url.Parse(c.InternalURL)
		if u.Path != "" && u.Path != "/" {
			return c, fmt.Errorf("AUTH_INTERNAL_URL must not contain a path")
		}
	}
	if c.ClientID == "" || c.ClientSecret == "" {
		return c, fmt.Errorf("AUTH_CLIENT_ID and AUTH_CLIENT_SECRET are required")
	}
	if c.GuestSubject == "" || c.GuestSubject != strings.TrimSpace(c.GuestSubject) || strings.Contains(c.GuestSubject, "\x00") || strings.Contains(c.GuestSubject, "/") {
		return c, fmt.Errorf("GUEST_SUBJECT must be one verified OIDC subject")
	}
	if c.AccountURL != "" {
		a, err := url.Parse(c.AccountURL)
		i, _ := url.Parse(c.Issuer)
		if err != nil || a.Scheme != i.Scheme || a.Host != i.Host || a.User != nil || a.Fragment != "" {
			return c, fmt.Errorf("AUTH_ACCOUNT_URL must use the issuer origin")
		}
	}
	if raw := getenv("NET_WORTH_ESTIMATOR_AUTH_BROWSER_ORIGINS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.BrowserOrigins); err != nil || c.BrowserOrigins == nil {
			return c, fmt.Errorf("AUTH_BROWSER_ORIGINS must be a JSON object mapping app origins to provider origins")
		}
	}
	if _, err := browserEndpoints(c); err != nil {
		return c, err
	}
	return c, nil
}

func validateURL(raw string, origin bool, allowPrivateHTTP bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("expected an absolute HTTP/S URL without credentials, query, or fragment")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("expected HTTP or HTTPS")
	}
	if origin && u.Path != "" && u.Path != "/" {
		return fmt.Errorf("expected an origin without a path")
	}
	if origin && u.Scheme == "http" && !authorization.IsLoopbackHost(u.Hostname()) && !allowPrivateHTTP {
		return fmt.Errorf("HTTP is restricted to loopback without the private-LAN flag; use HTTPS or set NET_WORTH_ESTIMATOR_ALLOW_PRIVATE_HTTP=1 for plain HTTP on a trusted LAN")
	}
	return nil
}
