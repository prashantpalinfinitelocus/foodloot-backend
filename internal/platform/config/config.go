// Package config reads the process configuration from the environment and refuses to start on an unsafe one.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env      string
	LogLevel string

	HTTPPort       string
	BasePath       string
	CORSOrigins    []string
	TrustedProxies []string
	SwaggerHost    string
	// SwaggerEnabled serves the API docs. Off unless asked for; development always has them.
	SwaggerEnabled bool
	// AllowedHosts are the Host header values the API answers to (empty = any, for local runs).
	AllowedHosts []string
	// RateReadPerMin and RateWritePerMin are the blanket per-client limits on reads and writes.
	RateReadPerMin, RateWritePerMin int
	// InternalAPIKey is shared with the website (X-Internal-Key). Its calls get the larger internal allowance below.
	InternalAPIKey                                  string
	RateInternalReadPerMin, RateInternalWritePerMin int
	// OpsAPIKey protects the /ops endpoints (X-API-Key); empty leaves them off.
	OpsAPIKey string
	Push      Push
	Notify    Notify
	Edge      Edge

	DB DB

	JWTSecret      string
	AdminJWTSecret string
	JWTIssuer      string
	AccessTTL      time.Duration
	RefreshTTL     time.Duration // the longest one login lasts, however often it is refreshed
	RefreshIdleTTL time.Duration // how long a refresh token survives unused
	AdminTTL       time.Duration
	OTPPepper      string
	CodePepper     string
	FeedTimeout    time.Duration
	FeedKey        string // encrypts QSR feed access keys at rest
	CodeLength     int
	// MonthlyClaimLimit is the most rewards one user may claim in an IST month, across all rewards (0 = no cap).
	MonthlyClaimLimit int
	BcryptCost        int

	OTPProvider  string
	OTPFixedCode string
	// RateLimitDisabled turns the per-route request limiters off. Testing only (DAST in a throwaway stack); refused in production.
	RateLimitDisabled bool
	OTPBypass         string // "mobile:otp,mobile:otp"; see domain.ParseOTPBypass
	Infobip           Infobip

	MixProvider string
	Mix         Mix

	Strapi     Strapi
	ContentTTL time.Duration

	// MediaBucket is the GCS bucket for admin image uploads; empty turns POST /admin/uploads off (503).
	MediaBucket string
	// MediaPublicBase prefixes stored object paths in returned URLs; defaults to https://storage.googleapis.com/<bucket>.
	MediaPublicBase string
	// AllowForceDelete lets DELETE /admin/rewards/:id?force=true remove claimed coupons. Test environments only.
	AllowForceDelete bool

	CampaignStart time.Time
	CampaignEnd   time.Time

	BootstrapAdminEmail    string
	BootstrapAdminPassword string

	RunMigrations bool
	RunJobs       bool
}

// Edge names the custom request headers the load balancer adds. They are honoured only when Enabled, because only a
// load balancer that overwrites them makes them trustworthy.
type Edge struct {
	Enabled                        bool
	GeoHeader, IPHeader, ASNHeader string
}

type DB struct {
	Host, Port, User, Password, Name, SSLMode string
	MaxOpen, MaxIdle                          int
}

// Push configures web push. Without FCMServiceAccount nothing is delivered: pushes are only logged.
type Push struct {
	FCMServiceAccount  string // the Firebase service-account key file, as JSON
	SiteURL            string // where push links open
	QuietFrom, QuietTo int    // quiet hours, IST hour of day
}

// Notify says how due notifications are delivered. inline: the API sends them itself. pubsub: the API publishes each one to
// a topic and the worker service sends it and records the attempt.
type Notify struct {
	Transport     string
	PubsubProject string
	PubsubTopic   string
}

type Infobip struct {
	BaseURL, APIKey, Sender, PrincipalEntityID, TemplateID, Message string
}

type Strapi struct {
	URL, Token, PublicURL string
	Timeout               time.Duration
}

type Mix struct {
	BaseURL, ProgramID, ProgramSecret string
	ConfirmAfter                      time.Duration // how long a request waits before answering "confirming"
	Timeout                           time.Duration
}

