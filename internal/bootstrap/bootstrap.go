// Package bootstrap is the composition root: the one place that knows every concrete adapter and wires it into the use cases.
package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/mediastore"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/mixcode"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/postgres"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/pubsub"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/push"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/sms"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/strapi"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/voucherfeed"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/jobs"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/platform/config"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/platform/database"
)

type App struct {
	Config   config.Config
	DB       *gorm.DB
	Store    *postgres.Store
	Services httpapi.Services
	Tokens   port.TokenIssuer
	Jobs     *jobs.Runner
}

// New connects the database and builds every use case with its adapters.
func New(ctx context.Context, cfg config.Config) (*App, error) {
	db, err := database.Open(ctx, cfg.DB, 60*time.Second)
	if err != nil {
		return nil, err
	}
	if cfg.RunMigrations {
		if err := postgres.Migrate(db); err != nil {
			return nil, err
		}
	}

	var (
		clock   = security.SystemClock{}
		ids     = security.UUIDGenerator{}
		secrets = security.Secrets{}
		tokens  = security.NewJWTIssuer(cfg.JWTSecret, cfg.AdminJWTSecret, cfg.JWTIssuer)
		store   = postgres.NewStore(db)
	)

	audit := app.NewAuditService(store, clock, ids)
	metrics := app.NewMetricsService(store, clock)
	fraud := app.NewFraudService(store, clock, ids, audit)
	sender, err := pushSender(cfg)
	if err != nil {
		return nil, err
	}
	notifyOpts, err := notifyOptions(ctx, cfg)
	if err != nil {
		return nil, err
	}
	notify := app.NewNotificationService(store, sender, clock, ids, notifyOpts...)
	var ladder *app.PushLadderService // off until Firebase is configured: a log-only sender would count pushes as sent
	if cfg.Push.FCMServiceAccount != "" {
		ladder = app.NewPushLadderService(store, clock, ids, app.WithPushCampaign(domain.CampaignWindow{End: cfg.CampaignEnd}),
			app.WithQuietHours(domain.QuietHours{FromHour: cfg.Push.QuietFrom, ToHour: cfg.Push.QuietTo}))
	}
	code := app.NewCodeService(store, mixGateway(cfg), clock, ids, metrics, fraud, app.CodeConfig{Pepper: cfg.CodePepper, Length: cfg.CodeLength, ConfirmAfter: cfg.Mix.ConfirmAfter}, app.WithCodeCampaign(domain.CampaignWindow{End: cfg.CampaignEnd}))
	coupons := app.NewCouponAdminService(store, clock, ids, audit)
	box, err := security.NewSecretBox(feedKey(cfg))
	if err != nil {
		return nil, err
	}
	feeds := app.NewVoucherFeedService(store, clock, ids, audit, box, voucherfeed.NewClient(voucherfeed.Config{Timeout: cfg.FeedTimeout}), coupons)

	if cfg.RateLimitDisabled {
		slog.Warn("RATE_LIMIT_DISABLED is set: request limiters are off. Never use this outside testing.")
		middleware.DisableRateLimits()
	}
	authOpts := []app.AuthOption{}
	if cfg.OTPFixedCode != "" {
		slog.Warn("OTP_FIXED_CODE is set: every OTP is the same fixed code. Never use this outside testing.")
		fixed := cfg.OTPFixedCode
		authOpts = append(authOpts, app.WithOTPGenerator(func() (string, error) { return fixed, nil }))
	}
	bypass, err := domain.ParseOTPBypass(cfg.OTPBypass)
	if err != nil {
		return nil, fmt.Errorf("OTP_BYPASS: %w", err)
	}
	if len(bypass) > 0 {
		slog.Warn("OTP bypass numbers are active: they log in with a fixed OTP and send no SMS", "numbers", bypass.Masked(), "env", cfg.Env)
		authOpts = append(authOpts, app.WithOTPBypass(bypass))
	}
	auth := app.NewAuthService(store, otpSender(cfg), tokens, secrets, clock, ids, fraud, metrics,
		app.AuthConfig{OTPPepper: cfg.OTPPepper, AccessTTL: cfg.AccessTTL, RefreshTTL: cfg.RefreshTTL, RefreshIdleTTL: cfg.RefreshIdleTTL}, authOpts...)
	adminAuth := app.NewAdminAuthService(store, security.NewBcryptHasher(cfg.BcryptCost), tokens, clock, ids, audit, cfg.AdminTTL)

	a := &App{
		Config: cfg, DB: db, Store: store, Tokens: tokens,
		Services: httpapi.Services{
			Auth: auth, Profile: app.NewProfileService(store, clock), Code: code, Reset: app.NewLimitResetService(store, clock),
			Wallet: app.NewWalletService(store, clock, cfg.CampaignEnd), Rewards: app.NewRewardService(store, clock, app.WithRewardMonthlyClaimCap(cfg.MonthlyClaimLimit)),
			Claims: app.NewClaimService(store, clock, ids, metrics, fraud, app.WithClaimCampaign(domain.CampaignWindow{End: cfg.CampaignEnd}), app.WithMonthlyClaimCap(cfg.MonthlyClaimLimit)), Notify: notify, Metrics: metrics,
			Settings: app.NewSettingsService(store, audit), AdminAuth: adminAuth,
			Catalog: app.NewCatalogAdminService(store, clock, ids, audit, app.WithForceDelete(cfg.AllowForceDelete)), Coupons: coupons,
			Uploads: app.NewUploadService(mediaStore(ctx, cfg), store, clock, ids, audit),
			Feeds:   feeds, Dashboard: app.NewDashboardService(store, clock, coupons, app.WithCampaignWindow(cfg.CampaignStart, cfg.CampaignEnd), app.WithAudit(audit)), Fraud: fraud, Audit: audit,
			Content: app.NewContentService(contentSource(cfg), clock, cfg.ContentTTL),
			Media:   app.NewMediaService(mediaSource(cfg), clock, cfg.ContentTTL),
		},
		Jobs: jobs.NewRunner(postgres.NewLocker(db), store, clock, notify, ladder, code, coupons, feeds),
	}
	if err := a.bootstrapAdmin(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

// feedKey is the secret that seals feed access keys. Outside production a missing key falls back to one derived from
// the admin JWT secret, so local runs work; production config validation insists on a real one.
func feedKey(cfg config.Config) string {
	if cfg.FeedKey != "" {
		return cfg.FeedKey
	}
	slog.Warn("FEED_ENCRYPTION_KEY is not set: feed access keys are sealed with a key derived from ADMIN_JWT_SECRET_KEY")
	return "derived:" + cfg.AdminJWTSecret
}

func mixGateway(cfg config.Config) port.MixCodeGateway {
	if cfg.MixProvider == "http" {
		slog.Info("Mix Code: live client", "base_url", cfg.Mix.BaseURL, "program_id", cfg.Mix.ProgramID)
		return mixcode.NewClient(mixcode.Config{BaseURL: cfg.Mix.BaseURL, ProgramID: cfg.Mix.ProgramID, ProgramSecret: cfg.Mix.ProgramSecret, Timeout: cfg.Mix.Timeout})
	}
	slog.Warn("Mix Code: using the in-memory mock; codes are not checked with Coca-Cola")
	return mixcode.NewMock()
}

// contentSource is nil when no CMS is configured; the content endpoints then answer 503.
func contentSource(cfg config.Config) port.ContentSource {
	if cfg.Strapi.URL == "" {
		slog.Warn("STRAPI_URL is not set: /content answers 503")
		return nil
	}
	slog.Info("CMS content: reading from Strapi", "url", cfg.Strapi.URL)
	return strapi.NewClient(strapi.Config{BaseURL: cfg.Strapi.URL, Token: cfg.Strapi.Token, PublicURL: cfg.Strapi.PublicURL, Timeout: cfg.Strapi.Timeout})
}

// mediaStore is nil when no bucket is configured; POST /admin/uploads then answers 503.
func mediaStore(ctx context.Context, cfg config.Config) port.MediaStore {
	if cfg.MediaBucket == "" {
		slog.Warn("MEDIA_BUCKET is not set: POST /admin/uploads answers 503")
		return nil
	}
	gcs, err := mediastore.NewGCS(ctx, cfg.MediaBucket, cfg.MediaPublicBase)
	if err != nil {
		slog.Error("media bucket unavailable: POST /admin/uploads answers 503", "bucket", cfg.MediaBucket, "error", err)
		return nil
	}
	slog.Info("admin uploads: storing images in GCS", "bucket", cfg.MediaBucket)
	return gcs
}

// mediaSource is nil when no CMS is configured; /media then answers 503.
func mediaSource(cfg config.Config) port.MediaSource {
	if cfg.Strapi.URL == "" {
		return nil
	}
	return strapi.NewClient(strapi.Config{BaseURL: cfg.Strapi.URL, Token: cfg.Strapi.Token, PublicURL: cfg.Strapi.PublicURL, Timeout: cfg.Strapi.Timeout})
}

func otpSender(cfg config.Config) port.OTPSender {
	if cfg.OTPProvider == "infobip" {
		return sms.NewInfobipSender(sms.InfobipConfig{
			BaseURL: cfg.Infobip.BaseURL, APIKey: cfg.Infobip.APIKey, Sender: cfg.Infobip.Sender,
			PrincipalEntityID: cfg.Infobip.PrincipalEntityID, TemplateID: cfg.Infobip.TemplateID, Message: cfg.Infobip.Message,
		})
	}
	slog.Warn("OTP: using the log sender; codes are written to the log, not sent")
	return sms.LogSender{}
}

// bootstrapAdmin creates the first super admin from configuration when the programme has none.
func (a *App) bootstrapAdmin(ctx context.Context) error {
	email, pass := a.Config.BootstrapAdminEmail, a.Config.BootstrapAdminPassword
	if email == "" || pass == "" {
		return nil
	}
	created, err := a.Services.AdminAuth.Bootstrap(ctx, app.NewAdmin{Email: email, Name: "Programme admin", Password: pass})
	if err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}
	if created {
		slog.Info("created the first super admin", "email", email)
	}
	return nil
}

func (a *App) Router(swaggerEnabled bool) (*gin.Engine, error) {
	return httpapi.NewRouter(a.Services, httpapi.Options{
		BasePath: a.Config.BasePath, CORSOrigins: a.Config.CORSOrigins, TrustedProxies: a.Config.TrustedProxies, Tokens: a.Tokens, OpsAPIKey: a.Config.OpsAPIKey,
		AllowedHosts: a.Config.AllowedHosts, SessionActive: a.Services.Auth.SessionActive,
		InternalKey: a.Config.InternalAPIKey,
		RateLimit:   middleware.RateLimitConfig{Reads: a.Config.RateReadPerMin, Writes: a.Config.RateWritePerMin, InternalReads: a.Config.RateInternalReadPerMin, InternalWrites: a.Config.RateInternalWritePerMin, Window: time.Minute},
		Edge:        middleware.EdgeConfig{Enabled: a.Config.Edge.Enabled, GeoHeader: a.Config.Edge.GeoHeader, IPHeader: a.Config.Edge.IPHeader, ASNHeader: a.Config.Edge.ASNHeader},
		Ready: func(ctx context.Context) error {
			sqlDB, err := a.DB.DB()
			if err != nil {
				return err
			}
			pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return sqlDB.PingContext(pingCtx)
		},
		CampaignStart: a.Config.CampaignStart, CampaignEnd: a.Config.CampaignEnd, SwaggerEnabled: swaggerEnabled, ReleaseMode: a.Config.Env != "development",
	})
}

func (a *App) Close() {
	// Let Mix Code calls that outlived their request credit their Points before the pool goes away.
	drain, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a.Services.Code.Drain(drain)
	if sqlDB, err := a.DB.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

// pushSender delivers through Firebase when its service-account key is configured, and only logs otherwise.
// notifyTransports maps NOTIFY_TRANSPORT to the queue it uses; a nil queue means the API delivers notifications itself.
// A new transport is one more entry here.
var notifyTransports = map[string]func(context.Context, config.Config) (port.NotificationQueue, error){
	"inline": func(context.Context, config.Config) (port.NotificationQueue, error) { return nil, nil },
	"pubsub": func(ctx context.Context, cfg config.Config) (port.NotificationQueue, error) {
		slog.Info("notifications: queued through Pub/Sub", "project", cfg.Notify.PubsubProject, "topic", cfg.Notify.PubsubTopic)
		return pubsub.NewPublisher(ctx, pubsub.PublisherConfig{ProjectID: cfg.Notify.PubsubProject, Topic: cfg.Notify.PubsubTopic})
	},
}

func notifyOptions(ctx context.Context, cfg config.Config) ([]app.NotifyOption, error) {
	queue, err := notifyTransports[cfg.Notify.Transport](ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("NOTIFY_TRANSPORT %s: %w", cfg.Notify.Transport, err)
	}
	if queue == nil {
		return nil, nil
	}
	return []app.NotifyOption{app.WithNotificationQueue(queue)}, nil
}

func pushSender(cfg config.Config) (port.PushSender, error) {
	if cfg.Push.FCMServiceAccount == "" {
		return push.LogSender{}, nil
	}
	return push.NewFCMSender(context.Background(), []byte(cfg.Push.FCMServiceAccount), cfg.Push.SiteURL)
}
