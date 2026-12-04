package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/devforth/exceptic/internal/platform/config"
)

func networks(values ...string) []netip.Prefix {
	var result []netip.Prefix

	for _, value := range values {
		result = append(result, netip.MustParsePrefix(value))
	}

	return result
}

func TestClientIP(t *testing.T) {
	proxies := config.Proxies{Networks: networks("172.17.0.0/16")}
	testCases := []struct {
		name, remote, forwarded, want string
	}{
		{"direct", "203.0.113.7:5000", "", "203.0.113.7"},
		{"direct client cannot fake the header", "203.0.113.7:5000", "10.0.0.1", "203.0.113.7"},
		{"behind proxy", "172.17.0.1:5000", "198.51.100.4", "198.51.100.4"},
		{"spoofed entry left of the real client is ignored", "172.17.0.1:5000", "10.0.0.1, 198.51.100.4", "198.51.100.4"},
		{"chain of trusted proxies", "172.17.0.1:5000", "198.51.100.4, 172.17.0.9", "198.51.100.4"},
		{"proxy without header", "172.17.0.1:5000", "", "172.17.0.1"},
		{"malformed entry", "172.17.0.1:5000", "not-an-ip", "172.17.0.1"},
		{"ipv4-mapped ipv6", "[::ffff:203.0.113.7]:5000", "", "203.0.113.7"},
		{"entry with a port", "172.17.0.1:5000", "198.51.100.4:51234", "198.51.100.4"},
		{"ipv6 entry with a port", "172.17.0.1:5000", "[2001:db8::1]:443", "2001:db8::1"},
		{"ipv6 entry in brackets", "172.17.0.1:5000", "[2001:db8::1]", "2001:db8::1"},
		{"link-local peer loses its zone", "[fe80::1%eth0]:5000", "", "fe80::1"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.RemoteAddr = testCase.remote

			if testCase.forwarded != "" {
				request.Header.Set("X-Forwarded-For", testCase.forwarded)
			}

			if got := ClientIP(request, proxies); got.String() != testCase.want {
				t.Fatalf("got %s, want %s", got, testCase.want)
			}
		})
	}
}

// Behind Cloudflare (TRUSTED_PROXIES=cloudflare) the address is the
// CF-Connecting-IP its edge sets. X-Forwarded-For is never read from its
// networks: other accounts' Workers send from them with headers they choose.
func TestClientIPBehindCloudflare(t *testing.T) {
	proxies := config.Proxies{Networks: networks("10.0.0.5/32"), Cloudflare: true}
	testCases := []struct {
		name, remote, connecting, forwarded, want string
	}{
		{"through Cloudflare", "172.68.10.1:5000", "198.51.100.4", "198.51.100.4", "198.51.100.4"},
		{"through Cloudflare over IPv6", "[2a06:98c0:3600::103]:5000", "2001:db8::7", "2001:db8::7", "2001:db8::7"},
		{"a Worker of another account forging X-Forwarded-For", "[2a06:98c0:3600::103]:5000", "2a06:98c0:3600::103", "203.0.113.50, 2a06:98c0:3600::103", "2a06:98c0:3600::103"},
		{"a Worker's forged entry alone", "[2a06:98c0:3600::103]:5000", "2a06:98c0:3600::103", "203.0.113.50", "2a06:98c0:3600::103"},
		{"no CF-Connecting-IP", "172.68.10.1:5000", "", "198.51.100.4", "172.68.10.1"},
		{"straight to the server, past Cloudflare", "203.0.113.7:5000", "198.51.100.4", "198.51.100.4", "203.0.113.7"},
		{"another listed proxy reads X-Forwarded-For", "10.0.0.5:5000", "203.0.113.50", "198.51.100.4", "198.51.100.4"},
		{"and never skips a Cloudflare entry", "10.0.0.5:5000", "", "203.0.113.50, 104.16.0.1", "104.16.0.1"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.RemoteAddr = testCase.remote
			request.Header.Set("X-Forwarded-For", testCase.forwarded)

			if testCase.connecting != "" {
				request.Header.Set("CF-Connecting-IP", testCase.connecting)
			}

			if got := ClientIP(request, proxies); got.String() != testCase.want {
				t.Fatalf("got %s, want %s", got, testCase.want)
			}
		})
	}
}

