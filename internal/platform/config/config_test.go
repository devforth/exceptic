package config

import (
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestLoadDefaults(t *testing.T) {
	config, err := loadFrom(env(nil))

	if err != nil {
		t.Fatal(err)
	}

	if config.Port != DefaultPort || config.DataDir != DefaultDataDir || config.LogLevel != DefaultLogLevel || config.APIToken != "" || config.AllowedIPs != nil ||
		config.RateLimitEventsPerMinute != 10000 || config.RateLimitLogsPerMinute != 10000 ||
		config.AdminEmail != DefaultAdminEmail || config.AdminPassword != DefaultAdminPassword || config.SessionLifetime != 24*time.Hour {
		t.Fatalf("unexpected defaults: %+v", config)
	}
}

// With an https PUBLIC_URL and no TRUSTED_PROXIES, a proxy on this machine
// is trusted: loopback, and in the image the container's gateway only; set
// ones, none, or an http address keep the rule as given.
func TestLocalProxiesBehindHTTPS(t *testing.T) {
	gateway := DefaultGateway
	DefaultGateway = func() netip.Addr { return netip.MustParseAddr("172.17.0.1") }

	t.Cleanup(func() { DefaultGateway = gateway })

	https := "https://errors.example.com"

	for _, test := range []struct {
		name    string
		values  map[string]string
		local   bool
		proxies string
	}{
		{"https, none set", map[string]string{"PUBLIC_URL": https}, true, "[127.0.0.0/8 ::1/128]"},
		{"upper-case scheme", map[string]string{"PUBLIC_URL": "HTTPS://errors.example.com"}, true, "[127.0.0.0/8 ::1/128]"},
		{"https in the image", map[string]string{"PUBLIC_URL": https, "EXCEPTIC_IMAGE": "1"}, true, "[127.0.0.0/8 ::1/128 172.17.0.1/32]"},
		{"http", map[string]string{"PUBLIC_URL": "http://localhost:8000"}, false, "[]"},
		{"no address", nil, false, "[]"},
		{"set ones", map[string]string{"PUBLIC_URL": https, "TRUSTED_PROXIES": "172.30.0.1"}, false, "[172.30.0.1/32]"},
		{"none", map[string]string{"PUBLIC_URL": https, "TRUSTED_PROXIES": "none", "EXCEPTIC_IMAGE": "1"}, false, "[]"},
	} {
		config, err := loadFrom(env(test.values))

		if err != nil {
			t.Fatal(test.name, err)
		}

		if got := fmt.Sprint(config.TrustedProxies.Networks); config.TrustedProxies.Local != test.local || got != test.proxies {
			t.Errorf("%s: local %v, proxies %s, want %v %s", test.name, config.TrustedProxies.Local, got, test.local, test.proxies)
		}
	}
}

// TRUSTED_PROXIES=cloudflare trusts Cloudflare's networks, beside any other
// entry, in any case.
func TestCloudflareProxies(t *testing.T) {
	for value, extra := range map[string]string{"cloudflare": "", " Cloudflare , 10.0.0.5": "10.0.0.5/32"} {
		config, err := loadFrom(env(map[string]string{"PUBLIC_URL": "https://errors.example.com", "TRUSTED_PROXIES": value}))

		if err != nil {
			t.Fatal(value, err)
		}

		// Kept apart from the others, and the default proxy on this machine is not trusted.
		if networks := fmt.Sprint(config.TrustedProxies.Networks); !config.TrustedProxies.Cloudflare || config.TrustedProxies.Local || networks != "["+extra+"]" {
			t.Errorf("%q: cloudflare %v, local %v, proxies %s", value, config.TrustedProxies.Cloudflare, config.TrustedProxies.Local, networks)
		}
	}

	if _, err := loadFrom(env(map[string]string{"ALLOWED_IPS": "cloudflare"})); err == nil {
		t.Error("ALLOWED_IPS takes no cloudflare")
	}
}

// Cloudflare's networks are public ones, never a range a container or a
// host of the network could send from.
func TestCloudflareNetworksArePublic(t *testing.T) {
	for _, network := range CloudflareNetworks {
		if address := network.Addr(); network != network.Masked() || address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast() || network.Bits() < 13 {
			t.Errorf("%s is not a public network of Cloudflare's", network)
		}
	}
}

// The default route of /proc/net/route, as Docker's bridge network gives it.
func TestGatewayOf(t *testing.T) {
	routes := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t010011AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"eth0\t000011AC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n"

	if got := gatewayOf(routes); got.String() != "172.17.0.1" {
		t.Errorf("got %s, want 172.17.0.1", got)
	}

	if got := gatewayOf(strings.SplitAfter(routes, "\n")[0]); got.IsValid() {
		t.Errorf("no default route: got %s", got)
	}
}

func TestLoadValues(t *testing.T) {
	config, err := loadFrom(env(map[string]string{
		"PORT":                         "9000",
		"DATA_DIR":                     "/data",
		"LOG_LEVEL":                    "debug",
		"RATE_LIMIT_EVENTS_PER_MINUTE": "0",
		"RATE_LIMIT_LOGS_PER_MINUTE":   "500",
		// Replaced by the two above: ignored, whatever its value (main warns).
		"RATE_LIMIT_PER_MINUTE": "-1",
		"API_TOKEN":             "0123456789abcdef0123456789abcdef",
		"ALLOWED_IPS":           "10.0.0.0/8, 203.0.113.7,::1",
		"TRUSTED_PROXIES":       "172.17.0.1, 10.0.0.0/8",
		"ADMIN_EMAIL":           " root ", // logins are trimmed, so the stored one is too
		"ADMIN_PASSWORD":        "root-password",
		"SESSION_LIFETIME":      "12h",
	}))

	if err != nil {
		t.Fatal(err)
	}

	if config.Port != 9000 || config.DataDir != "/data" || config.LogLevel != slog.LevelDebug || config.SessionLifetime != 12*time.Hour {
		t.Fatalf("unexpected config: %+v", config)
	}

	if config.RateLimitEventsPerMinute != 0 || config.RateLimitLogsPerMinute != 500 {
		t.Fatalf("rate limits = %d events, %d logs; want 0 (off), 500", config.RateLimitEventsPerMinute, config.RateLimitLogsPerMinute)
	}

	if config.APIToken != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("api token = %q", config.APIToken)
	}

	if config.AdminEmail != "root" || config.AdminPassword != "root-password" {
		t.Fatalf("admin = %q / %q", config.AdminEmail, config.AdminPassword)
	}

	if fmt.Sprint(config.AllowedIPs) != "[10.0.0.0/8 203.0.113.7/32 ::1/128]" || fmt.Sprint(config.TrustedProxies.Networks) != "[172.17.0.1/32 10.0.0.0/8]" {
		t.Fatalf("allowed=%v trusted=%v", config.AllowedIPs, config.TrustedProxies)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name, key, value, wantErr string
	}{
		{"bad port", "PORT", "abc", "PORT"},
		{"port out of range", "PORT", "70000", "PORT"},
		{"bad log level", "LOG_LEVEL", "loud", "LOG_LEVEL"},
		{"bad log format", "LOG_FORMAT", "fancy", "LOG_FORMAT"},
		{"negative events rate limit", "RATE_LIMIT_EVENTS_PER_MINUTE", "-1", "RATE_LIMIT_EVENTS_PER_MINUTE"},
		{"bad logs rate limit", "RATE_LIMIT_LOGS_PER_MINUTE", "10k", "RATE_LIMIT_LOGS_PER_MINUTE"},
		{"short api token", "API_TOKEN", "secret", "at least"},
		{"long admin password", "ADMIN_PASSWORD", strings.Repeat("p", MaxPasswordLength+1), "at most 256"},
		{"admin email with a space", "ADMIN_EMAIL", "john doe", "ADMIN_EMAIL"},
		{"long admin email", "ADMIN_EMAIL", strings.Repeat("a", MaxEmail+1), "ADMIN_EMAIL"},
		{"former admin variable with a space", "ADMIN_USERNAME", "john doe", "ADMIN_USERNAME"},
		{"bad session lifetime", "SESSION_LIFETIME", "forever", "SESSION_LIFETIME"},
		{"zero session lifetime", "SESSION_LIFETIME", "0", "SESSION_LIFETIME"},
		{"session lifetime past the largest duration", "SESSION_LIFETIME", "213504d", "SESSION_LIFETIME"},
		{"session lifetime below the smallest duration", "SESSION_LIFETIME", "-106752d", "SESSION_LIFETIME"},
		{"bad allowed ip", "ALLOWED_IPS", "10.0.0.300", "invalid address"},
		{"bad network", "TRUSTED_PROXIES", "10.0.0.0/40", "invalid network"},
		{"short ipv4-mapped network", "ALLOWED_IPS", "::ffff:0:0/90", "IPv4-mapped"},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := loadFrom(env(map[string]string{testCase.key: testCase.value}))

			if err == nil || !strings.Contains(err.Error(), testCase.wantErr) {
				t.Fatalf("got error %v, want it to contain %q", err, testCase.wantErr)
			}
		})
	}
}

