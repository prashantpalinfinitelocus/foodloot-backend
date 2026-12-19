package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const (
	reportDateTime = "02-01-2006 15:04"
	reportDate     = "02-01-2006"
	reportSheet    = "Vouchers"
)

// voucherColumns is the PRD section 15 layout, in order. The report is exactly these columns; a change to the format is
// a change to this table and nothing else.
var voucherColumns = []struct {
	Header string
	Width  float64
	Cell   func(r port.VoucherRow) any
}{
	{"Brand", 18, func(r port.VoucherRow) any { return r.Brand }},
	{"Region", 16, func(r port.VoucherRow) any { return regionText(r.Regions) }},
	{"Tier", 8, func(r port.VoucherRow) any { return tierLabel(r.Tier) }},
	{"Reward ID", 11, func(r port.VoucherRow) any { return domain.RewardRef(r.RewardNumber) }},
	{"Reward", 34, func(r port.VoucherRow) any { return r.RewardName }},
	{"Points cost", 12, func(r port.VoucherRow) any { return r.PointsCost }},
	{"Voucher code", 16, func(r port.VoucherRow) any { return r.Code }},
	{"Loot set ID", 12, func(r port.VoucherRow) any {
		if r.Tier == domain.TierLoot && r.ClaimNumber > 0 {
			return domain.LootSetRef(r.ClaimNumber)
		}
		return ""
	}},
	{"Batch", 24, func(r port.VoucherRow) any {
		if r.BatchSource == domain.SourceAPI {
			return "API"
		}
		return r.BatchFile
	}},
	{"Date uploaded", 17, func(r port.VoucherRow) any { return istText(&r.UploadedAt, reportDateTime) }},
	{"Uploaded by", 18, func(r port.VoucherRow) any {
		if r.BatchSource == domain.SourceAPI {
			return "API"
		}
		return r.UploadedBy
	}},
	{"Status", 10, func(r port.VoucherRow) any { return r.Status.Label() }},
	{"user_id", 16, func(r port.VoucherRow) any {
		if r.UserID == "" {
			return ""
		}
		return domain.UserRef(r.UserID)
	}},
	{"Claim ID", 16, func(r port.VoucherRow) any {
		if r.ClaimNumber == 0 || r.ClaimedAt == nil {
			return ""
		}
		return domain.ClaimRef(r.ClaimNumber, *r.ClaimedAt)
	}},
	{"Date claimed", 17, func(r port.VoucherRow) any { return istText(r.ClaimedAt, reportDateTime) }},
	{"Points paid", 12, func(r port.VoucherRow) any {
		if r.ClaimNumber == 0 || r.HidePointsPaid {
			return ""
		}
		return r.PointsPaid
	}},
	{"Date of expiry", 14, func(r port.VoucherRow) any { return istText(&r.ExpiresAt, reportDate) }},
	{"Date removed", 17, func(r port.VoucherRow) any { return istText(r.RemovedAt, reportDateTime) }},
}

func istText(t *time.Time, layout string) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.In(domain.IST).Format(layout)
}

