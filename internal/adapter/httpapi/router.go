package httpapi

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
)

// Services is the set of use cases the HTTP layer can call.
type Services struct {
	Auth      *app.AuthService
	Profile   *app.ProfileService
	Code      *app.CodeService
	Reset     *app.LimitResetService
	Wallet    *app.WalletService
	Rewards   *app.RewardService
	Claims    *app.ClaimService
	Notify    *app.NotificationService
	Metrics   *app.MetricsService
	Settings  *app.SettingsService
	AdminAuth *app.AdminAuthService
	Catalog   *app.CatalogAdminService
	Coupons   *app.CouponAdminService
	Feeds     *app.VoucherFeedService
	Dashboard *app.DashboardService
	Fraud     *app.FraudService
	Audit     *app.AuditService
	Content   *app.ContentService
	Media     *app.MediaService
	Uploads   *app.UploadService
}

type Options struct {
	BasePath       string
	CORSOrigins    []string
	TrustedProxies []string
	Edge           middleware.EdgeConfig // load balancer headers: client IP, geo, ASN
	Tokens         port.TokenIssuer
	Ready          func(ctx context.Context) error
	CampaignStart  time.Time
	CampaignEnd    time.Time
	SwaggerEnabled bool
	InternalKey    string   // shared with the website; its calls get the internal rate allowance
	AllowedHosts   []string // Host values the API answers to; empty turns the check off
	RateLimit      middleware.RateLimitConfig
	SessionActive  middleware.SessionCheck // lets a logout end an access token at once
	OpsAPIKey      string                  // protects /ops; empty leaves /ops off
	ReleaseMode    bool                    // quiet Gin: no route dump, no debug logging
}

type Handlers struct {
	svc  Services
	opts Options
}

