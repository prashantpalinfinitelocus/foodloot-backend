// Package integration exercises the real use cases against a real PostgreSQL.
// Point FOODLOOT_TEST_DSN at a scratch database; without one the tests skip.
package integration

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/httpapi"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/mediastore"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/mixcode"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/postgres"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/push"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/platform/config"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/platform/database"
)

const otpCode = "123456"

var migrateOnce sync.Once

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type captureSMS struct {
	mu   sync.Mutex
	sent []string
	fail bool
}

func (s *captureSMS) Send(_ context.Context, m domain.Mobile, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return fmt.Errorf("sms provider down")
	}
	s.sent = append(s.sent, m.String())
	return nil
}

type env struct {
	t      *testing.T
	ctx    context.Context
	db     *gorm.DB
	store  *postgres.Store
	clock  *fakeClock
	sms    *captureSMS
	mix    *mixcode.Mock
	admin  app.Actor
	nextNo int

	auth     *app.AuthService
	profile  *app.ProfileService
	code     *app.CodeService
	wallet   *app.WalletService
	rewards  *app.RewardService
	claims   *app.ClaimService
	catalog  *app.CatalogAdminService
	coupons  *app.CouponAdminService
	feeds    *app.VoucherFeedService
	feedAPI  *fakeFeedAPI
	dash     *app.DashboardService
	notify   *app.NotificationService
	fraud    *app.FraudService
	settings *app.SettingsService
	uploads  *app.UploadService
	media    *mediastore.Memory

	adminAuth *app.AdminAuthService
	audit     *app.AuditService
	ladder    *app.PushLadderService
	metrics   *app.MetricsService
	tokens    *security.JWTIssuer
	reset     *app.LimitResetService
}

func newEnv(t *testing.T) *env {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := os.Getenv("FOODLOOT_TEST_DSN")
	if dsn == "" {
		t.Skip("FOODLOOT_TEST_DSN not set")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, parseDSN(t, dsn), 10*time.Second)
	require.NoError(t, err)
	migrateOnce.Do(func() { require.NoError(t, postgres.Migrate(db)) })
	truncateAll(t, db)

	clock := &fakeClock{t: time.Date(2027, 3, 1, 12, 0, 0, 0, domain.IST)}
	ids := security.UUIDGenerator{}
	store := postgres.NewStore(db)
	sms := &captureSMS{}
	mix := mixcode.NewMock()

	campaign := domain.CampaignWindow{End: time.Date(2027, 12, 31, 23, 59, 59, 0, domain.IST)}
	audit := app.NewAuditService(store, clock, ids)
	metrics := app.NewMetricsService(store, clock)
	fraud := app.NewFraudService(store, clock, ids, audit)
	coupons := app.NewCouponAdminService(store, clock, ids, audit)
	tokens := security.NewJWTIssuer("u-secret", "a-secret", "test")
	box, err := security.NewSecretBox("test-feed-secret-0123456789abcdef")
	require.NoError(t, err)
	feedAPI := &fakeFeedAPI{replies: map[string]feedReply{}}
	media := mediastore.NewMemory("https://media.example/bucket")
	e := &env{
		t: t, ctx: ctx, db: db, store: store, clock: clock, sms: sms, mix: mix,
		admin: app.Actor{ID: uuid.NewString(), Email: "admin@example.com", Role: domain.RoleSuperAdmin},
		auth: app.NewAuthService(store, sms, tokens, security.Secrets{}, clock, ids, fraud, metrics,
			app.AuthConfig{OTPPepper: "otp-pepper", AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour},
			app.WithOTPGenerator(func() (string, error) { return otpCode, nil })),
		profile:  app.NewProfileService(store, clock),
		code:     app.NewCodeService(store, mix, clock, ids, metrics, fraud, app.CodeConfig{Pepper: "code-pepper"}, app.WithCodeCampaign(campaign)),
		wallet:   app.NewWalletService(store, clock, time.Date(2027, 12, 31, 23, 59, 59, 0, domain.IST)),
		rewards:  app.NewRewardService(store, clock),
		claims:   app.NewClaimService(store, clock, ids, metrics, fraud, app.WithClaimCampaign(campaign)),
		catalog:  app.NewCatalogAdminService(store, clock, ids, audit),
		coupons:  coupons,
		feeds:    app.NewVoucherFeedService(store, clock, ids, audit, box, feedAPI, coupons),
		feedAPI:  feedAPI,
		dash:     app.NewDashboardService(store, clock, coupons),
		notify:   app.NewNotificationService(store, push.LogSender{}, clock, ids),
		fraud:    fraud,
		settings: app.NewSettingsService(store, audit),
		uploads:  app.NewUploadService(media, store, clock, ids, audit),
		media:    media,

		adminAuth: app.NewAdminAuthService(store, security.NewBcryptHasher(4), tokens, clock, ids, audit, 8*time.Hour),
		audit:     audit, metrics: metrics, tokens: tokens,
		reset:  app.NewLimitResetService(store, clock),
		ladder: app.NewPushLadderService(store, clock, ids, app.WithPushCampaign(campaign)),
	}
	return e
}