// X-Forwarded-Proto is believed from Cloudflare's networks only with
// TRUSTED_PROXIES=cloudflare (its Flexible mode reaches the server over http).
func TestForwardedProtoBehindCloudflare(t *testing.T) {
	testCases := []struct {
		name, remote string
		cloudflare   bool
		wantHTTPS    bool
	}{
		{"from Cloudflare", "172.68.10.1:5000", true, true},
		{"from Cloudflare over IPv6", "[2a06:98c0:3600::103]:5000", true, true},
		{"from Cloudflare without the setting", "172.68.10.1:5000", false, false},
		{"from another address", "203.0.113.7:5000", true, false},
		{"from another listed proxy", "10.0.0.5:5000", false, true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			proxies := config.Proxies{Networks: networks("10.0.0.5/32"), Cloudflare: testCase.cloudflare}
			request := httptest.NewRequest(http.MethodPost, "http://monitor.example.com/", nil)
			request.RemoteAddr = testCase.remote
			request.Header.Set("X-Forwarded-Proto", "https")
			request.Header.Set("Origin", "http://monitor.example.com")

			wantScheme := map[bool]string{true: "https", false: "http"}[testCase.wantHTTPS]

			if got := IsHTTPS(request, proxies); got != testCase.wantHTTPS {
				t.Fatalf("IsHTTPS = %v, want %v", got, testCase.wantHTTPS)
			}

			if got := PublicURL(request, "", proxies).Scheme; got != wantScheme {
				t.Fatalf("PublicURL scheme = %s, want %s", got, wantScheme)
			}

			if got := SameOrigin(request, proxies); got == testCase.wantHTTPS {
				t.Fatalf("SameOrigin of an http Origin = %v over https %v", got, testCase.wantHTTPS)
			}
		})
	}
}

// A proxy on this machine (the default with an https PUBLIC_URL): only the
// entry it appended counts, so a client of a private network cannot pass off
// an address it wrote to the left of its own, nor a direct one any header.
func TestClientIPLocalProxy(t *testing.T) {
	proxies := config.Proxies{Networks: config.LocalNetworks(netip.MustParseAddr("172.17.0.1")), Local: true}
	testCases := []struct {
		name, remote, forwarded, want string
	}{
		{"behind the proxy", "172.17.0.1:5000", "198.51.100.4", "198.51.100.4"},
		{"a forged entry left of the real client", "172.17.0.1:5000", "127.0.0.1, 198.51.100.4", "198.51.100.4"},
		{"a private client forging a public address", "172.17.0.1:5000", "203.0.113.9, 192.168.1.50", "192.168.1.50"},
		{"a direct client from the internet", "203.0.113.7:5000", "10.0.0.1", "203.0.113.7"},
		{"another container on the network", "172.17.0.5:5000", "203.0.113.7", "172.17.0.5"},
		{"a host of the network", "192.168.1.50:5000", "203.0.113.7", "192.168.1.50"},
		{"the proxy without the header", "127.0.0.1:5000", "", "127.0.0.1"},
		{"a malformed entry", "172.17.0.1:5000", "not-an-ip", "172.17.0.1"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.RemoteAddr = testCase.remote

			if testCase.forwarded != "" {
				request.Header.Set("X-Forwarded-For", testCase.forwarded)
			}

			if got := ClientIP(request, proxies); got.String() != testCase.want {
				t.Fatalf("got %s, want %s", got, testCase.want)
			}
		})
	}
}

// The binary listens on every interface: outside the image only loopback is
// the proxy, so a client of the network that comes straight to the port keeps
// its own address whatever header it writes.
func TestClientIPLocalProxyOutsideTheImage(t *testing.T) {
	proxies := config.Proxies{Networks: config.LocalNetworks(netip.Addr{}), Local: true}

	for _, testCase := range []struct{ remote, want string }{
		{"127.0.0.1:5000", "198.51.100.4"},
		{"[::1]:5000", "198.51.100.4"},
		{"192.168.1.50:5000", "192.168.1.50"},
		{"10.8.0.2:5000", "10.8.0.2"},
	} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = testCase.remote
		request.Header.Set("X-Forwarded-For", "198.51.100.4")

		if got := ClientIP(request, proxies); got.String() != testCase.want {
			t.Errorf("from %s: got %s, want %s", testCase.remote, got, testCase.want)
		}
	}
}

// Trusting a local proxy by default, a request from a local address without
// X-Forwarded-For came past the proxy: warned once, a proxied one never.
func TestWarnBypassedProxy(t *testing.T) {
	var logs strings.Builder

	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := RequireAllowedIP(logger, nil, config.Proxies{Networks: config.LocalNetworks(netip.MustParseAddr("172.17.0.1")), Local: true}, ok)
	send := func(remote, forwarded string) {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/list_issues", nil)
		request.RemoteAddr = remote

		if forwarded != "" {
			request.Header.Set("X-Forwarded-For", forwarded)
		}

		handler.ServeHTTP(httptest.NewRecorder(), request)
	}

	for _, warned := range []*atomic.Bool{&bypassWarned, &untrustedWarned} {
		warned.Store(false)
		t.Cleanup(func() { warned.Store(false) })
	}

	send("172.17.0.1:5000", "198.51.100.4")
	send("172.17.0.5:5000", "")

	if logs.Len() != 0 {
		t.Fatalf("a proxied request or a plain one warned: %s", logs.String())
	}

	for range 2 {
		send("172.17.0.1:5000", "")
		send("172.17.0.5:5000", "198.51.100.4")
	}

	for _, warning := range []string{"without X-Forwarded-For", "X-Forwarded-For ignored"} {
		if count := strings.Count(logs.String(), warning); count != 1 {
			t.Errorf("%q warned %d times, want once: %s", warning, count, logs.String())
		}
	}
}

