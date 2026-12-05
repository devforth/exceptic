// Package config loads server settings from environment variables.
package config

import (
	"cmp"
	"fmt"
	"log/slog"
	"math"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devforth/exceptic/internal/platform/logging"
)

// Project is a source of events (e.g. "backend", "frontend") with its own DSN.
// ID is the number at the end of the DSN and identifies the project's stored
// data, so it must never change once in use. Projects live in the database
// and are added in the web app.
type Project struct {
	ID        int
	Name      string
	PublicKey string
	// LogLevels is the project's own list of log levels to record; nil uses
	// Recording (an empty list records nothing).
	LogLevels *[]string
	// Color marks the project in lists and emails: "#rrggbb", set in the UI
	// or picked from ProjectPalette by id.
	Color string
	// DiskShare is the percent of MAX_DATABASE_SIZE the project may hold
	// before a cleanup of its own; 100 sets no limit of its own.
	DiskShare int
	// AllowedOrigins are the sites whose browsers may send to it (origins.go);
	// empty: any.
	AllowedOrigins []string
	// Paused: ingest answers its apps but stores nothing.
	Paused bool
	// Deleted: its data is kept until the purge; never in a registry's List.
	Deleted bool
}

// DSN is what a Sentry SDK is configured with: the server address (base,
// see server.PublicURL) with the project's key as the user and its ID as the
// path. The scheme stays: SDKs cannot parse a DSN without it.
func (project Project) DSN(base *url.URL) string {
	address := *base
	address.User = url.User(project.PublicKey)

	return address.JoinPath(strconv.Itoa(project.ID)).String()
}

// ProjectPalette gives projects distinct colors until one is chosen in the
// UI, where its colors are the presets; all read well on light and dark backgrounds.
var ProjectPalette = []PaletteColor{
	{"Blue", "#2563eb"}, {"Pink", "#be185d"}, {"Green", "#15803d"}, {"Violet", "#7c3aed"}, {"Orange", "#c2410c"},
	{"Teal", "#0f766e"}, {"Indigo", "#4338ca"}, {"Amber", "#a16207"}, {"Cyan", "#0e7490"}, {"Fuchsia", "#a21caf"},
}

// PaletteColor is a color of the palette with its name.
type PaletteColor struct {
	Name  string
	Value string // #rrggbb
}

// DefaultProjectColor is the palette color of a project id.
func DefaultProjectColor(id int) string {
	return ProjectPalette[(max(id, 1)-1)%len(ProjectPalette)].Value
}

var colorRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// ValidColor: "#rrggbb" in lowercase, as the color input sends it. Colors go
// into CSS and email styles, so nothing else is accepted.
func ValidColor(color string) bool {
	return colorRe.MatchString(color)
}

// ProjectList gives the current projects. Projects can be added and changed
// in the UI while the server runs, so ingest, the API and the UI ask for the
// list on every use instead of keeping a copy (see package projects).
type ProjectList interface {
	List() Projects
}

// List returns the projects; a fixed list serves where a changing one is expected.
func (projects Projects) List() Projects {
	return projects
}

// ValidProjectName: lowercase letters, digits, '-' and '_', not digits only
// (used in URLs and filters, where digits are an ID), up to MaxProjectName.
func ValidProjectName(name string) bool {
	return len(name) <= MaxProjectName && projectNameRe.MatchString(name)
}

// ProjectNameOf is an entered project name as stored and checked: trimmed, in lowercase.
func ProjectNameOf(entered string) string {
	return strings.ToLower(strings.TrimSpace(entered))
}

// ParseEmail is an entered email address as stored: lowercase, without a
// display name; ok false when it is none or longer than MaxEmail.
func ParseEmail(entered string) (string, bool) {
	parsed, err := mail.ParseAddress(strings.TrimSpace(entered))

	if err != nil || len(parsed.Address) > MaxEmail {
		return "", false
	}

	return strings.ToLower(parsed.Address), true
}