func parseDSN(t *testing.T, dsn string) config.DB {
	t.Helper()
	out := config.DB{MaxOpen: 30, MaxIdle: 5}
	for _, kv := range strings.Fields(dsn) {
		k, v, ok := strings.Cut(kv, "=")
		require.True(t, ok, "bad DSN part %q", kv)
		switch k {
		case "host":
			out.Host = v
		case "port":
			out.Port = v
		case "user":
			out.User = v
		case "password":
			out.Password = v
		case "dbname":
			out.Name = v
		case "sslmode":
			out.SSLMode = v
		}
	}
	return out
}

func truncateAll(t *testing.T, db *gorm.DB) {
	t.Helper()
	var tables []string
	require.NoError(t, db.Raw("SELECT tablename FROM pg_tables WHERE schemaname = 'public'").Scan(&tables).Error)
	if len(tables) > 0 {
		require.NoError(t, db.Exec("TRUNCATE TABLE "+strings.Join(tables, ", ")+" RESTART IDENTITY CASCADE").Error)
	}
}

// login signs a user in with the fixed OTP and, unless told otherwise, completes onboarding.
func (e *env) login(onboard bool) string {
	e.t.Helper()
	e.nextNo++
	mobile := fmt.Sprintf("98%08d", e.nextNo)
	e.clock.Advance(time.Minute) // clear the resend cooldown between users sharing no mobile
	require.NoError(e.t, e.auth.RequestOTP(e.ctx, mobile))
	sess, err := e.auth.VerifyOTP(e.ctx, mobile, otpCode)
	require.NoError(e.t, err)
	if onboard {
		_, err = e.profile.Onboard(e.ctx, sess.User.ID, domain.Onboarding{Name: "Test User", AcceptedTerms: true})
		require.NoError(e.t, err)
	}
	return sess.User.ID
}

// fund gives a user coins directly, standing in for a long history of earning.
func (e *env) fund(userID string, coins int64) {
	e.t.Helper()
	require.NoError(e.t, e.store.Atomic(e.ctx, func(r port.Repositories) error {
		w, err := r.Wallets.Lock(e.ctx, userID)
		if err != nil {
			return err
		}
		line := w.Credit(coins, domain.ReasonCodeRedeemed, "test", "fund", e.clock.Now())
		if err := r.Wallets.AddEntry(e.ctx, &line); err != nil {
			return err
		}
		return r.Wallets.Save(e.ctx, w)
	}))
}

func (e *env) balance(userID string) int64 {
	e.t.Helper()
	w, err := e.store.Repos().Wallets.Get(e.ctx, userID)
	require.NoError(e.t, err)
	return w.Balance
}

type catalog struct {
	partner domain.Partner
	bite    domain.Reward
	loot    domain.Reward
}