func tierLabel(t domain.Tier) string {
	s := string(t)
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func regionText(g []domain.RegionGroup) string {
	if len(g) == 0 {
		return domain.RegionAllIndia.Label()
	}
	labels := make([]string, len(g))
	for i, v := range g {
		labels[i] = v.Label()
	}
	return strings.Join(labels, ", ")
}

// VoucherReportQuery is what the admin chose in Download report.
type VoucherReportQuery struct {
	Period    string // last_7_days, last_30_days, campaign or custom
	From, To  string // YYYY-MM-DD IST, custom only; To is inclusive
	PartnerID string
	RewardID  string
	Tier      string
	Region    string
	Status    string
}

// VoucherReport is a rendered workbook ready to stream to the caller.
type VoucherReport struct {
	Name string
	Rows int
	file *excelize.File
}

func (r *VoucherReport) WriteTo(w io.Writer) (int64, error) { return r.file.WriteTo(w) }

// Close releases the workbook's temporary files.
func (r *VoucherReport) Close() error { return r.file.Close() }

// reportWindow turns a period choice into [from, to) and the inclusive last day for the file name.
func (s *DashboardService) reportWindow(q VoucherReportQuery) (from, to time.Time, err error) {
	now := s.clock.Now()
	today := domain.StartOfISTDay(now)
	switch q.Period {
	case "last_7_days":
		return today.AddDate(0, 0, -6), today.AddDate(0, 0, 1), nil
	case "last_30_days":
		return today.AddDate(0, 0, -29), today.AddDate(0, 0, 1), nil
	case "campaign":
		return domain.StartOfISTDay(s.campaignStart), domain.StartOfISTDay(s.campaignEnd).AddDate(0, 0, 1), nil
	case "custom":
		from, err = domain.ParseISTDay(q.From)
		if err != nil {
			return from, to, domain.Validation(domain.CodeInvalidInput, "from must be a date, YYYY-MM-DD")
		}
		last, err := domain.ParseISTDay(q.To)
		if err != nil {
			return from, to, domain.Validation(domain.CodeInvalidInput, "to must be a date, YYYY-MM-DD")
		}
		if last.Before(from) {
			return from, to, domain.Validation(domain.CodeInvalidInput, "to must not be before from")
		}
		return from, last.AddDate(0, 0, 1), nil
	}
	return from, to, domain.Validation(domain.CodeInvalidInput, "period must be last_7_days, last_30_days, campaign or custom")
}

func (q VoucherReportQuery) filter(from, to time.Time) (port.VoucherReportFilter, error) {
	f := port.VoucherReportFilter{From: from, To: to, PartnerID: q.PartnerID, RewardID: q.RewardID}
	if q.Tier != "" {
		f.Tier = domain.Tier(q.Tier)
		if !f.Tier.Valid() {
			return f, domain.Validation(domain.CodeInvalidInput, "unknown tier")
		}
	}
	if q.Region != "" {
		f.Region = domain.RegionGroup(q.Region)
		if !f.Region.Valid() {
			return f, domain.Validation(domain.CodeInvalidInput, "unknown region")
		}
	}
	if q.Status != "" {
		f.Status = domain.CouponStatus(q.Status)
		known := false
		for _, o := range domain.VoucherStatusOptions {
			known = known || o.Value == q.Status
		}
		if !known {
			return f, domain.Validation(domain.CodeInvalidInput, "unknown voucher status")
		}
	}
	return f, nil
}

// VoucherReport builds the voucher-level Excel report: one sheet, one row per voucher, sorted by brand, reward and
// upload date. Rows are streamed from the database into the workbook, so memory stays flat however many vouchers match.
func (s *DashboardService) VoucherReport(ctx context.Context, a Actor, q VoucherReportQuery) (*VoucherReport, error) {
	if err := a.Require(domain.PermViewCouponCodes); err != nil {
		return nil, err
	}
	from, to, err := s.reportWindow(q)
	if err != nil {
		return nil, err
	}
	filter, err := q.filter(from, to)
	if err != nil {
		return nil, err
	}

	f := excelize.NewFile()
	rep := &VoucherReport{
		file: f,
		Name: fmt.Sprintf("FoodLoot_Vouchers_%s_%s.xlsx", domain.ISTDay(from), domain.ISTDay(to.Add(-time.Second))),
	}
	fail := func(err error) (*VoucherReport, error) { _ = f.Close(); return nil, err }
	if err := f.SetSheetName(f.GetSheetName(0), reportSheet); err != nil {
		return fail(err)
	}
	sw, err := f.NewStreamWriter(reportSheet)
	if err != nil {
		return fail(err)
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return fail(err)
	}
	for i, c := range voucherColumns {
		if err := sw.SetColWidth(i+1, i+1, c.Width); err != nil {
			return fail(err)
		}
	}
	header := make([]any, len(voucherColumns))
	for i, c := range voucherColumns {
		header[i] = excelize.Cell{Value: c.Header, StyleID: bold}
	}
	if err := sw.SetRow("A1", header); err != nil {
		return fail(err)
	}

	line := 1
	cells := make([]any, len(voucherColumns))
	paidShown := map[int64]bool{} // Loot sets whose Points paid is already on an earlier row
	err = s.store.Repos().VoucherReport.VoucherRows(ctx, filter, s.clock.Now(), func(row port.VoucherRow) error {
		line++
		if row.Tier == domain.TierLoot && row.ClaimNumber > 0 {
			row.HidePointsPaid = paidShown[row.ClaimNumber]
			paidShown[row.ClaimNumber] = true
		}
		for i, c := range voucherColumns {
			cells[i] = c.Cell(row)
		}
		axis, err := excelize.CoordinatesToCellName(1, line)
		if err != nil {
			return err
		}
		return sw.SetRow(axis, cells)
	})
	if err != nil {
		return fail(err)
	}
	if err := sw.Flush(); err != nil {
		return fail(err)
	}
	rep.Rows = line - 1
	s.recordReport(ctx, a, q, rep)
	return rep, nil
}

// recordReport logs the download: the file holds live voucher codes, so who took it and when matters.
func (s *DashboardService) recordReport(ctx context.Context, a Actor, q VoucherReportQuery, rep *VoucherReport) {
	if s.audit == nil {
		return
	}
	meta := map[string]any{"file": rep.Name, "rows": rep.Rows, "period": q.Period}
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		return s.audit.Record(ctx, r, a, "report.voucher_download", "report", "", meta)
	})
	if err != nil {
		slog.ErrorContext(ctx, "could not log the report download", "error", err)
	}
}