func TestClientNetwork(t *testing.T) {
	cases := map[string]string{
		"203.0.113.7":               "203.0.113.7/32",
		"::ffff:203.0.113.7":        "203.0.113.7/32",
		"2001:db8:1:2:aaaa::1":      "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb::2%eth0": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":           "2001:db8:1:3::/64",
	}

	for address, want := range cases {
		if got := ClientNetwork(netip.MustParseAddr(address)).String(); got != want {
			t.Errorf("%s: got %s, want %s", address, got, want)
		}
	}
}

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

func TestRequireAllowedIP(t *testing.T) {
	handler := RequireAllowedIP(slog.New(slog.DiscardHandler), networks("10.0.0.0/8", "fe80::/10", "172.17.0.1/32"), config.Proxies{Networks: networks("172.17.0.1/32")}, ok)
	testCases := []struct {
		remote, forwarded string
		want              int
	}{
		{"10.1.2.3:1", "", http.StatusOK},
		{"203.0.113.7:1", "", http.StatusForbidden},
		{"203.0.113.7:1", "10.1.2.3", http.StatusForbidden}, // untrusted sender faking the header
		{"172.17.0.1:1", "10.1.2.3", http.StatusOK},
		{"172.17.0.1:1", "203.0.113.7", http.StatusForbidden},
		{"[fe80::1%eth0]:1", "", http.StatusOK},
		{"not-an-address", "", http.StatusForbidden},
		{"172.17.0.1:1", "not-an-address", http.StatusOK}, // an unreadable entry falls back to the proxy itself
	}

	for _, testCase := range testCases {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = testCase.remote

		if testCase.forwarded != "" {
			request.Header.Set("X-Forwarded-For", testCase.forwarded)
		}

		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		if response.Code != testCase.want {
			t.Errorf("%s via %q: got %d, want %d", testCase.forwarded, testCase.remote, response.Code, testCase.want)
		}
	}

	unknown := httptest.NewRequest(http.MethodGet, "/", nil)
	unknown.RemoteAddr = "not-an-address"
	refused := httptest.NewRecorder()
	RequireAllowedIP(slog.New(slog.DiscardHandler), networks("0.0.0.0/0", "::/0"), config.Proxies{}, ok).ServeHTTP(refused, unknown)

	if refused.Code != http.StatusForbidden {
		t.Errorf("an address that cannot be read passed an allowlist of every address: %d", refused.Code)
	}

	unknown.Header.Set("X-Forwarded-For", "10.1.2.3")

	everyProxy := config.Proxies{Networks: networks("0.0.0.0/0", "::/0")}

	if FromTrustedProxy(unknown, everyProxy) || ClientIP(unknown, everyProxy).IsValid() {
		t.Error("an address that cannot be read was trusted as a proxy")
	}

	open := httptest.NewRecorder()
	RequireAllowedIP(slog.New(slog.DiscardHandler), nil, config.Proxies{}, ok).ServeHTTP(open, httptest.NewRequest(http.MethodGet, "/", nil))

	if open.Code != http.StatusOK {
		t.Fatal("an empty allowlist must allow everyone")
	}
}

func TestRequireToken(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"

	testCases := []struct {
		name, configured, header string
		want                     int
	}{
		{"valid", token, "Bearer " + token, http.StatusOK},
		{"lowercase scheme", token, "bearer " + token, http.StatusOK},
		{"wrong token", token, "Bearer nope", http.StatusUnauthorized},
		{"token prefix only", token, "Bearer " + token[:10], http.StatusUnauthorized},
		{"missing", token, "", http.StatusUnauthorized},
		{"basic auth", token, "Basic " + token, http.StatusUnauthorized},
		{"api disabled", "", "Bearer ", http.StatusUnauthorized},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)

			if testCase.header != "" {
				request.Header.Set("Authorization", testCase.header)
			}

			response := httptest.NewRecorder()
			RequireToken(testCase.configured, ok).ServeHTTP(response, request)

			if response.Code != testCase.want {
				t.Fatalf("got %d, want %d", response.Code, testCase.want)
			}
		})
	}
}

func TestSafeNext(t *testing.T) {
	for next, want := range map[string]string{
		"/logs?level=error":    "/logs?level=error",
		"":                     "/issues",
		"https://example.com/": "/issues",
		"//example.com/":       "/issues",
		"/\\example.com":       "/issues",
		// Browsers drop tabs and newlines and read a backslash as a slash.
		"/\t/example.com":  "/issues",
		"/\n/example.com":  "/issues",
		"/\t\\example.com": "/issues",
		"/issues?q=a b":    "/issues",
		"/issues?q=a%20b":  "/issues?q=a%20b",
	} {
		if got := SafeNext(next); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", next, got, want)
		}
	}
}