// defaultBypass gives QA two fixed test numbers outside production. Production has none unless OTP_BYPASS is set on purpose.
func defaultBypass(env string) string {
	if env == "production" {
		return ""
	}
	return "9999222200:808080,9999222201:808080"
}

func (c Config) IsProduction() bool { return c.Env == "production" }

// Load reads the environment. Call it once at start; it returns every problem it finds, not just the first.
func Load() (Config, error) {
	e := &reader{}
	c := Config{
		Env:            e.str("APP_ENV", "development"),
		LogLevel:       e.str("LOG_LEVEL", "info"),
		HTTPPort:       e.str("PORT", e.str("HTTP_PORT", "8080")),
		BasePath:       e.str("API_BASE_PATH", "/backend/api/v1"),
		CORSOrigins:    e.list("CORS_ALLOWED_ORIGINS", "http://localhost:3000"),
		TrustedProxies: e.list("TRUSTED_PROXIES", ""),
		SwaggerHost:    e.str("SWAGGER_HOST", ""),
		SwaggerEnabled: e.boolean("SWAGGER_ENABLED", false),
		AllowedHosts:   e.list("ALLOWED_HOSTS", ""),
		RateReadPerMin: e.integer("RATE_LIMIT_READ_PER_MIN", 90), RateWritePerMin: e.integer("RATE_LIMIT_WRITE_PER_MIN", 10),
		InternalAPIKey: e.str("INTERNAL_API_KEY", ""), RateInternalReadPerMin: e.integer("RATE_LIMIT_INTERNAL_READ_PER_MIN", 900), RateInternalWritePerMin: e.integer("RATE_LIMIT_INTERNAL_WRITE_PER_MIN", 100),
		OpsAPIKey: e.str("OPS_API_KEY", ""),
		Push: Push{
			FCMServiceAccount: e.str("FCM_SERVICE_ACCOUNT_JSON", ""), SiteURL: e.str("PUSH_SITE_URL", "https://foodloot.coke2home.com"),
			QuietFrom: e.integer("PUSH_QUIET_FROM_HOUR", 21), QuietTo: e.integer("PUSH_QUIET_TO_HOUR", 9),
		},
		Notify: Notify{
			Transport:     e.str("NOTIFY_TRANSPORT", "inline"),
			PubsubProject: e.str("PUBSUB_PROJECT_ID", ""), PubsubTopic: e.str("PUBSUB_NOTIFICATION_TOPIC", ""),
		},
		Edge: Edge{
			Enabled:   e.boolean("EDGE_HEADERS_ENABLED", false),
			GeoHeader: e.str("GEO_HEADER", "X-Client-Geo"), IPHeader: e.str("CLIENT_IP_HEADER", "X-Client-IP"),
			ASNHeader: e.str("CLIENT_ASN_HEADER", "X-Client-ASN"),
		},
		DB: DB{
			Host: e.str("DB_HOST", "localhost"), Port: e.str("DB_PORT", "5432"), User: e.str("DB_USER", "foodloot"),
			Password: e.str("DB_PASSWORD", ""), Name: e.str("DB_NAME", "foodloot"), SSLMode: e.str("DB_SSL", "disable"),
			MaxOpen: e.integer("DB_MAX_OPEN_CONNS", 40), MaxIdle: e.integer("DB_MAX_IDLE_CONNS", 10),
		},
		JWTSecret:         e.str("JWT_SECRET_KEY", ""),
		AdminJWTSecret:    e.str("ADMIN_JWT_SECRET_KEY", ""),
		JWTIssuer:         e.str("JWT_ISSUER", "food-loot"),
		AccessTTL:         e.duration("JWT_ACCESS_TOKEN_EXPIRY", 15*time.Minute),
		RefreshTTL:        e.duration("JWT_REFRESH_TOKEN_EXPIRY", 24*time.Hour),
		RefreshIdleTTL:    e.duration("JWT_REFRESH_IDLE_TIMEOUT", 20*time.Minute), // access token + 5 minutes for the site to refresh
		AdminTTL:          e.duration("ADMIN_TOKEN_EXPIRY", 30*time.Minute),
		OTPPepper:         e.str("OTP_PEPPER", ""),
		CodePepper:        e.str("CODE_PEPPER", ""),
		FeedKey:           e.str("FEED_ENCRYPTION_KEY", ""),
		FeedTimeout:       e.duration("FEED_TIMEOUT", 30*time.Second),
		CodeLength:        e.integer("CODE_LENGTH", 10),
		MonthlyClaimLimit: e.integer("MONTHLY_CLAIM_LIMIT", 12),
		BcryptCost:        e.integer("BCRYPT_COST", 12),
		OTPProvider:       e.str("OTP_PROVIDER", "log"),
		OTPFixedCode:      e.str("OTP_FIXED_CODE", ""),
		RateLimitDisabled: e.boolean("RATE_LIMIT_DISABLED", false),
		OTPBypass:         e.str("OTP_BYPASS", defaultBypass(e.str("APP_ENV", "development"))),
		Infobip: Infobip{
			BaseURL: e.str("INFOBIP_BASE_URL", ""), APIKey: e.str("INFOBIP_API_KEY", ""), Sender: e.str("INFOBIP_SENDER", "COKEBY"),
			PrincipalEntityID: e.str("INFOBIP_PRINCIPAL_ENTITY_ID", ""), TemplateID: e.str("INFOBIP_OTP_TEMPLATE_ID", ""),
			Message: e.str("INFOBIP_OTP_MESSAGE", "Your One Time Password for Coke Food Loot is %s. Please do not share it with anyone. Coca-Cola India -Coke"),
		},
		MixProvider: e.str("MIXCODE_PROVIDER", "mock"),
		Mix: Mix{
			BaseURL: e.str("MIXCODE_BASE_URL", "https://test-mixcodes.coke.com"), ProgramID: e.str("MIXCODE_PROGRAM_ID", ""),
			ProgramSecret: e.str("MIXCODE_PROGRAM_SECRET", ""), Timeout: e.duration("MIXCODE_TIMEOUT", 10*time.Second),
			ConfirmAfter: e.duration("MIXCODE_CONFIRM_AFTER", 6*time.Second),
		},
		Strapi: Strapi{
			URL: e.str("STRAPI_URL", ""), Token: e.str("STRAPI_API_TOKEN", ""), PublicURL: e.str("STRAPI_PUBLIC_URL", ""),
			Timeout: e.duration("STRAPI_TIMEOUT", 5*time.Second),
		},
		ContentTTL:             e.duration("CONTENT_CACHE_TTL", time.Minute),
		MediaBucket:            e.str("MEDIA_BUCKET", ""),
		MediaPublicBase:        e.str("MEDIA_PUBLIC_BASE", ""),
		AllowForceDelete:       e.boolean("ALLOW_FORCE_DELETE", false),
		CampaignStart:          e.date("CAMPAIGN_START", "2027-01-01T00:00:00+05:30"),
		CampaignEnd:            e.date("CAMPAIGN_END", "2027-12-31T23:59:59+05:30"),
		BootstrapAdminEmail:    e.str("BOOTSTRAP_ADMIN_EMAIL", ""),
		BootstrapAdminPassword: e.str("BOOTSTRAP_ADMIN_PASSWORD", ""),
		RunMigrations:          e.boolean("RUN_MIGRATIONS", true),
		RunJobs:                e.boolean("RUN_JOBS", true),
	}
	errs := append(e.errs, c.validate()...)
	return c, errors.Join(errs...)
}