// validAdminEmail: ADMIN_EMAIL is an email or, as usernames were, letters,
// digits and . _ @ - (adminLoginRe), up to MaxEmail.
func validAdminEmail(value string) bool {
	_, isEmail := ParseEmail(value)

	return isEmail || (len(value) <= MaxEmail && adminLoginRe.MatchString(value))
}

// ValidPasswordLength is the length rule of every user's password, in characters.
func ValidPasswordLength(password string) bool {
	length := utf8.RuneCountInString(password)

	return length >= MinPasswordLength && length <= MaxPasswordLength
}

// Projects is a list of projects, as the registry holds them.
type Projects []Project

// ByID returns the project with this ID. Stored data can outlive its project
// (a deleted one is purged in batches), so callers handle ok == false.
func (projects Projects) ByID(id int) (Project, bool) {
	for _, project := range projects {
		if project.ID == id {
			return project, true
		}
	}

	return Project{}, false
}

// Find returns the project given as an ID ("1") or a name ("backend"), the
// two ways a project is referred to in URLs.
func (projects Projects) Find(idOrName string) (Project, bool) {
	for _, project := range projects {
		if strconv.Itoa(project.ID) == idOrName || project.Name == idOrName {
			return project, true
		}
	}

	return Project{}, false
}

type Config struct {
	// AppName (APP_NAME) names this server in the UI, emails and to agents.
	AppName  string
	Port     int
	DataDir  string
	LogLevel slog.Level
	// LogFormat (LOG_FORMAT): auto (pretty in a terminal, text otherwise),
	// pretty, text or json; see package logging.
	LogFormat string
	// RateLimitEventsPerMinute and RateLimitLogsPerMinute cap the events and
	// the logs a project may send per minute, a guard against abuse (an
	// error in a loop is capped per issue, EventsPerIssuePerMinute); 0 turns a limit off.
	RateLimitEventsPerMinute int
	RateLimitLogsPerMinute   int
	// APIToken authorizes REST API requests (Authorization: Bearer <token>).
	// Empty means the API is closed.
	APIToken string
	// AllowedIPs restricts the API and UI (not ingest or /health) to these
	// networks. Empty means any address.
	AllowedIPs []netip.Prefix
	// TrustedProxies are reverse proxies whose X-Forwarded-For header is used
	// to find the client address. None means the header is ignored. Not set
	// with an https PUBLIC_URL, they are a proxy on this machine (Local).
	TrustedProxies Proxies
	// AdminEmail and AdminPassword, typed on the login page while there is
	// no admin, open the form that sets up the first one; later they are not
	// used. AdminEmail is the login as typed, an email or not.
	AdminEmail    string
	AdminPassword string
	// SessionLifetime (SESSION_LIFETIME) is how long a UI login lasts; it
	// is not extended by use.
	SessionLifetime time.Duration
	// Notifications: where to send alerts about new and regressed issues.
	Notifications Notifications
	// Google: the Google sign-in (GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET).
	Google Google
	// Retention: how much data is kept (MAX_DATABASE_SIZE).
	Retention Retention
	// Recording: which event and log levels are stored by default.
	Recording Recording
}

// Defaults used when the corresponding environment variable is not set.
const (
	DefaultPort                     = 8000
	DefaultDataDir                  = "./data"
	DefaultLogLevel                 = slog.LevelInfo
	DefaultRateLimitEventsPerMinute = 10000
	DefaultRateLimitLogsPerMinute   = 10000
	// SDKLogBatch is the most logs the JavaScript SDK sends in one envelope; a
	// log limit below it drops every full batch whole.
	SDKLogBatch        = 100
	DefaultMemoryLimit = 200 << 20 // GOMEMLIMIT outside a container with a memory limit

	// The login that opens the first admin's setup, unless ADMIN_EMAIL and ADMIN_PASSWORD are set.
	DefaultAdminEmail    = "exceptic"
	DefaultAdminPassword = "exceptic"

	DefaultSessionLifetime = 24 * time.Hour

	// MinAPITokenLength keeps tokens out of brute-force range.
	MinAPITokenLength = 32
	// MinPasswordLength applies to every user's password: logins are rate
	// limited, but the UI is often public.
	MinPasswordLength = 12
	// Users: the email (the login) and the display name; passwords up to
	// MaxPasswordLength.
	MaxEmail          = 254
	MaxDisplayName    = 100
	MaxPasswordLength = 256
	// MaxConnectionName is the longest name of a notification connection;
	// VerificationCodeDigits the length of an email confirmation code.
	MaxConnectionName      = 100
	VerificationCodeDigits = 6
	// MaxProjectName is the longest project name; MaxProjectID the largest
	// project id (stored as 32 bits).
	MaxProjectName = 64
	MaxProjectID   = math.MaxUint32
	// projectNamePattern: lowercase letters, digits, '-' and '_', starting
	// with a letter or digit, not digits only (that reads as a project ID).
	projectNamePattern = `[a-z][a-z0-9_-]*|[0-9][a-z0-9_-]*[a-z_-][a-z0-9_-]*`
)

