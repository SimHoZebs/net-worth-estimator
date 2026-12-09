package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/groups"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	"github.com/simhozebs/net-worth-estimator/backend/internal/inbox"
	"github.com/simhozebs/net-worth-estimator/backend/internal/sharing"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

type resourceConfig struct {
	PolicyDB string
}

func resourceConfigFromEnv(getenv func(string) string) (resourceConfig, error) {
	c := resourceConfig{
		PolicyDB: getenv("NET_WORTH_ESTIMATOR_AUTHZ_DB"),
	}
	if c.PolicyDB == "" {
		return c, errors.New("AUTHZ_DB is required")
	}
	return c, nil
}

func resourceHandler(ctx context.Context, database *sqlite.Database, config resourceConfig, loginConfig identity.Config, apiConfig api.Config, syncMgr *syncManager) (http.Handler, func() error, error) {
	permissions, err := authorization.New(authorization.Config{
		Issuer: loginConfig.Issuer, Path: config.PolicyDB, GuestSubject: loginConfig.GuestSubject,
	})
	if err != nil {
		return nil, nil, err
	}
	apiConfig.CanWrite = identity.CanWrite
	apiConfig.Actor = identity.Subject
	// Social routes register on the per-user Huma router like every other
	// user route. Their handlers hold the application database because
	// groups and sharing cross users; identity.Wrap still enforces the
	// own-user permission checks and resource header, and each handler
	// re-checks membership or consent per call.
	apiConfig.Social = []api.SocialRegistrar{
		groups.New(database, loginConfig.Issuer, groups.Config{
			AllowedOrigins: apiConfig.AllowedOrigins,
			ReadOnly:       apiConfig.ReadOnly,
		}),
		sharing.New(database, loginConfig.Issuer, sharing.Config{
			AllowedOrigins: apiConfig.AllowedOrigins,
			ReadOnly:       apiConfig.ReadOnly,
		}),
		inbox.New(database, loginConfig.Issuer, inbox.Config{
			AllowedOrigins: apiConfig.AllowedOrigins,
			ReadOnly:       apiConfig.ReadOnly,
		}),
	}
	router, err := newUserRouter(database, userRouterConfig{
		Sync: syncMgr,
		API:  apiConfig,
	})
	if err != nil {
		permissions.Close()
		return nil, nil, err
	}
	loginConfig.Store = database
	loginConfig.ResolveAccess = userAccessResolver(database, loginConfig.Issuer, permissions.Resolve)
	loginConfig.RequireResourceHeader = true
	admin, err := adminImpersonator(database, permissions.Check, os.Getenv)
	if err != nil {
		permissions.Close()
		router.Close()
		return nil, nil, err
	}
	if admin != nil {
		loginConfig.Impersonate = admin
	}
	login, err := identity.New(ctx, loginConfig)
	if err != nil {
		router.Close()
		permissions.Close()
		return nil, nil, err
	}
	return login.Wrap(router), func() error { return errors.Join(login.Close(), router.Close(), permissions.Close()) }, nil
}

// The subject comes only from a verified identity grant. Casbin must authorize
// the derived resource before this boundary provisions any private state.
//
// Depends on user scope: the store keys financial rows by user ID, so
// this boundary provisions through EnsureUser keyed by the canonical
// user record via EnsureGroupUser (both derive from ActorKey, so one
// verified identity never splits). The guest follows the exact same path:
// it is an ordinary preprovisioned account, and provisioning happens only
// when Casbin grants at least one user action.
func userAccessResolver(database *sqlite.Database, issuer string, resolve func(context.Context, string) (authorization.Scope, error)) func(context.Context, string) (authorization.Scope, error) {
	return func(ctx context.Context, subject string) (authorization.Scope, error) {
		if subject == "" {
			return authorization.Scope{}, errors.New("authorization returned an unexpected user")
		}
		scope, err := resolve(ctx, subject)
		if err != nil {
			return authorization.Scope{}, err
		}
		expected := authorization.ResourceFor(issuer, subject)
		if scope.Resource != expected {
			return authorization.Scope{}, errors.New("authorization returned an unexpected user")
		}
		if scope.Allows(authorization.Read) || scope.Allows(authorization.Project) || scope.Allows(authorization.Write) {
			if _, err := database.EnsureGroupUser(issuer, subject); err != nil {
				return authorization.Scope{}, err
			}
			scoped, err := database.EnsureUser(authorization.ActorKey(issuer, subject), issuer, subject)
			if err != nil {
				return authorization.Scope{}, err
			}
			if err := scoped.InitializeModel(); err != nil {
				return authorization.Scope{}, err
			}
		}
		return scope, nil
	}
}