func TestProjectsLookup(t *testing.T) {
	projects := Projects{{ID: 3, Name: "frontend"}, {ID: 1, Name: "backend"}}

	for _, idOrName := range []string{"1", "backend"} {
		if project, ok := projects.Find(idOrName); !ok || project.ID != 1 {
			t.Errorf("Find(%q) = %+v, %v", idOrName, project, ok)
		}
	}

	if _, ok := projects.Find("billing"); ok {
		t.Error("Find of an unknown project must fail")
	}

	if project, ok := projects.ByID(3); !ok || project.Name != "frontend" {
		t.Errorf("ByID(3) = %+v, %v", project, ok)
	}

	if _, ok := projects.ByID(2); ok {
		t.Error("ByID of an unknown project must fail")
	}
}

// The queue on disk gets InboxPercent of the size limit, of the default one when the limit is off.
func TestMaxDiskInboxBytes(t *testing.T) {
	if got := MaxDiskInboxBytes(1000); got != 1000*InboxPercent/100 {
		t.Errorf("of 1000: %d", got)
	}

	if got := MaxDiskInboxBytes(0); got != DefaultMaxDatabaseBytes*InboxPercent/100 {
		t.Errorf("with no limit: %d", got)
	}
}

// The ingest queue, in memory, gets InboxMemoryPercent of the Go memory limit,
// at most what the fixed users leave, at least least.
func TestMaxInboxBytes(t *testing.T) {
	previous := debug.SetMemoryLimit(200 << 20)

	defer debug.SetMemoryLimit(previous)

	if got := MaxInboxBytes(0, 0); got != (200<<20)*InboxMemoryPercent/100 {
		t.Errorf("of 200 MiB: %d", got)
	}

	if got := MaxInboxBytes(190<<20, 1<<20); got != 10<<20 {
		t.Errorf("what 190 MiB of fixed users leave: %d", got)
	}

	if got := MaxInboxBytes(199<<20, 5<<20); got != 5<<20 {
		t.Errorf("at least: %d", got)
	}

	debug.SetMemoryLimit(math.MaxInt64)

	if got := MaxInboxBytes(0, 0); got != DefaultMemoryLimit*InboxMemoryPercent/100 {
		t.Errorf("with no limit: %d", got)
	}
}