var (
	projectNameRe = regexp.MustCompile(`^(?:` + projectNamePattern + `)$`)
	adminLoginRe  = regexp.MustCompile(`^[A-Za-z0-9._@-]+$`)
)

// Load reads the configuration from the process environment.
func Load() (*Config, error) {
	return loadFrom(os.Getenv)
}

// Port is PORT, DefaultPort when unset; the healthcheck reads it too.
func Port(getenv func(string) string) (int, error) {
	value := getenv("PORT")

	if value == "" {
		return DefaultPort, nil
	}

	port, err := strconv.Atoi(value)

	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("PORT: invalid port %q", value)
	}

	return port, nil
}

func loadFrom(getenv func(string) string) (*Config, error) {
	config := &Config{
		DataDir:                  DefaultDataDir,
		LogLevel:                 DefaultLogLevel,
		RateLimitEventsPerMinute: DefaultRateLimitEventsPerMinute,
		RateLimitLogsPerMinute:   DefaultRateLimitLogsPerMinute,
		AdminEmail:               DefaultAdminEmail,
		AdminPassword:            DefaultAdminPassword,
		SessionLifetime:          DefaultSessionLifetime,
	}

	var err error

	if config.AppName, err = parseAppName(getenv("APP_NAME")); err != nil {
		return nil, err
	}

	if config.Port, err = Port(getenv); err != nil {
		return nil, err
	}

	if value := getenv("DATA_DIR"); value != "" {
		config.DataDir = value
	}

	if value := getenv("LOG_LEVEL"); value != "" {
		if err := config.LogLevel.UnmarshalText([]byte(value)); err != nil {
			return nil, fmt.Errorf("LOG_LEVEL: %w", err)
		}
	}

	config.LogFormat = cmp.Or(strings.ToLower(getenv("LOG_FORMAT")), logging.FormatAuto)

	if !slices.Contains(logging.Formats, config.LogFormat) {
		return nil, fmt.Errorf("LOG_FORMAT: %q is not one of %s", config.LogFormat, strings.Join(logging.Formats, ", "))
	}

	for name, limit := range map[string]*int{
		"RATE_LIMIT_EVENTS_PER_MINUTE": &config.RateLimitEventsPerMinute,
		"RATE_LIMIT_LOGS_PER_MINUTE":   &config.RateLimitLogsPerMinute,
	} {
		if value := getenv(name); value != "" {
			parsed, err := strconv.Atoi(value)

			if err != nil || parsed < 0 {
				return nil, fmt.Errorf("%s: invalid value %q (0 or a positive integer)", name, value)
			}

			*limit = parsed
		}
	}

	if value := getenv("API_TOKEN"); value != "" {
		if len(value) < MinAPITokenLength {
			return nil, fmt.Errorf("API_TOKEN: must be at least %d characters (e.g. openssl rand -hex 32)", MinAPITokenLength)
		}

		config.APIToken = value
	}

	// ADMIN_USERNAME is its former name, read while ADMIN_EMAIL is not set (main warns).
	for _, name := range []string{"ADMIN_USERNAME", "ADMIN_EMAIL"} {
		if value := strings.TrimSpace(getenv(name)); value != "" {
			if !validAdminEmail(value) {
				return nil, fmt.Errorf("%s: invalid value %q (an email, or up to %d letters, digits and . _ @ -)", name, value, MaxEmail)
			}

			config.AdminEmail = value
		}
	}

	if value := getenv("ADMIN_PASSWORD"); value != "" {
		// Any length: it only opens the first admin's setup, whose own password follows the rules.
		if utf8.RuneCountInString(value) > MaxPasswordLength {
			return nil, fmt.Errorf("ADMIN_PASSWORD: at most %d characters", MaxPasswordLength)
		}

		config.AdminPassword = value
	}

	if value := strings.TrimSpace(getenv("SESSION_LIFETIME")); value != "" {
		if config.SessionLifetime, err = parseDuration(value); err != nil {
			return nil, fmt.Errorf("SESSION_LIFETIME: %w", err)
		}
	}

	notifications, err := parseNotifications(getenv)

	if err != nil {
		return nil, err
	}

	config.Notifications = notifications

	if config.Google, err = parseGoogle(getenv, notifications.PublicURL); err != nil {
		return nil, err
	}

	recording, err := parseRecording(getenv)

	if err != nil {
		return nil, err
	}

	config.Recording = recording

	retention, err := parseRetention(getenv)

	if err != nil {
		return nil, err
	}

	config.Retention = retention

	allowedIPs, err := parseNetworks(getenv("ALLOWED_IPS"))

	if err != nil {
		return nil, fmt.Errorf("ALLOWED_IPS: %w", err)
	}

	config.AllowedIPs = allowedIPs

	trustedText := strings.TrimSpace(getenv("TRUSTED_PROXIES"))

	// none: no proxy is trusted, not even the default one (a proxy that does not set X-Forwarded-For).
	if strings.EqualFold(trustedText, "none") {
		return config, nil
	}

	trustedProxies, cloudflare, err := parseProxies(trustedText)

	if err != nil {
		return nil, fmt.Errorf("TRUSTED_PROXIES: %w", err)
	}

	config.TrustedProxies = Proxies{Networks: trustedProxies, Cloudflare: cloudflare}

	// Behind HTTPS a proxy stands in front: by default the one on this machine.
	// It reaches the binary from loopback and the image (EXCEPTIC_IMAGE, set by
	// the Dockerfile) from the container's gateway, where Docker's published
	// port comes from; no other address, since other containers and the hosts
	// of a network could write the header themselves.
	if len(trustedProxies) == 0 && !cloudflare && config.Notifications.HTTPS() {
		var gateway netip.Addr

		if getenv("EXCEPTIC_IMAGE") == "1" {
			gateway = DefaultGateway()
		}

		config.TrustedProxies = Proxies{Networks: LocalNetworks(gateway), Local: true}
	}

	return config, nil
}