// seedCatalog creates one partner with a Bite reward (100 coins) and a Loot reward (3 coupons of Rs 3,333).
func (e *env) seedCatalog() catalog {
	e.t.Helper()
	p, err := e.catalog.CreatePartner(e.ctx, e.admin, app.PartnerInput{Slug: "dominos", Name: "Domino's", ShowLowStock: true, Active: true})
	require.NoError(e.t, err)
	now := e.clock.Now()
	bite, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{
		PartnerID: p.ID, Name: "Rs 20 off", Tier: domain.TierBite, OfferText: "Rs 20 off on orders above Rs 70",
		FaceValueINR: 20, CouponsPerClaim: 1, CoinCost: 100, StartsAt: now.Add(-time.Hour), EndsAt: now.AddDate(1, 0, 0), LowStockLevel: 5,
	})
	require.NoError(e.t, err)
	loot, err := e.catalog.CreateReward(e.ctx, e.admin, app.RewardInput{
		PartnerID: p.ID, Name: "Domino's Loot", Tier: domain.TierLoot, OfferText: "Rs 9,999 of pizza",
		FaceValueINR: 3333, CouponsPerClaim: 3, CoinCost: domain.LootCoinThreshold, StartsAt: now.Add(-time.Hour), EndsAt: now.AddDate(1, 0, 0),
	})
	require.NoError(e.t, err)
	return catalog{partner: *p, bite: *bite, loot: *loot}
}

// stock uploads and publishes n coupons for a reward.
func (e *env) stock(r domain.Reward, prefix string, n int) {
	e.t.Helper()
	var b strings.Builder
	b.WriteString("code,expiry\n")
	expiry := e.clock.Now().Add(domain.CouponValidity).In(domain.IST).Format("2006-01-02")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "%s%0*d,%s\n", prefix, 12-len(prefix), i, expiry) // 12 characters, the QSR maximum
	}
	batch, err := e.coupons.Upload(e.ctx, e.admin, r.ID, prefix+".csv", []byte(b.String()))
	require.NoError(e.t, err)
	require.Equal(e.t, n, batch.ValidRows)
	_, err = e.coupons.Publish(e.ctx, e.admin, batch.ID)
	require.NoError(e.t, err)
}

// router builds the real HTTP router on top of the same services the use-case tests use.
func (e *env) router() http.Handler { return e.routerWith(nil) }

// routerWith builds the router with the options the tests change on top of the defaults.
func (e *env) routerWith(tweak func(*httpapi.Options)) http.Handler {
	e.t.Helper()
	opts := httpapi.Options{
		BasePath: "/backend/api/v1", CORSOrigins: []string{"https://foodloot.example"}, Tokens: e.tokens,
		Ready:         func(context.Context) error { return nil },
		CampaignStart: time.Date(2027, 1, 1, 0, 0, 0, 0, domain.IST), CampaignEnd: time.Date(2027, 12, 31, 23, 59, 59, 0, domain.IST),
		SessionActive: e.auth.SessionActive,
	}
	if tweak != nil {
		tweak(&opts)
	}
	r, err := httpapi.NewRouter(httpapi.Services{
		Auth: e.auth, Profile: e.profile, Code: e.code, Wallet: e.wallet, Rewards: e.rewards, Claims: e.claims, Notify: e.notify,
		Metrics: e.metrics, Settings: e.settings, AdminAuth: e.adminAuth, Catalog: e.catalog, Coupons: e.coupons, Feeds: e.feeds, Dashboard: e.dash,
		Fraud: e.fraud, Audit: e.audit, Uploads: e.uploads, Content: app.NewContentService(stubContent{}, e.clock, time.Minute),
	}, opts)
	require.NoError(e.t, err)
	return r
}

// stubContent stands in for the CMS: one value per collection.
type stubContent struct{}

func (stubContent) Fetch(_ context.Context, c domain.ContentCollection) (any, error) {
	if c.Single {
		return map[string]any{"name": "Food Loot"}, nil
	}
	return []any{map[string]any{"slug": string(c.Key)}}, nil
}

type feedReply struct {
	payload port.FeedPayload
	err     error
}

// fakeFeedAPI stands in for a QSR's API: one canned reply per URL, remembering the key it was called with.
type fakeFeedAPI struct {
	mu       sync.Mutex
	replies  map[string]feedReply
	lastKey  string
	numCalls int
}

func (f *fakeFeedAPI) Fetch(_ context.Context, url, accessKey string) (port.FeedPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.numCalls++
	f.lastKey = accessKey
	r, ok := f.replies[url]
	if !ok {
		return port.FeedPayload{}, fmt.Errorf("no such feed")
	}
	return r.payload, r.err
}

func (f *fakeFeedAPI) serve(url, name, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[url] = feedReply{payload: port.FeedPayload{Name: name, Data: []byte(body)}}
}

func (f *fakeFeedAPI) fail(url string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[url] = feedReply{err: err}
}