// Clients are compared as plain IPv4, so IPv4-mapped entries are stored as IPv4.
func TestMappedNetworks(t *testing.T) {
	networks, err := parseNetworks("::ffff:10.0.0.0/104, ::ffff:203.0.113.7, ::ffff:198.51.100.9/128")

	if err != nil {
		t.Fatal(err)
	}

	if got := fmt.Sprint(networks); got != "[10.0.0.0/8 203.0.113.7/32 198.51.100.9/32]" {
		t.Errorf("got %s", got)
	}
}

// ADMIN_EMAIL takes an email; ADMIN_USERNAME, its former name, is read while it is not set.
func TestAdminEmail(t *testing.T) {
	for _, test := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"email", map[string]string{"ADMIN_EMAIL": "ops+exceptic@example.com"}, "ops+exceptic@example.com"},
		{"former name", map[string]string{"ADMIN_USERNAME": "root"}, "root"},
		{"both", map[string]string{"ADMIN_USERNAME": "root", "ADMIN_EMAIL": "admin@example.com"}, "admin@example.com"},
	} {
		t.Run(test.name, func(t *testing.T) {
			config, err := loadFrom(func(name string) string { return test.env[name] })

			if err != nil {
				t.Fatal(err)
			}

			if config.AdminEmail != test.want {
				t.Fatalf("AdminEmail = %q, want %q", config.AdminEmail, test.want)
			}
		})
	}
}

// ADMIN_PASSWORD only opens the first admin's setup, so a short one is accepted.
func TestShortAdminPassword(t *testing.T) {
	config, err := loadFrom(env(map[string]string{"ADMIN_EMAIL": "exceptic", "ADMIN_PASSWORD": "exceptic"}))

	if err != nil || config.AdminPassword != "exceptic" {
		t.Fatalf("config %+v, err %v", config, err)
	}
}