// NewRouter builds the engine. All endpoints live under opts.BasePath; probes and Swagger sit beside it.
func NewRouter(svc Services, opts Options) (*gin.Engine, error) {
	if opts.ReleaseMode {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	if err := r.SetTrustedProxies(opts.TrustedProxies); err != nil {
		return nil, err
	}
	r.RemoveExtraSlash = true
	r.HandleMethodNotAllowed = true
	r.Use(middleware.WithRequestID(), middleware.EdgeHeaders(opts.Edge), middleware.Recover(), middleware.AccessLog(), middleware.SecurityHeaders(),
		middleware.HostAllowList(opts.AllowedHosts), middleware.RequireHTTPS(), middleware.CORS(opts.CORSOrigins),
		middleware.InternalCaller(opts.InternalKey), middleware.BlanketRateLimit(opts.RateLimit),
		middleware.BodyLimit(middleware.MaxJSONBody, multipartRoutes(opts.BasePath)...), middleware.RequireJSON(multipartRoutes(opts.BasePath)...))
	r.NoRoute(func(c *gin.Context) { fail(c, notFoundErr()) })
	r.NoMethod(middleware.MethodNotAllowed)

	h := &Handlers{svc: svc, opts: opts}
	r.GET("/healthz", h.healthz)
	r.GET("/readyz", h.readyz)
	if opts.SwaggerEnabled {
		r.GET(strings.TrimRight(opts.BasePath, "/")+"/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	api := r.Group(opts.BasePath, middleware.RequireUUIDQuery("partner_id", "reward_id", "batch_id", "actor_id"))
	h.registerPublic(api)
	h.registerUser(api.Group("", middleware.RequireUser(opts.Tokens, opts.SessionActive), middleware.BlanketRateLimitPerUser(opts.RateLimit, middleware.UserID)))
	h.registerAdmin(api.Group("/admin"))
	if opts.OpsAPIKey != "" {
		h.registerOps(api.Group("/ops", middleware.RateLimit(30, time.Minute), middleware.RequireAPIKey(opts.OpsAPIKey)))
	}
	return r, nil
}

// multipartRoutes are the only routes that take a multipart upload instead of JSON; they set their own size limits.
// Keep this in step with the routes registered below (router_test.go checks each one exists).
func multipartRoutes(basePath string) []string {
	return []string{path.Join(basePath, "/admin/uploads"), path.Join(basePath, "/admin/coupon-batches")}
}

func (h *Handlers) registerPublic(api *gin.RouterGroup) {
	api.GET("/config", h.config)
	api.GET("/content", middleware.RateLimit(120, time.Minute), h.content)
	api.GET("/content/:key", middleware.RateLimit(120, time.Minute), h.contentOne)
	api.GET("/media", middleware.RateLimit(120, time.Minute), h.media)
	api.POST("/track/:event", middleware.RateLimit(120, time.Minute), h.track)

	auth := api.Group("/auth", middleware.RateLimit(30, time.Minute))
	// Per-IP caps on top of the per-mobile rules, so one address cannot spray many numbers or guess many codes.
	auth.POST("/otp/request", middleware.RateLimit(10, time.Minute), h.requestOTP)
	auth.POST("/otp/verify", middleware.RateLimit(20, time.Minute), h.verifyOTP)
	auth.POST("/refresh", h.refresh)
	auth.POST("/logout", h.logout)
}

func (h *Handlers) registerUser(u *gin.RouterGroup) {
	u.GET("/me", h.me)
	u.POST("/me/update", h.updateProfile)
	u.POST("/me/onboarding", h.onboard)
	u.PUT("/me/address", h.setAddress)
	u.GET("/me/answers", h.profileAnswers)
	u.PUT("/me/answers", h.saveProfileAnswers)
	u.POST("/me/devices", h.registerDevice)
	u.POST("/me/devices/remove", h.removeDevice)

	// Per user first (a shared mobile-network IP must not lock people out), then per IP as a backstop. The daily rules
	// (1 valid a day and 9 a month, 5 rejected, 24 hour block) live in the database; this only keeps a burst from reaching Mix Code.
	u.POST("/codes/redeem", middleware.RateLimitPerUser(10, time.Minute), middleware.RateLimit(30, time.Minute), h.redeem)
	u.GET("/codes/allowance", middleware.RateLimitPerUser(60, time.Minute), h.codeAllowance)
	u.GET("/codes/redeem/:key", middleware.RateLimit(120, time.Minute), h.redeemStatus)
	u.GET("/wallet", h.wallet)
	u.GET("/wallet/entries", h.walletEntries)

	u.GET("/partners", h.partners)
	u.GET("/home/partners", h.homePartners)
	u.GET("/rewards", h.rewards)
	u.GET("/rewards/:id", h.reward)
	u.POST("/rewards/:id/claim", middleware.RateLimit(30, time.Minute), h.claim)
	u.GET("/loot", h.loot)
	u.POST("/loot/claim", middleware.RateLimit(30, time.Minute), h.claimLoot)
	u.GET("/wins", h.wins)
}

func (h *Handlers) registerAdmin(a *gin.RouterGroup) {
	a.POST("/auth/login", middleware.RateLimit(10, time.Minute), h.adminLogin)

	secured := a.Group("", middleware.RequireAdmin(h.opts.Tokens, h.lookupAdmin), middleware.BlanketRateLimitPerUser(h.opts.RateLimit, func(c *gin.Context) string { return middleware.Admin(c).ID }))
	secured.GET("/me", h.adminMe)
	secured.GET("/users", h.adminUsers)
	secured.POST("/users", h.createAdmin)
	secured.POST("/users/:id/update", h.updateAdmin)
	secured.GET("/audit-logs", h.auditLogs)
	secured.GET("/options", h.options)
	secured.GET("/settings", h.getSettings)
	secured.PUT("/settings", h.updateSettings)

	secured.GET("/partners", h.adminPartners)
	secured.POST("/partners", h.createPartner)
	secured.PUT("/partners/:id", h.updatePartner)
	secured.POST("/partners/:id/delete", h.deletePartner)
	secured.POST("/uploads", middleware.RateLimit(60, time.Minute), h.uploadImage)
	secured.GET("/rewards", h.adminRewards)
	secured.POST("/rewards", h.createReward)
	secured.GET("/rewards/:id", h.adminReward)
	secured.PUT("/rewards/:id", h.updateReward)
	secured.POST("/rewards/:id/delete", h.deleteReward)
	secured.POST("/rewards/:id/pause", h.pauseReward())
	secured.POST("/rewards/:id/resume", h.resumeReward())

	secured.POST("/coupon-batches", h.uploadBatch)
	secured.GET("/coupon-batches", h.listBatches)
	secured.GET("/coupon-batches/:id", h.getBatch)
	secured.GET("/coupon-batches/:id/errors.csv", h.batchErrors)
	secured.POST("/coupon-batches/:id/publish", h.publishBatch)
	secured.POST("/coupon-batches/:id/cancel", h.cancelBatch)
	secured.POST("/coupon-batches/:id/delete", h.deleteBatch)
	secured.GET("/coupons", h.listCoupons)
	secured.GET("/coupons/lookup", h.lookupCoupon)
	secured.POST("/coupon-removals", h.removeCoupons)
	secured.POST("/coupon-removals/:id/undo", h.undoRemoval)
	secured.GET("/stock", h.stock)
	secured.POST("/voucher-feeds", h.createFeed)
	secured.GET("/voucher-feeds", h.listFeeds)
	secured.POST("/voucher-feeds/:id/delete", h.deleteFeed)
	secured.POST("/voucher-feeds/:id/sync", h.syncFeed)

	secured.GET("/dashboard/kpis", h.kpis)
	secured.GET("/dashboard/alerts", h.alerts)
	secured.GET("/reports/voucher", h.voucherReport)
	secured.GET("/reports/:period", h.report)

	secured.GET("/notifications", h.notifications)

	secured.GET("/fraud/flags", h.flags)
	secured.POST("/fraud/flags/:id/review", h.reviewFlag)
}

func (h *Handlers) lookupAdmin(ctx context.Context, id string) (middleware.AdminIdentity, bool) {
	a, err := h.svc.AdminAuth.Me(ctx, id)
	if err != nil || !a.Active {
		return middleware.AdminIdentity{}, false
	}
	return middleware.AdminIdentity{ID: a.ID, Email: a.Email, Role: a.Role}, true
}

// registerOps holds endpoints for operations staff and scripts, protected by the X-API-Key header instead of a login.
func (h *Handlers) registerOps(o *gin.RouterGroup) {
	o.POST("/users/reset-daily-limit", h.resetDailyLimit)
}