// Proxies are the reverse proxies whose X-Forwarded-For gives the client's
// address (server.ClientIP).
type Proxies struct {
	Networks []netip.Prefix
	// Local: TRUSTED_PROXIES not set, a proxy on this machine (LocalNetworks).
	// Only the entry it appended counts: what is left of it, a client wrote.
	Local bool
	// Cloudflare: TRUSTED_PROXIES=cloudflare, CF-Connecting-IP from CloudflareNetworks,
	// kept apart: every Cloudflare account's Workers send from them too.
	Cloudflare bool
}

// LocalNetworks are where a reverse proxy on the same machine connects from:
// loopback, and in the image the container's gateway (when found).
func LocalNetworks(gateway netip.Addr) []netip.Prefix {
	networks := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}

	if gateway.IsValid() {
		networks = append(networks, netip.PrefixFrom(gateway, gateway.BitLen()))
	}

	return networks
}

// DefaultGateway is the IPv4 gateway of the default route, from
// /proc/net/route; a variable so tests give their own.
var DefaultGateway = func() netip.Addr {
	routes, err := os.ReadFile("/proc/net/route")

	if err != nil {
		return netip.Addr{}
	}

	return gatewayOf(string(routes))
}

// gatewayOf reads the default route of /proc/net/route: destination
// 00000000 with the gateway flag, its address in little-endian hex.
func gatewayOf(routes string) netip.Addr {
	const gatewayFlag = 0x2

	for _, line := range strings.Split(routes, "\n")[1:] {
		fields := strings.Fields(line)

		if len(fields) < 4 || fields[1] != "00000000" {
			continue
		}

		flags, err := strconv.ParseUint(fields[3], 16, 16)

		if err != nil || flags&gatewayFlag == 0 {
			continue
		}

		value, err := strconv.ParseUint(fields[2], 16, 32)

		if err != nil || value == 0 {
			continue
		}

		return netip.AddrFrom4([4]byte{byte(value), byte(value >> 8), byte(value >> 16), byte(value >> 24)})
	}

	return netip.Addr{}
}