var userResource = regexp.MustCompile(`^users/[a-f0-9]{64}$`)

type userRouterConfig struct {
	// Sync assigns the per-user SimpleFIN runner. It must be configured for
	// every private user with a stored Bridge key.
	Sync *syncManager
	API  api.Config
}

// userRouter isolates each user's model, artifacts, presets, and sync
// state. Casbin decides permissions. This router selects only the authorized
// store. It replaces the retired backend/internal/plans package: the routing
// boundary now lives in the composition root and keys handlers by user
// resource, not by plan file.
type userRouter struct {
	mu       sync.Mutex
	database store.Database
	config   userRouterConfig
	public   http.Handler
	opened   map[string]http.Handler
	closed   bool
}

func newUserRouter(database store.Database, config userRouterConfig) (*userRouter, error) {
	if database == nil {
		return nil, errors.New("user routing requires the application database")
	}
	if config.Sync == nil {
		return nil, errors.New("user routing requires the SimpleFIN sync manager")
	}
	// Health and status probes do not access financial state. Social
	// operations stay off the public router: their preflight answers come
	// from the shared CORS middleware, which runs before routing.
	publicConfig := config.API
	publicConfig.SyncRunner = nil
	publicConfig.Social = nil
	return &userRouter{database: database, config: config, public: api.New(nil, publicConfig), opened: map[string]http.Handler{}}, nil
}

func (p *userRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Catalog logos are shared, curated bytes with no user scope. Route them
	// to the single public handler before requiring a verified scope so a
	// same-origin <img> works for every user.
	// Social preflight carries no session or verified scope, mirroring
	// the identity.Wrap exemption: the public router's CORS middleware
	// answers it before any operation runs.
	socialPreflight := r.Method == http.MethodOptions &&
		(identity.IsGroupRoute(r.URL.Path) || identity.IsSharingRoute(r.URL.Path) || identity.IsInboxRoute(r.URL.Path))
	if (r.URL.Path != "/v1" && !strings.HasPrefix(r.URL.Path, "/v1/")) ||
		identity.IsCatalogAssetRequest(r) || socialPreflight {
		p.public.ServeHTTP(w, r)
		return
	}
	scope, ok := identity.Scope(r.Context())
	if !ok || scope.Resource.ID == "" {
		http.Error(w, "User access has not been verified.", http.StatusForbidden)
		return
	}
	handler, err := p.handlerFor(scope.Resource)
	if err != nil {
		http.Error(w, "The selected user is temporarily unavailable.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set(identity.ResourceHeader, scope.Resource.ID)
	handler.ServeHTTP(w, r)
}

// storeUserID maps an authorized user resource to the store's user
// row ID. Every resource (users/<hash>) is owned by user:<hash>, including
// the preprovisioned guest.
func storeUserID(resourceID string) string {
	return "user:" + strings.TrimPrefix(resourceID, "users/")
}

func (p *userRouter) handlerFor(resource authorization.Resource) (http.Handler, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errors.New("user router is closed")
	}
	if !userResource.MatchString(resource.ID) {
		return nil, errors.New("invalid user resource")
	}
	if existing, ok := p.opened[resource.ID]; ok {
		return existing, nil
	}
	// Provisioning belongs to the verified authorization boundary, not routing.
	userID := storeUserID(resource.ID)
	scoped, err := p.database.User(userID)
	if err != nil {
		return nil, err
	}
	config := p.config.API
	config.ResourceID = resource.ID
	config.SyncRunner = p.config.Sync.RunnerFor(userID, scoped)
	// The global operator read-only kill switch stays in config.ReadOnly;
	// there is no per-identity forced read-only.
	handler := api.New(scoped, config)
	p.opened[resource.ID] = handler
	return handler, nil
}

// Close releases handler references. The caller owns the shared database.
func (p *userRouter) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.opened = map[string]http.Handler{}
	return nil
}
