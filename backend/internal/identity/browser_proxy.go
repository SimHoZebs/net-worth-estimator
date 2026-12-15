package identity

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/origin"
)

// maxBrowserProxyBody bounds request bodies buffered before proxying.
// It matches the auth service's own limit (Bun's maxRequestBodySize in
// auth/better-auth/src/server.ts): larger bodies are rejected upstream
// regardless, so failing them here with 413 loses nothing. Real auth
// payloads (credential JSON, OAuth forms, passkey assertions) are a
// few KiB at most.
const maxBrowserProxyBody = 64 << 10

// browserProviderHandlers exposes the same provider through configured browser
// aliases. The proxy never changes the issuer, signing keys, or identity store.
func (s *Service) browserProviderHandlers() map[string]http.Handler {
	handlers := map[string]http.Handler{}
	issuer, _ := url.Parse(s.config.Issuer)
	issuerOrigin := issuer.Scheme + "://" + issuer.Host
	cookiePrefix := browserCookieNamespace(s.config) + "provider_"
	for _, endpoint := range s.browsers {
		if endpoint.provider == issuerOrigin {
			continue
		}
		provider, _ := url.Parse(endpoint.provider)
		proxy := &httputil.ReverseProxy{
			Transport: s.client.Transport,
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.Out.URL.Path = strings.TrimPrefix(pr.In.URL.Path, prefix+"provider")
				pr.Out.URL.RawPath = strings.TrimPrefix(pr.In.URL.RawPath, prefix+"provider")
				pr.SetURL(issuer)
				pr.Out.Host = issuer.Host
				pr.SetXForwarded()
				pr.Out.Header.Set("X-Forwarded-Proto", provider.Scheme)
				pr.Out.Header.Del("Authorization")
				pr.Out.Header.Del("Cookie")
				for _, cookie := range pr.In.Cookies() {
					if name, found := strings.CutPrefix(cookie.Name, cookiePrefix); found && name != "" {
						pr.Out.AddCookie(&http.Cookie{Name: name, Value: cookie.Value})
					}
				}
				// The provider checks its canonical origin. Browser CSRF checks occur
				// before this rewrite, against the configured alias instead.
				if pr.In.Header.Get("Origin") == endpoint.provider {
					pr.Out.Header.Set("Origin", issuerOrigin)
				}
				if referer, err := url.Parse(pr.In.Header.Get("Referer")); err == nil && referer.Scheme+"://"+referer.Host == endpoint.provider {
					referer.Scheme, referer.Host = issuer.Scheme, issuer.Host
					pr.Out.Header.Set("Referer", referer.String())
				}
			},
			ModifyResponse: func(response *http.Response) error {
				cookies := response.Cookies()
				response.Header.Del("Set-Cookie")
				for _, cookie := range cookies {
					cookie.Name = cookiePrefix + cookie.Name
					cookie.Domain, cookie.Path = "", "/"
					cookie.Secure = provider.Scheme == "https"
					response.Header.Add("Set-Cookie", cookie.String())
				}
				if location := response.Header.Get("Location"); location != "" {
					response.Header.Set("Location", s.browserProviderURL(location, endpoint))
				}
				return nil
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
				failure(w, http.StatusBadGateway, "The account service is temporarily unavailable.")
			},
		}
		csrf := http.NewCrossOriginProtection()
		// endpoint.provider is already canonical via
		// canonicalBrowserOriginAllowingPrivateHTTP, which delegates to
		// origin.CanonicalOrigin. Re-canonicalize here so the CSRF guard
		// shares the single checker.
		canonicalProvider, err := origin.CanonicalOrigin(endpoint.provider)
		if err != nil {
			canonicalProvider = endpoint.provider
		}
		_ = csrf.AddTrustedOrigin(canonicalProvider)
		handlers[strings.ToLower(provider.Host)] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if origin := r.Header.Get("Origin"); origin != "" && !isSafeMethod(r.Method) {
				if !originMatchesEndpoint(origin, endpoint.provider) {
					failure(w, http.StatusForbidden, "The request origin does not match this account address.")
					return
				}
			}
			ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
			defer cancel()
			r = r.WithContext(ctx)
			if r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0 {
				// Buffer the body in memory before proxying. With a
				// streamed body the transport flushes headers first
				// and copies the body concurrently with the response,
				// so it can still be copying (reading past the end to
				// check for extra bytes) after the response completes
				// and this server closes the original body, aborting
				// the connection mid-response. An in-memory body is
				// written before the upstream can respond, so no copy
				// is in flight when the response completes.
				body, err := io.ReadAll(io.LimitReader(r.Body, maxBrowserProxyBody+1))
				if err != nil {
					failure(w, http.StatusBadRequest, "The request could not be read.")
					return
				}
				if len(body) > maxBrowserProxyBody {
					failure(w, http.StatusRequestEntityTooLarge, "The request body is too large.")
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
				r.ContentLength = int64(len(body))
				r.GetBody = func() (io.ReadCloser, error) {
					return io.NopCloser(bytes.NewReader(body)), nil
				}
				r.TransferEncoding = nil
			}
			csrf.Handler(proxy).ServeHTTP(w, r)
		})
	}
	return handlers
}

func (s *Service) serveBrowserProvider(w http.ResponseWriter, r *http.Request) {
	handler, ok := s.browserProviders[strings.ToLower(r.Host)]
	if !ok {
		http.NotFound(w, r)
		return
	}
	handler.ServeHTTP(w, r)
}