func (c Config) validate() []error {
	var errs []error
	need := func(name, v string) {
		if strings.TrimSpace(v) == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	need("DB_PASSWORD", c.DB.Password)
	need("JWT_SECRET_KEY", c.JWTSecret)
	need("ADMIN_JWT_SECRET_KEY", c.AdminJWTSecret)
	need("OTP_PEPPER", c.OTPPepper)
	need("CODE_PEPPER", c.CodePepper)
	if c.RefreshIdleTTL <= c.AccessTTL {
		errs = append(errs, errors.New("JWT_REFRESH_IDLE_TIMEOUT must be longer than JWT_ACCESS_TOKEN_EXPIRY, or active users are signed out at every refresh"))
	}
	if c.RefreshTTL < c.RefreshIdleTTL {
		errs = append(errs, errors.New("JWT_REFRESH_TOKEN_EXPIRY must not be shorter than JWT_REFRESH_IDLE_TIMEOUT"))
	}
	if c.JWTSecret != "" && c.JWTSecret == c.AdminJWTSecret {
		errs = append(errs, errors.New("JWT_SECRET_KEY and ADMIN_JWT_SECRET_KEY must differ"))
	}
	if c.OTPProvider != "log" && c.OTPProvider != "infobip" {
		errs = append(errs, fmt.Errorf("OTP_PROVIDER must be log or infobip, got %q", c.OTPProvider))
	}
	if c.Notify.Transport != "inline" && c.Notify.Transport != "pubsub" {
		errs = append(errs, fmt.Errorf("NOTIFY_TRANSPORT must be inline or pubsub, got %q", c.Notify.Transport))
	}
	if c.Notify.Transport == "pubsub" {
		need("PUBSUB_PROJECT_ID", c.Notify.PubsubProject)
		need("PUBSUB_NOTIFICATION_TOPIC", c.Notify.PubsubTopic)
	}
	if c.MixProvider != "mock" && c.MixProvider != "http" {
		errs = append(errs, fmt.Errorf("MIXCODE_PROVIDER must be mock or http, got %q", c.MixProvider))
	}
	if c.OTPProvider == "infobip" {
		need("INFOBIP_BASE_URL", c.Infobip.BaseURL)
		need("INFOBIP_API_KEY", c.Infobip.APIKey)
	}
	if c.MixProvider == "http" {
		need("MIXCODE_PROGRAM_ID", c.Mix.ProgramID)
		need("MIXCODE_PROGRAM_SECRET", c.Mix.ProgramSecret)
	}
	if c.OpsAPIKey != "" && len(c.OpsAPIKey) < 24 {
		errs = append(errs, errors.New("OPS_API_KEY must be at least 24 characters"))
	}
	if !c.CampaignEnd.After(c.CampaignStart) {
		errs = append(errs, errors.New("CAMPAIGN_END must be after CAMPAIGN_START"))
	}
	if c.IsProduction() {
		if len(c.JWTSecret) < 32 || len(c.AdminJWTSecret) < 32 {
			errs = append(errs, errors.New("production JWT secrets must be at least 32 characters"))
		}
		if c.OTPProvider == "log" {
			errs = append(errs, errors.New("OTP_PROVIDER=log would expose OTPs; use infobip in production"))
		}
		if c.OTPFixedCode != "" {
			errs = append(errs, errors.New("OTP_FIXED_CODE must not be set in production"))
		}
		if c.RateLimitDisabled {
			errs = append(errs, errors.New("RATE_LIMIT_DISABLED must not be set in production"))
		}
		if c.MixProvider == "mock" {
			errs = append(errs, errors.New("MIXCODE_PROVIDER=mock must not be used in production"))
		}
		if len(c.FeedKey) < 32 {
			errs = append(errs, errors.New("FEED_ENCRYPTION_KEY must be at least 32 characters in production"))
		}
		if c.AllowForceDelete {
			errs = append(errs, errors.New("ALLOW_FORCE_DELETE must not be set in production"))
		}
	}
	if c.MonthlyClaimLimit < 0 {
		errs = append(errs, errors.New("MONTHLY_CLAIM_LIMIT must be 0 (no cap) or more"))
	}
	if c.CodeLength != 0 && (c.CodeLength < 4 || c.CodeLength > 32) {
		errs = append(errs, errors.New("CODE_LENGTH must be 0 (any length 6 to 24) or between 4 and 32"))
	}
	if c.OTPFixedCode != "" && len(c.OTPFixedCode) != 6 {
		errs = append(errs, errors.New("OTP_FIXED_CODE must be 6 digits"))
	}
	return errs
}

// reader collects parse errors so Load can report them all at once.
type reader struct{ errs []error }

func (r *reader) str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func (r *reader) list(key, def string) []string {
	var out []string
	for _, p := range strings.Split(r.str(key, def), ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (r *reader) integer(key string, def int) int {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be an integer: %w", key, err))
		return def
	}
	return n
}

func (r *reader) boolean(key string, def bool) bool {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be true or false: %w", key, err))
		return def
	}
	return b
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be a duration like 15m or 720h: %w", key, err))
		return def
	}
	return d
}

func (r *reader) date(key, def string) time.Time {
	v := r.str(key, def)
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be an RFC 3339 time: %w", key, err))
	}
	return t
}
