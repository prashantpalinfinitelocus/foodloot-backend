package domain

// Counter names for events the database does not otherwise record. GA4 carries the rest of the funnel.
const (
	MetricQRLanding        = "qr_landing"
	MetricSupportClick     = "support_click"
	MetricOTPRequested     = "otp_requested"
	MetricOTPVerified      = "otp_verified"
	MetricDailyLimitHit    = "daily_limit_hit"
	MetricMonthlyLimitHit  = "monthly_limit_hit"
	MetricClaimFailedPrefx = "claim_failed:"
)

// TrackableEvents are the client events the public tracking endpoint accepts.
var TrackableEvents = map[string]string{
	"qr_landing":    MetricQRLanding,
	"support_click": MetricSupportClick,
}
