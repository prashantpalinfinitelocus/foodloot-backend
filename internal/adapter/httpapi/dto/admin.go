package dto

import (
	"net/url"
	"time"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type AdminLoginRequest struct {
	Email    string `json:"email" binding:"required,email" example:"ops@infinitelocus.com"`
	Password string `json:"password" binding:"required"`
}

type AdminResponse struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	Role        string     `json:"role" enums:"super_admin,coupon_manager,fraud_reviewer,tccc_viewer"`
	Active      bool       `json:"active"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

func AdminFrom(a domain.AdminUser) AdminResponse {
	return AdminResponse{ID: a.ID, Email: a.Email, Name: a.Name, Role: string(a.Role), Active: a.Active, LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt}
}

type AdminSessionResponse struct {
	AccessToken string        `json:"access_token"`
	ExpiresAt   time.Time     `json:"expires_at"`
	Admin       AdminResponse `json:"admin"`
}

type CreateAdminRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Name     string `json:"name" binding:"required,max=120"`
	Password string `json:"password" binding:"required,min=10"`
	Role     string `json:"role" binding:"required,oneof=super_admin coupon_manager fraud_reviewer tccc_viewer"`
}

type UpdateAdminRequest struct {
	Name     *string `json:"name,omitempty"`
	Role     *string `json:"role,omitempty" binding:"omitempty,oneof=super_admin coupon_manager fraud_reviewer tccc_viewer"`
	Active   *bool   `json:"active,omitempty"`
	Password *string `json:"password,omitempty" binding:"omitempty,min=10"`
}

type PartnerRequest struct {
	Slug    string `json:"slug" binding:"required,max=60" example:"dominos"`
	Name    string `json:"name" binding:"required,max=120" example:"Domino's"`
	LogoURL string `json:"logo_url" binding:"max=500"`
	// OrderURL is the https link the voucher screen's "Order on <partner>" button opens.
	OrderURL         string            `json:"order_url" binding:"max=500" example:"https://www.dominos.co.in/order"`
	BrandColor       string            `json:"brand_color" binding:"max=16"`
	ShowLowStock     bool              `json:"show_low_stock"`
	Active           bool              `json:"active"`
	CouponFileLayout map[string]string `json:"coupon_file_layout,omitempty"`
}

type AdminPartnerResponse struct {
	PartnerResponse
	ShowLowStock     bool              `json:"show_low_stock"`
	Active           bool              `json:"active"`
	CouponFileLayout map[string]string `json:"coupon_file_layout,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
}

func AdminPartnerFrom(p domain.Partner) AdminPartnerResponse {
	return AdminPartnerResponse{PartnerResponse: PartnerFrom(p), ShowLowStock: p.ShowLowStock, Active: p.Active, CouponFileLayout: p.CouponFileLayout, CreatedAt: p.CreatedAt}
}

type RewardRequest struct {
	PartnerID       string `json:"partner_id" binding:"required,uuid"`
	Name            string `json:"name" binding:"required,max=120" example:"Rs 20 off"`
	Tier            string `json:"tier" binding:"required,oneof=treat bite feast loot"`
	OfferText       string `json:"offer_text" binding:"required,max=300" example:"Rs 20 off on orders above Rs 70"`
	Subtitle        string `json:"subtitle" binding:"max=120" example:"+ Rs 100 Paytm cashback"`
	MinimumOrder    string `json:"minimum_order" binding:"max=120" example:"Rs 399 before taxes"`
	FaceValueINR    int64  `json:"face_value_inr" binding:"required,min=1" example:"20"`
	CouponsPerClaim int    `json:"coupons_per_claim" binding:"required,min=1,max=10" example:"1"`
	CoinCost        int64  `json:"coin_cost" binding:"required,min=1" example:"100"`
	DailyLimit      *int   `json:"daily_limit,omitempty" binding:"omitempty,min=1"`
	MonthlyLimit    *int   `json:"monthly_limit,omitempty" binding:"omitempty,min=1"`
	Terms           string `json:"terms"`
	// ImageURL is the card image (JPG, 1200 x 800). Until it and the terms are set the reward shows on Overview as waiting for details.
	ImageURL string `json:"image_url" binding:"max=500"`
	// Regions is where the reward is offered: all, south_west and/or north_east. Empty means all.
	Regions       []string  `json:"regions" binding:"dive,oneof=all south_west north_east"`
	StartsAt      time.Time `json:"starts_at" binding:"required"`
	EndsAt        time.Time `json:"ends_at" binding:"required"`
	LowStockLevel int       `json:"low_stock_level" binding:"min=0" example:"100"`
	SortOrder     int       `json:"sort_order"`
}