// parseProxies is parseNetworks with the entry "cloudflare", which it reports apart.
func parseProxies(raw string) ([]netip.Prefix, bool, error) {
	var entries []string

	cloudflare := false

	for _, entry := range strings.Split(raw, ",") {
		if strings.EqualFold(strings.TrimSpace(entry), "cloudflare") {
			cloudflare = true
		} else {
			entries = append(entries, entry)
		}
	}

	networks, err := parseNetworks(strings.Join(entries, ","))

	return networks, cloudflare, err
}

// parseNetworks parses "10.0.0.0/8, 203.0.113.7, ::1". A plain address means
// just that address (/32 or /128).
func parseNetworks(raw string) ([]netip.Prefix, error) {
	var networks []netip.Prefix

	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)

		if entry == "" {
			continue
		}

		if strings.Contains(entry, "/") {
			network, err := netip.ParsePrefix(entry)

			if err != nil {
				return nil, fmt.Errorf("invalid network %q", entry)
			}

			// Clients are compared as plain IPv4, so an IPv4-mapped network is written as one.
			if network.Addr().Is4In6() {
				if network.Bits() < 96 {
					return nil, fmt.Errorf("invalid network %q: an IPv4-mapped network needs at least /96", entry)
				}

				network = netip.PrefixFrom(network.Addr().Unmap(), network.Bits()-96)
			}

			networks = append(networks, network.Masked())

			continue
		}

		address, err := netip.ParseAddr(entry)

		if err != nil {
			return nil, fmt.Errorf("invalid address %q", entry)
		}

		networks = append(networks, netip.PrefixFrom(address.Unmap(), address.Unmap().BitLen()))
	}

	return networks, nil
}

// parseDuration accepts days ("30d") as well as Go durations ("12h", "90m"),
// for SESSION_LIFETIME and the NOTIFY_* periods.
func parseDuration(value string) (time.Duration, error) {
	var (
		duration time.Duration
		err      error
	)

	if days, ok := strings.CutSuffix(value, "d"); ok {
		count, parseErr := strconv.ParseInt(days, 10, 64)

		if count < 1 || count > math.MaxInt64/int64(24*time.Hour) {
			parseErr = strconv.ErrRange
		}

		duration, err = time.Duration(count)*24*time.Hour, parseErr
	} else {
		duration, err = time.ParseDuration(value)
	}

	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("invalid duration %q (e.g. 30d, 12h, 90m)", value)
	}

	return duration, nil
}

// HumanDuration writes a duration for people, in its largest whole unit:
// "15 minutes", "1 hour", "30 days" (or as Go writes it when none fits).
func HumanDuration(duration time.Duration) string {
	for _, unit := range []struct {
		size time.Duration
		name string
	}{{24 * time.Hour, "day"}, {time.Hour, "hour"}, {time.Minute, "minute"}, {time.Second, "second"}} {
		if duration <= 0 || duration%unit.size != 0 {
			continue
		}

		count := int(duration / unit.size)

		if count == 1 {
			return "1 " + unit.name
		}

		return strconv.Itoa(count) + " " + unit.name + "s"
	}

	return duration.String()
}
