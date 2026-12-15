package ingress

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRewritingProxyPreservesIncrementalStreaming(t *testing.T) {
	wrap, err := New(testSecret, []string{"https://app.test"})
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	backend := httptest.NewServer(wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Consume the request body before responding, as a real
		// handler for this endpoint does, and check the proxy
		// forwarded it intact.
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "{}" {
			t.Errorf("backend received body=%q err=%v", body, err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: progress\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = fmt.Fprint(w, "event: result\ndata: {}\n\n")
	})))
	target, _ := url.Parse(backend.URL)
	edge := httptest.NewServer(&httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Header.Set(SecretHeader, testSecret)
			pr.Out.Header.Set(OriginHeader, "https://app.test")
			// Buffer the tiny request body. With a streamed body the
			// transport flushes headers first and copies the body
			// concurrently with the response; it can still be copying
			// (reading past the end to check for extra bytes) after
			// the response has completed and this server has closed
			// the original body, which aborts the connection
			// mid-stream. An in-memory body is written in one go
			// before the backend can respond, so no copy is in
			// flight when the stream completes.
			body, err := io.ReadAll(pr.Out.Body)
			if err != nil {
				t.Errorf("proxy reading request body: %v", err)
				body = nil
			}
			pr.Out.Body = io.NopCloser(bytes.NewReader(body))
			pr.Out.ContentLength = int64(len(body))
			pr.Out.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(body)), nil
			}
		},
		FlushInterval: -1,
	})
	// Release the handler before closing either server so teardown
	// never waits on a handler still blocked on release.
	defer func() {
		finish()
		edge.Close()
		backend.Close()
	}()
	client := edge.Client()
	// Bounded so a hung proxy fails, but not tight enough to expire while a
	// hosted runner shares four cores across the parallel gate groups.
	client.Timeout = 30 * time.Second
	response, err := client.Post(edge.URL+"/v1/projections/stochastic", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	first, err := reader.ReadString('\n')
	if err != nil || first != "event: progress\n" {
		t.Fatalf("progress was not delivered before computation completed: %q %v", first, err)
	}
	finish()
	rest, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(rest), "event: result\n") {
		t.Fatalf("stream did not complete: %s %v", rest, err)
	}
}
