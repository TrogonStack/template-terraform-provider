package provider

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestConfiguredTransportDoesNotForwardCredentialsOnRedirect(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(strconv.Itoa(status)+"/"+method, func(t *testing.T) {
				testConfiguredRedirect(t, status, method)
			})
		}
	}
}

func testConfiguredRedirect(t *testing.T, status int, method string) {
	t.Helper()
	for _, consumerGuard := range []bool{false, true} {
		name := "configured client"
		if consumerGuard {
			name = "consumer also rejects redirects"
		}
		t.Run(name, func(t *testing.T) {
			configured := configureProvider(t)
			if configured.Diagnostics.HasError() {
				t.Fatal("provider configuration failed")
			}
			shared, ok := configured.ResourceData.(*http.Client)
			if !ok {
				t.Fatal("provider did not return its HTTP client")
			}
			client := *shared
			if consumerGuard {
				client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
			}
			var sourceCalls, forwarded atomic.Int32
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				forwarded.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(destination.Close)
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sourceCalls.Add(1)
				http.Redirect(w, r, destination.URL, status)
			}))
			t.Cleanup(source.Close)
			req, err := http.NewRequestWithContext(t.Context(), method, source.URL, strings.NewReader("fixture-credential"))
			if err != nil {
				t.Fatal("could not prepare fixture request")
			}
			req.Header.Set("Authorization", "Bearer fixture-credential")
			req.Header.Set("Cookie", "SID=fixture-session")
			response, err := client.Do(req)
			if err != nil {
				t.Fatalf("fixture request failed: %v", err)
			}
			defer func() { _ = response.Body.Close() }()
			if sourceCalls.Load() != 1 || forwarded.Load() != 0 || response.StatusCode != status {
				t.Fatalf("configured provider transport followed a credential-bearing redirect: source=%d destination=%d status=%d", sourceCalls.Load(), forwarded.Load(), response.StatusCode)
			}
		})
	}
}
