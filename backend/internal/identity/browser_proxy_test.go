package identity

import (
	"context"
	"fmt"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProviderAliasIsolatesCookiesAndPreservesIssuerTransport(t *testing.T) {
	p := newIDP(t)
	var calls int
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		issuer, _ := url.Parse(p.server.URL)
		if r.Host != issuer.Host || r.URL.Path != "/api/login" || r.URL.Query().Get("probe") != "1" || r.Header.Get("Origin") != p.server.URL {
			t.Errorf("unexpected provider request: host=%s path=%s origin=%s", r.Host, r.URL.String(), r.Header.Get("Origin"))
		}
		if cookie := r.Header.Get("Cookie"); cookie != "provider_session=production" {
			t.Errorf("unexpected provider cookies (%d bytes)", len(cookie))
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("browser authorization header reached the provider")
		}
		http.SetCookie(w, &http.Cookie{Name: "provider_session", Value: "new-production", HttpOnly: true, Path: "/", SameSite: http.SameSiteLaxMode})
		http.SetCookie(w, &http.Cookie{Name: "language", Value: "en", Path: "/"})
		w.Header().Set("Location", p.server.URL+"/account")
		w.WriteHeader(302)
	}))
	defer provider.Close()
	s := newService(t, p, filepath.Join(t.TempDir(), "sessions.db"), multipleBrowsers(p))
	s.client.Transport = &issuerTransport{base: http.DefaultTransport, issuer: mustURL(t, p.server.URL), internal: mustURL(t, provider.URL)}
	s.browserProviders = s.browserProviderHandlers()
	h := s.Wrap(http.NotFoundHandler())
	namespace := browserCookieNamespace(s.config) + "provider_"
	cookies := []*http.Cookie{
		{Name: "provider_session", Value: "dev-session"},
		{Name: "__Host-waypoint_session", Value: "dev-app"},
		{Name: namespace + "provider_session", Value: "production"},
	}
	w := browserRequest(h, "POST", tailProvider, prefix+"provider/api/login?probe=1", cookies,
		map[string]string{"Origin": tailProvider, "Authorization": "Bearer untrusted"})
	if w.Code != 302 || w.Header().Get("Location") != tailProvider+"/account" || calls != 1 {
		t.Fatalf("proxy=%d location=%s calls=%d body=%s", w.Code, w.Header().Get("Location"), calls, w.Body.String())
	}
	for _, cookie := range w.Result().Cookies() {
		if !strings.HasPrefix(cookie.Name, namespace) || !cookie.Secure || cookie.Domain != "" || cookie.Path != "/" {
			t.Fatalf("unsafe provider cookie: %s", cookie)
		}
	}
	if len(w.Result().Cookies()) != 2 {
		t.Fatal("provider session/language cookies were lost or branding caches escaped")
	}
	var headerBytes int
	for name, values := range w.Header() {
		for _, value := range values {
			headerBytes += len(name) + len(value) + 4
		}
	}
	if headerBytes > 1024 {
		t.Fatalf("provider headers still contain presentation payloads: %d bytes", headerBytes)
	}
	w = browserRequest(h, "POST", tailProvider, prefix+"provider/api/login", cookies, map[string]string{"Origin": "https://node.tail.test:8000"})
	if w.Code != 403 || calls != 1 {
		t.Fatal("sibling-port origin reached the provider")
	}
	w = browserRequest(h, "GET", lanApp, prefix+"provider/api/login", nil, nil)
	if w.Code != 404 || calls != 1 {
		t.Fatal("app host exposed the provider proxy")
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestProviderProxyDoesNotFollowUpstreamRedirects(t *testing.T) {
	// Redirects belong to the browser. The server must not fetch arbitrary
	// destinations from an upstream Location header.
	var redirected bool
	sink := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected = true }))
	defer sink.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, sink.URL, 302) }))
	defer upstream.Close()
	s := &Service{config: Config{Issuer: upstream.URL, ClientID: "waypoint"}, client: &http.Client{Transport: http.DefaultTransport}, browsers: map[string]browserEndpoint{"app.test": {app: lanApp, provider: tailProvider}}}
	s.browserProviders = s.browserProviderHandlers()
	w := browserRequest(http.HandlerFunc(s.serveBrowserProvider), "GET", tailProvider, prefix+"provider/test", nil, nil)
	if w.Code != 302 || redirected {
		t.Fatal("proxy followed a redirect")
	}
}