func (r RewardRequest) Input() app.RewardInput {
	return app.RewardInput{
		PartnerID: r.PartnerID, Name: r.Name, Tier: domain.Tier(r.Tier), OfferText: r.OfferText, Subtitle: r.Subtitle, MinimumOrder: r.MinimumOrder, FaceValueINR: r.FaceValueINR,
		CouponsPerClaim: r.CouponsPerClaim, CoinCost: r.CoinCost, DailyLimit: r.DailyLimit, MonthlyLimit: r.MonthlyLimit, Terms: r.Terms, ImageURL: r.ImageURL, Regions: regionGroups(r.Regions),
		StartsAt: r.StartsAt, EndsAt: r.EndsAt, LowStockLevel: r.LowStockLevel, SortOrder: r.SortOrder,
	}
}

func regionGroups(in []string) []domain.RegionGroup {
	out := make([]domain.RegionGroup, len(in))
	for i, v := range in {
		out[i] = domain.RegionGroup(v)
	}
	return out
}

type AdminRewardResponse struct {
	ID              string    `json:"id"`
	PartnerID       string    `json:"partner_id"`
	Name            string    `json:"name"`
	Tier            string    `json:"tier"`
	OfferText       string    `json:"offer_text"`
	Subtitle        string    `json:"subtitle"`
	MinimumOrder    string    `json:"minimum_order"`
	FaceValueINR    int64     `json:"face_value_inr"`
	CouponsPerClaim int       `json:"coupons_per_claim"`
	CoinCost        int64     `json:"coin_cost"`
	DailyLimit      *int      `json:"daily_limit,omitempty"`
	MonthlyLimit    *int      `json:"monthly_limit,omitempty"`
	Terms           string    `json:"terms"`
	ImageURL        string    `json:"image_url"`
	DetailsComplete bool      `json:"details_complete"`
	Regions         []string  `json:"regions" enums:"all,south_west,north_east"`
	StartsAt        time.Time `json:"starts_at"`
	EndsAt          time.Time `json:"ends_at"`
	// Status is what the admin list shows: paused beats ended, scheduled, sold_out, live (in that order).
	Status string `json:"status" enums:"live,paused,sold_out,scheduled,ended"`
	// Paused is whether the admin paused it (the pause/resume button's state), whatever Status says.
	Paused        bool      `json:"paused"`
	LowStockLevel int       `json:"low_stock_level"`
	SortOrder     int       `json:"sort_order"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func AdminRewardFrom(r domain.Reward, status domain.AdminRewardStatus) AdminRewardResponse {
	return AdminRewardResponse{
		ID: r.ID, PartnerID: r.PartnerID, Name: r.Name, Tier: string(r.Tier), OfferText: r.OfferText, Subtitle: r.Subtitle, MinimumOrder: r.MinimumOrder, FaceValueINR: r.FaceValueINR,
		CouponsPerClaim: r.CouponsPerClaim, CoinCost: r.CoinCost, DailyLimit: r.DailyLimit, MonthlyLimit: r.MonthlyCap(), Terms: r.Terms, ImageURL: r.ImageURL, DetailsComplete: len(r.MissingDetails()) == 0, Regions: regionTags(r.Regions),
		StartsAt: r.StartsAt, EndsAt: r.EndsAt, Status: string(status), Paused: r.Status == domain.RewardPaused, LowStockLevel: r.LowStockLevel, SortOrder: r.SortOrder, UpdatedAt: r.UpdatedAt,
	}
}

type BatchResponse struct {
	ID         string            `json:"id"`
	RewardID   string            `json:"reward_id,omitempty"`
	PartnerID  string            `json:"partner_id"`
	FileName   string            `json:"file_name"`
	Source     string            `json:"source" enums:"file,api"`
	UploadedBy string            `json:"uploaded_by,omitempty"`
	FeedID     string            `json:"feed_id,omitempty"`
	Status     string            `json:"status" enums:"staged,published,cancelled"`
	TotalRows  int               `json:"total_rows"`
	ValidRows  int               `json:"valid_rows"`
	ErrorRows  int               `json:"error_rows"`
	Errors     []domain.RowError `json:"errors,omitempty"`
	// Samples are the first ready rows in file order, numbered by file row like errors.
	Samples []domain.SampleRow `json:"samples,omitempty"`
	// Rewards is the ready-to-publish count per reward; a file can hold several.
	Rewards     []domain.BatchReward `json:"rewards,omitempty"`
	CreatedAt   time.Time            `json:"created_at"`
	PublishedAt *time.Time           `json:"published_at,omitempty"`
}

func BatchFrom(b domain.CouponBatch) BatchResponse {
	return BatchResponse{
		ID: b.ID, RewardID: b.RewardID, PartnerID: b.PartnerID, FileName: b.FileName, Source: string(b.Source), UploadedBy: b.UploadedBy, FeedID: b.FeedID,
		Status: string(b.Status), TotalRows: b.TotalRows, ValidRows: b.ValidRows, ErrorRows: b.ErrorRows, Errors: b.Errors, Samples: b.Samples, Rewards: b.Rewards,
		CreatedAt: b.CreatedAt, PublishedAt: b.PublishedAt,
	}
}

type AdminCouponResponse struct {
	ID        string     `json:"id"`
	RewardID  string     `json:"reward_id"`
	PartnerID string     `json:"partner_id"`
	BatchID   string     `json:"batch_id,omitempty"`
	Code      string     `json:"code"`
	Status    string     `json:"status" enums:"staged,available,reserved,issued,expired,removed"`
	ExpiresAt time.Time  `json:"expires_at"`
	IssuedAt  *time.Time `json:"issued_at,omitempty"`
}

func AdminCouponFrom(c domain.Coupon) AdminCouponResponse {
	return AdminCouponResponse{ID: c.ID, RewardID: c.RewardID, PartnerID: c.PartnerID, BatchID: c.BatchID, Code: c.Code, Status: string(c.Status), ExpiresAt: c.ExpiresAt, IssuedAt: c.IssuedAt}
}

// CouponEventResponse is one step in a voucher's status history.
type CouponEventResponse struct {
	Status string    `json:"status" enums:"staged,available,reserved,issued,expired,removed"`
	Label  string    `json:"label" example:"Uploaded"` // staged reads as Uploaded: it is the upload event
	At     time.Time `json:"at"`
	Note   string    `json:"note,omitempty"`
}

// LookupBatchResponse says which upload a voucher came from.
type LookupBatchResponse struct {
	ID         string     `json:"id"`
	FileName   string     `json:"file_name"`
	Source     string     `json:"source" enums:"file,api"`
	UploadedAt time.Time  `json:"uploaded_at"`
	UploadedBy string     `json:"uploaded_by,omitempty"`
	Published  *time.Time `json:"published_at,omitempty"`
}

type LookupResponse struct {
	Coupon     AdminCouponResponse  `json:"coupon"`
	Status     string               `json:"status" enums:"staged,available,reserved,issued,expired,removed"`
	RewardName string               `json:"reward_name"`
	Partner    string               `json:"partner"`
	ExpiresAt  time.Time            `json:"expires_at"`
	Batch      *LookupBatchResponse `json:"batch,omitempty"`
	// The fields below are set only when the voucher was issued.
	UserMobile string                `json:"user_mobile,omitempty" example:"98XXXXXX10"`
	IssuedAt   *time.Time            `json:"issued_at,omitempty"`
	PointsPaid *int64                `json:"points_paid,omitempty"`
	ClaimID    string                `json:"claim_id,omitempty" example:"FL-2707-88412"`
	LootSetID  string                `json:"loot_set_id,omitempty" example:"LS-0041"`
	History    []CouponEventResponse `json:"history"`
}

func LookupFrom(l app.CouponLookup) LookupResponse {
	out := LookupResponse{
		Coupon: AdminCouponFrom(l.Coupon), Status: string(l.Status), RewardName: l.RewardName, Partner: l.Partner, ExpiresAt: l.Coupon.ExpiresAt,
		UserMobile: l.UserMobile, IssuedAt: l.Coupon.IssuedAt, ClaimID: l.ClaimRef, LootSetID: l.LootSetRef,
		History: make([]CouponEventResponse, len(l.History)),
	}
	if l.ClaimRef != "" {
		out.PointsPaid = &l.PointsPaid
	}
	if b := l.Batch; b != nil {
		out.Batch = &LookupBatchResponse{ID: b.ID, FileName: b.FileName, Source: string(b.Source), UploadedAt: b.CreatedAt, UploadedBy: l.UploadedBy, Published: b.PublishedAt}
	}
	for i, e := range l.History {
		label := e.Status.Label()
		if e.Status == domain.CouponStaged {
			label = "Uploaded"
		}
		out.History[i] = CouponEventResponse{Status: string(e.Status), Label: label, At: e.At, Note: e.Note}
	}
	return out
}

type RemovalRequest struct {
	Scope string `json:"scope" binding:"required,oneof=code batch reward partner"`
	Ref   string `json:"ref" binding:"required,max=100"`
}

type RemovalResponse struct {
	ID        string     `json:"id"`
	Scope     string     `json:"scope"`
	Ref       string     `json:"ref"`
	Removed   int        `json:"removed"`
	CreatedAt time.Time  `json:"created_at"`
	UndoneAt  *time.Time `json:"undone_at,omitempty"`
}

func RemovalFrom(r domain.CouponRemoval) RemovalResponse {
	return RemovalResponse{ID: r.ID, Scope: string(r.Scope), Ref: r.ScopeRef, Removed: r.Removed, CreatedAt: r.CreatedAt, UndoneAt: r.UndoneAt}
}

type StockResponse struct {
	RewardID     string   `json:"reward_id"`
	RewardName   string   `json:"reward_name"`
	PartnerID    string   `json:"partner_id"`
	PartnerName  string   `json:"partner_name"`
	Tier         string   `json:"tier"`
	Available    int      `json:"available"`
	ExpiringSoon int      `json:"expiring_within_14_days"`
	LowLevel     int      `json:"low_stock_level"`
	Low          bool     `json:"low"`
	DaysLeft     *float64 `json:"days_of_stock_left,omitempty"`
}

func StockFrom(s app.StockSummary) StockResponse {
	return StockResponse{
		RewardID: s.RewardID, RewardName: s.RewardName, PartnerID: s.PartnerID, PartnerName: s.PartnerName, Tier: string(s.Tier),
		Available: s.Available, ExpiringSoon: s.ExpiringSoon, LowLevel: s.LowStockLevel, Low: s.Low, DaysLeft: s.DaysLeft,
	}
}

type KPIResponse struct {
	Current  port.KPIReport `json:"current"`
	Previous port.KPIReport `json:"previous"`
}

// AlertActionResponse is the button on an Overview item. Target is a route hint for the admin UI, not an API path.
type AlertActionResponse struct {
	Label  string `json:"label" example:"Add vouchers"`
	Target string `json:"target" example:"rewards/0b0f.../vouchers"`
}

// AlertResponse is one Overview to-do. Group sorts it into Urgent, Keep an eye on or Done today; the list arrives in
// that order. Severity and Message are the older fields, kept for existing clients.
type AlertResponse struct {
	Group    string              `json:"group" enums:"urgent,watch,done"`
	Kind     string              `json:"kind" enums:"sold_out,stock_running_out,low_stock,expiring_soon,failed_upload,reward_needs_details,reward_ends_soon,feed_not_synced,upload_published,feed_synced"`
	Title    string              `json:"title" example:"Domino's Rs 100 off runs out in 2 days"`
	Detail   string              `json:"detail,omitempty"`
	Action   AlertActionResponse `json:"action"`
	Ref      string              `json:"ref,omitempty"`
	Severity string              `json:"severity" enums:"info,warning,critical"`
	Message  string              `json:"message"`
}

func AlertFrom(a app.Alert) AlertResponse {
	return AlertResponse{
		Group: string(a.Group), Kind: a.Kind, Title: a.Title, Detail: a.Detail, Action: AlertActionResponse{Label: a.Action.Label, Target: a.Action.Target},
		Ref: a.Ref, Severity: string(a.Severity), Message: a.Message,
	}
}

type FlagResponse struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	SubjectType string         `json:"subject_type"`
	SubjectRef  string         `json:"subject_ref"`
	Details     map[string]any `json:"details,omitempty"`
	Status      string         `json:"status" enums:"open,confirmed,dismissed"`
	Note        string         `json:"note,omitempty"`
	ReviewedAt  *time.Time     `json:"reviewed_at,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}

func FlagFrom(f domain.FraudFlag) FlagResponse {
	return FlagResponse{ID: f.ID, Kind: string(f.Kind), SubjectType: f.SubjectType, SubjectRef: f.SubjectRef, Details: f.Details, Status: string(f.Status), Note: f.Note, ReviewedAt: f.ReviewedAt, CreatedAt: f.CreatedAt}
}

type ReviewRequest struct {
	Outcome string `json:"outcome" binding:"required,oneof=confirmed dismissed"`
	Note    string `json:"note" binding:"max=1000"`
}

type AuditResponse struct {
	ID         string         `json:"id"`
	ActorEmail string         `json:"actor_email"`
	Action     string         `json:"action"`
	EntityType string         `json:"entity_type"`
	EntityID   string         `json:"entity_id"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
}

func AuditFrom(e domain.AuditEntry) AuditResponse {
	return AuditResponse{ID: e.ID, ActorEmail: e.ActorEmail, Action: e.Action, EntityType: e.EntityType, EntityID: e.EntityID, Metadata: e.Metadata, CreatedAt: e.CreatedAt}
}

type SettingsRequest struct {
	StreaksEnabled bool   `json:"streaks_enabled"`
	CoinName       string `json:"coin_name" binding:"required,max=30" example:"sips"`
	SupportEmail   string `json:"support_email" binding:"omitempty,email"`
	SupportPhone   string `json:"support_phone" binding:"max=30"`
	SupportURL     string `json:"support_url" binding:"max=300"`
}

type SettingsResponse struct {
	StreaksEnabled bool   `json:"streaks_enabled"`
	CoinName       string `json:"coin_name"`
	SupportEmail   string `json:"support_email,omitempty"`
	SupportPhone   string `json:"support_phone,omitempty"`
	SupportURL     string `json:"support_url,omitempty"`
}

func SettingsFrom(s domain.Settings) SettingsResponse {
	return SettingsResponse{StreaksEnabled: s.StreaksEnabled, CoinName: s.CoinName, SupportEmail: s.SupportEmail, SupportPhone: s.SupportPhone, SupportURL: s.SupportURL}
}

// OptionResponse is one selectable value and its label.
type OptionResponse struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// OptionsResponse is everything the admin UI would otherwise hardcode.
type OptionsResponse struct {
	Tiers           []TierConfig     `json:"tiers"`
	Regions         []OptionResponse `json:"regions"`
	RewardStatuses  []OptionResponse `json:"reward_statuses"`
	VoucherStatuses []OptionResponse `json:"voucher_statuses"`
	ReportPeriods   []OptionResponse `json:"report_periods"`
}

func optionsFrom(in []domain.Option) []OptionResponse {
	out := make([]OptionResponse, len(in))
	for i, o := range in {
		out[i] = OptionResponse{Value: o.Value, Label: o.Label}
	}
	return out
}

// AdminOptions assembles the option lists from their single definitions in the domain.
func AdminOptions() OptionsResponse {
	regions := make([]OptionResponse, 0, 3)
	for _, g := range domain.RegionGroupOptions() {
		regions = append(regions, OptionResponse{Value: string(g.Value), Label: g.Label})
	}
	return OptionsResponse{
		Tiers: TiersConfig(), Regions: regions, RewardStatuses: optionsFrom(domain.RewardStatusOptions),
		VoucherStatuses: optionsFrom(domain.VoucherStatusOptions), ReportPeriods: optionsFrom(domain.ReportPeriodOptions),
	}
}

// FeedRequest registers a QSR API link. The access key is write-only: no response ever carries it.
type FeedRequest struct {
	PartnerID string `json:"partner_id" binding:"required,uuid"`
	RewardID  string `json:"reward_id" binding:"omitempty,uuid"`
	Name      string `json:"name" binding:"max=120" example:"Domino's API"`
	URL       string `json:"url" binding:"required,max=1000" example:"https://api.partner.example/vouchers"`
	AccessKey string `json:"access_key" binding:"required,max=500"`
}

type FeedResponse struct {
	ID        string `json:"id"`
	PartnerID string `json:"partner_id"`
	RewardID  string `json:"reward_id,omitempty"`
	Name      string `json:"name"`
	// URL is shown without its query string or credentials, which may carry secrets.
	URL          string     `json:"url"`
	HasAccessKey bool       `json:"has_access_key"`
	Active       bool       `json:"active"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	// HoursSinceSync is how stale the feed is (since creation if it never synced); the Overview alert fires at 24.
	HoursSinceSync int       `json:"hours_since_sync"`
	LastError      string    `json:"last_error,omitempty"`
	LastNew        int       `json:"last_new_vouchers"`
	CreatedAt      time.Time `json:"created_at"`
}

func FeedFrom(f domain.VoucherFeed, now time.Time) FeedResponse {
	shown := f.URL
	if u, err := url.Parse(f.URL); err == nil {
		u.RawQuery, u.User = "", nil
		shown = u.String()
	}
	return FeedResponse{
		ID: f.ID, PartnerID: f.PartnerID, RewardID: f.RewardID, Name: f.Name, URL: shown, HasAccessKey: f.AccessKeySealed != "", Active: f.Active,
		LastSyncedAt: f.LastSyncedAt, HoursSinceSync: int(f.SyncAge(now).Hours()), LastError: f.LastError, LastNew: f.LastNew, CreatedAt: f.CreatedAt,
	}
}

// UploadResponse is a stored image: paste Url into a partner's logo_url or a reward's image_url.
type UploadResponse struct {
	URL         string `json:"url" example:"https://storage.googleapis.com/bucket/admin-uploads/2027/0b8c.png"`
	Name        string `json:"name" example:"dominos-logo.png"`
	ContentType string `json:"content_type" example:"image/png"`
	Size        int    `json:"size" example:"48213"`
}

func UploadFrom(u app.UploadedImage) UploadResponse {
	return UploadResponse{URL: u.URL, Name: u.Name, ContentType: u.ContentType, Size: u.Size}
}

// DeleteResponse says what a delete removed.
type DeleteResponse struct {
	ID             string `json:"id"`
	Deleted        bool   `json:"deleted"`
	CouponsDeleted int64  `json:"coupons_deleted"`
	ClaimsDeleted  int64  `json:"claims_deleted"`
	BatchesDeleted int64  `json:"batches_deleted"`
}

func DeleteFrom(r app.DeleteResult) DeleteResponse {
	return DeleteResponse{ID: r.ID, Deleted: true, CouponsDeleted: r.CouponsDeleted, ClaimsDeleted: r.ClaimsDeleted, BatchesDeleted: r.BatchesDeleted}
}

type DeliveryResponse struct {
	Attempt   int       `json:"attempt"`
	Channel   string    `json:"channel" enums:"inline,queue"`
	Outcome   string    `json:"outcome" enums:"sent,retry,failed,skipped"`
	Devices   int       `json:"devices"`
	Delivered int       `json:"delivered"`
	Error     string    `json:"error,omitempty"`
	At        time.Time `json:"at"`
}

type NotificationResponse struct {
	ID         string             `json:"id"`
	UserID     string             `json:"user_id"`
	Kind       string             `json:"kind"`
	Title      string             `json:"title"`
	Body       string             `json:"body"`
	Status     string             `json:"status" enums:"pending,sent,failed,skipped"`
	Attempts   int                `json:"attempts"`
	SendAfter  time.Time          `json:"send_after"`
	SentAt     *time.Time         `json:"sent_at,omitempty"`
	CreatedAt  time.Time          `json:"created_at"`
	Deliveries []DeliveryResponse `json:"deliveries"`
}

func NotificationFrom(n app.NotificationView) NotificationResponse {
	out := NotificationResponse{
		ID: n.ID, UserID: n.UserID, Kind: string(n.Kind), Title: n.Title, Body: n.Body, Status: string(n.Status), Attempts: n.Attempts,
		SendAfter: n.SendAfter, SentAt: n.SentAt, CreatedAt: n.CreatedAt, Deliveries: make([]DeliveryResponse, len(n.Deliveries)),
	}
	for i, d := range n.Deliveries {
		out.Deliveries[i] = DeliveryResponse{Attempt: d.Attempt, Channel: string(d.Channel), Outcome: string(d.Outcome), Devices: d.Devices, Delivered: d.Delivered, Error: d.Error, At: d.CreatedAt}
	}
	return out
}
