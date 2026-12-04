// The IP allowlist and the API token; ingest is open, SDKs authenticate with DSN keys.

package server

import (
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/devforth/exceptic/internal/platform/config"
)

// ClientIP returns the address of the client that made the request.
//
// Behind a reverse proxy, RemoteAddr is the proxy. Only then the client comes
// from X-Forwarded-For: each proxy appends the address it received the request
// from, so the list is read from the right, skipping trusted proxies. The first
// untrusted address is the client. Entries to the left of it could have been
// written by the client itself, so they are never used.
func ClientIP(r *http.Request, trustedProxies config.Proxies) netip.Addr {
	remote := remoteAddr(r)

	// Cloudflare's edge sets CF-Connecting-IP itself, over what a visitor or a Worker sent.
	if fromCloudflare(remote, trustedProxies) {
		if address, ok := forwardedAddr(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); ok {
			return address
		}

		return remote
	}

	if !contains(trustedProxies.Networks, remote) {
		return remote
	}

	forwarded := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")

	// A proxy on this machine: only the entry it appended, the rightmost.
	if trustedProxies.Local {
		if address, ok := forwardedAddr(strings.TrimSpace(forwarded[len(forwarded)-1])); ok {
			return address
		}

		return remote
	}

	for index := len(forwarded) - 1; index >= 0; index-- {
		address, ok := forwardedAddr(strings.TrimSpace(forwarded[index]))

		if !ok {
			// A malformed entry: stop rather than trust anything to the left of it.
			return remote
		}

		if !contains(trustedProxies.Networks, address) {
			return address
		}
	}

	return remote
}

// forwardedAddr reads an X-Forwarded-For entry; some proxies add the port
// ("203.0.113.7:51234", "[2001:db8::1]:443") or brackets.
func forwardedAddr(entry string) (netip.Addr, bool) {
	if address, err := netip.ParseAddr(strings.Trim(entry, "[]")); err == nil {
		return comparable(address), true
	}

	if addressPort, err := netip.ParseAddrPort(entry); err == nil {
		return comparable(addressPort.Addr()), true
	}

	return netip.Addr{}, false
}

// comparable is an address as the configured networks hold it: IPv4 not
// mapped into IPv6, and no zone, which a prefix never contains.
func comparable(address netip.Addr) netip.Addr {
	return address.Unmap().WithZone("")
}

func remoteAddr(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)

	if err != nil {
		host = r.RemoteAddr
	}

	address, err := netip.ParseAddr(host)

	if err != nil {
		return netip.Addr{}
	}

	return comparable(address)
}

// FromTrustedProxy reports whether the request came directly from a trusted
// reverse proxy, so its X-Forwarded-* headers can be believed.
func FromTrustedProxy(r *http.Request, trustedProxies config.Proxies) bool {
	remote := remoteAddr(r)

	return contains(trustedProxies.Networks, remote) || fromCloudflare(remote, trustedProxies)
}

func fromCloudflare(remote netip.Addr, trustedProxies config.Proxies) bool {
	return trustedProxies.Cloudflare && contains(config.CloudflareNetworks, remote)
}

// IsHTTPS reports whether the client talks to us over HTTPS, directly or
// through a trusted proxy that says so.
func IsHTTPS(r *http.Request, trustedProxies config.Proxies) bool {
	if r.TLS != nil {
		return true
	}

	return FromTrustedProxy(r, trustedProxies) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// PublicURL is where clients reach this server: publicURL (PUBLIC_URL) when
// set, since SDKs and agents may use another address than the user's
// browser, otherwise the address of this request.
func PublicURL(r *http.Request, publicURL string, trustedProxies config.Proxies) *url.URL {
	if public, err := url.Parse(publicURL); err == nil && public.Host != "" {
		return &url.URL{Scheme: public.Scheme, Host: public.Host, Path: strings.TrimRight(public.Path, "/")}
	}

	scheme := "http"

	if IsHTTPS(r, trustedProxies) {
		scheme = "https"
	}

	return &url.URL{Scheme: scheme, Host: r.Host}
}

// ClientNetwork is what rate limits count a client as: its IPv4 address, or
// the /64 of an IPv6 one, since one host usually holds a whole /64.
func ClientNetwork(address netip.Addr) netip.Prefix {
	address = comparable(address)

	if address.Is4() {
		return netip.PrefixFrom(address, 32)
	}

	network, _ := address.Prefix(64)

	return network
}

// bypassWarned and untrustedWarned: each warning of warnBypassedProxy is logged once.
var bypassWarned, untrustedWarned atomic.Bool

// warnBypassedProxy warns once, trusting a proxy on this machine by default,
// of a request of the web app, the API or MCP that does not fit it. From the
// proxy's address without X-Forwarded-For: something reaches the port past the
// proxy, or the proxy does not set the header, so clients could write it.
// From any other address with the header: a proxy that is not trusted (in a
// container of its own, say), or a client writing it; it is ignored.
func warnBypassedProxy(logger *slog.Logger, r *http.Request, trustedProxies config.Proxies) {
	if !trustedProxies.Local {
		return
	}

	forwarded := r.Header.Get("X-Forwarded-For") != ""
	trusted := FromTrustedProxy(r, trustedProxies)

	if trusted && !forwarded && !bypassWarned.Swap(true) {
		logger.Warn("a request came from the proxy's address without X-Forwarded-For: something reaches the port past the proxy "+
			"(publish it on 127.0.0.1 only), or the proxy does not set X-Forwarded-For (set it, or TRUSTED_PROXIES=none)",
			"peer", remoteAddr(r), "path", r.URL.Path)
	}

	if !trusted && forwarded && !untrustedWarned.Swap(true) {
		logger.Warn("X-Forwarded-For ignored from an address that is not the proxy on this machine: if it is your proxy, set TRUSTED_PROXIES to its address",
			"peer", remoteAddr(r), "path", r.URL.Path)
	}
}

func contains(networks []netip.Prefix, address netip.Addr) bool {
	if !address.IsValid() {
		return false
	}

	for _, network := range networks {
		if network.Contains(address) {
			return true
		}
	}

	return false
}

// RequireAllowedIP rejects clients outside allowedIPs with 403, logging at
// debug level the address it saw. An empty list allows everyone.
func RequireAllowedIP(logger *slog.Logger, allowedIPs []netip.Prefix, trustedProxies config.Proxies, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		warnBypassedProxy(logger, r, trustedProxies)

		if len(allowedIPs) == 0 {
			next.ServeHTTP(w, r)

			return
		}

		if client := ClientIP(r, trustedProxies); !contains(allowedIPs, client) {
			logger.Debug("refused by ALLOWED_IPS", "client", client, "peer", remoteAddr(r), "path", r.URL.Path)
			JSONError(w, http.StatusForbidden, "access from this address is not allowed")

			return
		}

		next.ServeHTTP(w, r)
	})
}

// RequireToken accepts requests with "Authorization: Bearer <token>".
// With an empty token every request is rejected: the API stays closed until
// API_TOKEN is configured.
func RequireToken(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			JSONError(w, http.StatusUnauthorized, "API is disabled: set API_TOKEN")
			return
		}

		header := r.Header.Get("Authorization")

		const prefix = "Bearer "

		if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(header[len(prefix):])), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="exceptic"`)
			JSONError(w, http.StatusUnauthorized, "invalid or missing API token")

			return
		}

		next.ServeHTTP(w, r)
	})
}