func TestBrowserProviderProxyHasNoApplicationSession(t *testing.T) {
	p := newIDP(t)
	s := newService(t, p, filepath.Join(t.TempDir(), "sessions.db"), multipleBrowsers(p))
	h := s.Wrap(http.NotFoundHandler())
	w := browserRequest(h, "GET", tailProvider, prefix+"provider/.well-known/openid-configuration", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), p.server.URL) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("discovery proxy=%d %s", w.Code, w.Body.String())
	}
	var count int
	if err := s.store.(*sqlite.Database).SQL().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM sessions").Scan(&count); err != nil || count != 0 {
		t.Fatal("provider proxy created an application session")
	}
	_, _ = io.Copy(io.Discard, w.Result().Body)
}

type providerTransportFunc func(*http.Request) (*http.Response, error)

func (f providerTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stallFinalReadTransport wraps outbound request bodies so every read
// after the first waits for release, then signals through done. It
// holds the transport between its body copies while the test drives
// the upstream response, reproducing the scheduling stall that used
// to abort proxied responses mid-stream.
type stallFinalReadTransport struct {
	base    http.RoundTripper
	release <-chan struct{}
	done    chan struct{}
}

func (transport stallFinalReadTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil && r.Body != http.NoBody {
		r = r.Clone(r.Context())
		r.Body = &stallFinalReadBody{ReadCloser: r.Body, release: transport.release, done: transport.done}
	}
	return transport.base.RoundTrip(r)
}

type stallFinalReadBody struct {
	io.ReadCloser
	reads   atomic.Int32
	release <-chan struct{}
	done    chan struct{}
	once    sync.Once
}

func (body *stallFinalReadBody) Read(p []byte) (int, error) {
	if body.reads.Add(1) > 1 {
		<-body.release
	}
	n, err := body.ReadCloser.Read(p)
	if body.reads.Load() > 1 {
		body.once.Do(func() { close(body.done) })
	}
	return n, err
}

func TestProviderProxyBuffersRequestBody(t *testing.T) {
	providerHost := mustURL(t, tailProvider).Host
	newProxyServer := func(t *testing.T, upstreamURL string, transport http.RoundTripper) *httptest.Server {
		t.Helper()
		s := &Service{
			config:   Config{Issuer: upstreamURL, ClientID: "waypoint"},
			client:   &http.Client{Transport: transport},
			browsers: map[string]browserEndpoint{"app.test": {app: lanApp, provider: tailProvider}},
		}
		s.browserProviders = s.browserProviderHandlers()
		backend := httptest.NewServer(http.HandlerFunc(s.serveBrowserProvider))
		t.Cleanup(backend.Close)
		return backend
	}
	post := func(t *testing.T, backend *httptest.Server, body string) *http.Request {
		t.Helper()
		r, err := http.NewRequest("POST", backend.URL+prefix+"provider/api/auth/sign-in/username", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Host = providerHost
		r.Header.Set("Origin", tailProvider)
		r.Header.Set("Content-Type", "application/json")
		return r
	}

	t.Run("early upstream response completes while transport finishes the body", func(t *testing.T) {
		finalRelease := make(chan struct{})
		var finalOnce sync.Once
		closeFinal := func() { finalOnce.Do(func() { close(finalRelease) }) }
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Responds on headers alone, like the real auth
			// service's early rejections, without reading the body.
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "first\n")
			w.(http.Flusher).Flush()
			<-finalRelease
			_, _ = io.WriteString(w, "second\n")
		}))
		defer upstream.Close()
		defer closeFinal()
		discardRelease := make(chan struct{})
		discardDone := make(chan struct{})
		transport := stallFinalReadTransport{base: http.DefaultTransport, release: discardRelease, done: discardDone}
		backend := newProxyServer(t, upstream.URL, transport)
		client := backend.Client()
		client.Timeout = 15 * time.Second

		type result struct {
			body string
			err  error
		}
		resultCh := make(chan result, 1)
		firstCh := make(chan struct{}, 1)
		request := post(t, backend, "{}")
		go func() {
			resp, err := client.Do(request)
			if err != nil {
				resultCh <- result{"", err}
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				b, _ := io.ReadAll(resp.Body)
				resultCh <- result{string(b), fmt.Errorf("status %d", resp.StatusCode)}
				return
			}
			reader := resp.Body
			buf := make([]byte, len("first\n"))
			if _, err := io.ReadFull(reader, buf); err != nil {
				resultCh <- result{"", err}
				return
			}
			firstCh <- struct{}{}
			rest, err := io.ReadAll(reader)
			resultCh <- result{string(buf) + string(rest), err}
		}()

		// With a streamed body the upstream can answer before the
		// transport finishes copying it. Let the first chunk through
		// (which makes this server close the original body), then
		// let the transport's trailing body read run: it must not
		// abort the still-streaming response. A buffered body is
		// written before the upstream can respond at all (the
		// timeout path), which is equally safe.
		select {
		case <-firstCh:
		case <-time.After(200 * time.Millisecond):
		}
		close(discardRelease)
		select {
		case <-discardDone:
		case <-time.After(10 * time.Second):
			t.Fatal("transport never finished reading the request body")
		}
		// Give any transport error path time to act before the
		// upstream sends the rest of the response.
		time.Sleep(50 * time.Millisecond)
		closeFinal()
		select {
		case got := <-resultCh:
			if got.err != nil || got.body != "first\nsecond\n" {
				t.Fatalf("proxied response aborted: body=%q err=%v", got.body, got.err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("proxied response never completed")
		}
	})

	t.Run("body over the cap is rejected before the upstream", func(t *testing.T) {
		var calls atomic.Int32
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusOK)
		}))
		defer upstream.Close()
		backend := newProxyServer(t, upstream.URL, http.DefaultTransport)
		resp, err := backend.Client().Do(post(t, backend, strings.Repeat("x", maxBrowserProxyBody+1)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge || calls.Load() != 0 {
			t.Fatalf("oversized=%d upstream calls=%d", resp.StatusCode, calls.Load())
		}
	})

	t.Run("small body is forwarded intact", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("upstream read body: %v", err)
				return
			}
			_, _ = w.Write(body)
		}))
		defer upstream.Close()
		backend := newProxyServer(t, upstream.URL, http.DefaultTransport)
		resp, err := backend.Client().Do(post(t, backend, `{"username":"sam"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK || string(body) != `{"username":"sam"}` {
			t.Fatalf("forwarded=%d %q err=%v", resp.StatusCode, body, err)
		}
	})
}

func TestProviderProxyBoundsRequestsAndCancelsHangingUpstreams(t *testing.T) {
	p := newIDP(t)
	s := newService(t, p, filepath.Join(t.TempDir(), "sessions.db"), multipleBrowsers(p))
	s.client.Transport = providerTransportFunc(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > time.Minute {
			t.Error("provider request has no bounded deadline")
		}
		return nil, context.DeadlineExceeded
	})
	s.browserProviders = s.browserProviderHandlers()
	w := browserRequest(http.HandlerFunc(s.serveBrowserProvider), "GET", tailProvider, prefix+"provider/test", nil, nil)
	if w.Code != 502 {
		t.Fatalf("provider deadline=%d", w.Code)
	}
	s.client.Transport = providerTransportFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	s.browserProviders = s.browserProviderHandlers()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	r := httptest.NewRequest("GET", tailProvider+prefix+"provider/test", nil).WithContext(ctx)
	w = httptest.NewRecorder()
	start := time.Now()
	s.serveBrowserProvider(w, r)
	if w.Code != 502 || time.Since(start) > time.Second {
		t.Fatal("hanging provider did not observe the request deadline")
	}
}
