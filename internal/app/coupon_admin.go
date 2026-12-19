package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

const insertChunk = 1000

type CouponAdminService struct {
	store port.Store
	clock port.Clock
	ids   port.IDGenerator
	audit *AuditService
}

func NewCouponAdminService(store port.Store, clock port.Clock, ids port.IDGenerator, audit *AuditService) *CouponAdminService {
	return &CouponAdminService{store: store, clock: clock, ids: ids, audit: audit}
}

// UploadInput describes a voucher file. Give RewardID for a file of one reward, or only PartnerID when the file names
// the reward on each row.
type UploadInput struct {
	PartnerID string
	RewardID  string
	FileName  string
	Data      []byte
	// Layout maps file fields (code, expiry, reward, value, set) to this file's headers. When set it is also saved as
	// the partner's layout, so the next upload from them is matched automatically.
	Layout map[string]string
}

// Upload stages a voucher file for one reward. Nothing goes live until the admin reviews the result and publishes.
func (s *CouponAdminService) Upload(ctx context.Context, a Actor, rewardID, fileName string, data []byte) (*domain.CouponBatch, error) {
	return s.UploadFile(ctx, a, UploadInput{RewardID: rewardID, FileName: fileName, Data: data})
}

// UploadFile stages a CSV, Excel or JSON file. Every row is checked; bad rows are skipped and listed with their row
// number and reason, good rows are staged and go live on publish.
func (s *CouponAdminService) UploadFile(ctx context.Context, a Actor, in UploadInput) (*domain.CouponBatch, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	if in.RewardID == "" && in.PartnerID == "" {
		return nil, domain.Validation(domain.CodeInvalidInput, "give a reward, or a partner when the file names the reward on each row")
	}
	var batch *domain.CouponBatch
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		partnerID := in.PartnerID
		if in.RewardID != "" {
			reward, err := r.Rewards.GetByID(ctx, in.RewardID)
			if err != nil {
				return err
			}
			if partnerID != "" && partnerID != reward.PartnerID {
				return domain.Validation(domain.CodeInvalidInput, "the reward belongs to a different partner")
			}
			partnerID = reward.PartnerID
		}
		partner, err := r.Partners.GetByID(ctx, partnerID)
		if err != nil {
			return err
		}
		layout := partner.CouponFileLayout
		if len(in.Layout) > 0 {
			layout = in.Layout
		}
		rows, err := ParseCouponFile(in.FileName, in.Data, layout)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return domain.Validation(domain.CodeInvalidInput, "the file has no voucher rows")
		}
		if len(in.Layout) > 0 {
			partner.CouponFileLayout, partner.UpdatedAt = in.Layout, s.clock.Now()
			if err := r.Partners.Save(ctx, partner); err != nil {
				return err
			}
		}
		batch, err = s.stage(ctx, r, stageInput{
			PartnerID: partnerID, DefaultRewardID: in.RewardID, FileName: in.FileName, Rows: rows,
			Source: domain.SourceFile, UploadedBy: a.ID,
		})
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "coupon_batch.upload", "coupon_batch", batch.ID,
			map[string]any{"partner_id": partnerID, "reward_id": in.RewardID, "file": in.FileName, "valid": batch.ValidRows, "errors": batch.ErrorRows})
	})
	return batch, err
}

type stageInput struct {
	PartnerID       string
	DefaultRewardID string
	FileName        string
	Rows            []CouponRow
	Source          domain.BatchSource
	UploadedBy      string // admin; empty for an API feed
	FeedID          string
	// SkipKnown silently drops codes the partner already has. A feed re-sends what it sent before, so those are not
	// errors; a file upload reports them.
	SkipKnown bool
	// SkipIfNoValid writes nothing when no row passes, returning an unsaved batch that only carries the errors.
	SkipIfNoValid bool
}

// stage checks rows and writes the good ones as a staged batch. It returns nil when SkipKnown leaves nothing new.
func (s *CouponAdminService) stage(ctx context.Context, r port.Repositories, in stageInput) (*domain.CouponBatch, error) {
	rewards, err := r.Rewards.List(ctx, port.RewardFilter{PartnerID: in.PartnerID})
	if err != nil {
		return nil, err
	}
	router := newRewardRouter(rewards, in.DefaultRewardID)

	codes := make([]string, 0, len(in.Rows))
	for _, row := range in.Rows {
		if row.Code != "" {
			codes = append(codes, row.Code)
		}
	}
	existing, err := r.Coupons.ExistingCodes(ctx, in.PartnerID, codes)
	if err != nil {
		return nil, err
	}
	rows := in.Rows
	if in.SkipKnown {
		rows = rows[:0:0]
		for _, row := range in.Rows {
			if !existing[row.Code] {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			return nil, nil
		}
	}

	now := s.clock.Now()
	valid, rowErrs, errorRows := ValidateCouponRows(rows, existing, now)
	byReward, _, routeErrs := router.route(valid)
	rowErrs, errorRows = addErrors(rowErrs, errorRows, routeErrs)
	var staged []stagedCoupon
	var perReward []domain.BatchReward
	for _, rw := range router.order(byReward) {
		group := byReward[rw.ID]
		if rw.Tier == domain.TierLoot {
			var setErrs []domain.RowError
			group, setErrs = CheckLootSets(group, rw.CouponsPerClaim, rw.FaceValueINR)
			rowErrs, errorRows = addErrors(rowErrs, errorRows, setErrs)
		}
		if len(group) == 0 {
			continue
		}
		perReward = append(perReward, domain.BatchReward{RewardID: rw.ID, RewardName: rw.Name, Valid: len(group)})
		for _, row := range group {
			staged = append(staged, stagedCoupon{row: row, rewardID: rw.ID})
		}
	}
	samples := sampleRows(staged)
	sort.SliceStable(rowErrs, func(i, j int) bool { return rowErrs[i].Row < rowErrs[j].Row })

	if in.SkipIfNoValid && len(staged) == 0 {
		return &domain.CouponBatch{PartnerID: in.PartnerID, TotalRows: len(in.Rows), ErrorRows: errorRows, Errors: rowErrs, Status: domain.BatchStaged}, nil
	}
	batch := &domain.CouponBatch{
		ID: s.ids.NewID(), RewardID: router.batchReward(perReward), PartnerID: in.PartnerID, FileName: in.FileName, Status: domain.BatchStaged,
		TotalRows: len(in.Rows), ValidRows: len(staged), ErrorRows: errorRows, Errors: rowErrs, Samples: samples, Rewards: perReward,
		UploadedBy: in.UploadedBy, Source: in.Source, FeedID: in.FeedID, CreatedAt: now,
	}
	if err := r.Batches.Create(ctx, batch); err != nil {
		return nil, err
	}
	chunk := make([]domain.Coupon, 0, insertChunk)
	flush := func() error {
		if len(chunk) == 0 {
			return nil
		}
		err := r.Coupons.InsertStaged(ctx, chunk)
		chunk = chunk[:0]
		return err
	}
	for _, sc := range staged {
		chunk = append(chunk, domain.Coupon{
			ID: s.ids.NewID(), RewardID: sc.rewardID, PartnerID: in.PartnerID, BatchID: batch.ID, Code: sc.row.Code,
			Status: domain.CouponStaged, ExpiresAt: sc.row.Expiry, CreatedAt: now,
		})
		if len(chunk) == insertChunk {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	return batch, flush()
}

// IngestFeed takes vouchers a QSR feed delivered: new codes are checked like a file's, and the good ones go live at
// once, since nobody is there to review a batch at 3 a.m. Codes the partner already has are skipped silently. It
// returns nil when nothing was new, and an unsaved batch (no ID) when every new row failed its checks.
func (s *CouponAdminService) IngestFeed(ctx context.Context, r port.Repositories, feed domain.VoucherFeed, rows []CouponRow) (*domain.CouponBatch, error) {
	name := feed.Name
	batch, err := s.stage(ctx, r, stageInput{
		PartnerID: feed.PartnerID, DefaultRewardID: feed.RewardID, FileName: name, Rows: rows,
		Source: domain.SourceAPI, FeedID: feed.ID, SkipKnown: true, SkipIfNoValid: true,
	})
	if err != nil || batch == nil || batch.ID == "" {
		return batch, err
	}
	if _, err := r.Coupons.Publish(ctx, batch.ID); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	batch.Status, batch.PublishedAt = domain.BatchPublished, &now
	return batch, r.Batches.Save(ctx, batch)
}

// sampleCount is how many ready rows the check page shows.
const sampleCount = 3

// sampleRows picks the first ready rows in file order, so the check page can number them by file row like the errors.
func sampleRows(staged []stagedCoupon) []domain.SampleRow {
	ordered := append([]stagedCoupon(nil), staged...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].row.Line < ordered[j].row.Line })
	out := make([]domain.SampleRow, 0, sampleCount)
	for _, sc := range ordered[:min(sampleCount, len(ordered))] {
		out = append(out, domain.SampleRow{Row: sc.row.Line, Code: sc.row.Code, RewardID: sc.rewardID, ExpiresAt: sc.row.Expiry})
	}
	return out
}

type stagedCoupon struct {
	row      CouponRow
	rewardID string
}

// addErrors appends row errors, keeping the stored list capped while the count stays exact.
func addErrors(errs []domain.RowError, n int, more []domain.RowError) ([]domain.RowError, int) {
	n += len(more)
	for _, e := range more {
		if len(errs) < maxRowErrors {
			errs = append(errs, e)
		}
	}
	return errs, n
}

// rewardRouter sends each row of a file to the reward it names, or to the file's default reward.
type rewardRouter struct {
	byKey    map[string]*domain.Reward
	byID     map[string]*domain.Reward
	fallback *domain.Reward
	ordered  []*domain.Reward
}

func newRewardRouter(rewards []domain.Reward, defaultID string) *rewardRouter {
	rt := &rewardRouter{byKey: map[string]*domain.Reward{}, byID: map[string]*domain.Reward{}}
	for i := range rewards {
		rw := &rewards[i]
		rt.byID[rw.ID] = rw
		rt.byKey[strings.ToLower(rw.ID)] = rw
		rt.byKey[strings.ToLower(rw.Name)] = rw
		rt.ordered = append(rt.ordered, rw)
		if rw.ID == defaultID {
			rt.fallback = rw
		}
	}
	return rt
}

// route groups rows by reward. A row naming an unknown reward, or naming none when the file has no default, is rejected.
func (rt *rewardRouter) route(rows []CouponRow) (map[string][]CouponRow, []CouponRow, []domain.RowError) {
	out := map[string][]CouponRow{}
	var kept []CouponRow
	var errs []domain.RowError
	for _, row := range rows {
		rw := rt.fallback
		switch {
		case row.Reward != "":
			rw = rt.byKey[strings.ToLower(row.Reward)]
			if rw == nil {
				errs = append(errs, domain.RowError{Row: row.Line, Code: row.Code, Reason: fmt.Sprintf("unknown reward %q for this partner", row.Reward)})
				continue
			}
		case rw == nil:
			errs = append(errs, domain.RowError{Row: row.Line, Code: row.Code, Reason: "missing reward: name the reward on each row"})
			continue
		}
		out[rw.ID] = append(out[rw.ID], row)
		kept = append(kept, row)
	}
	return out, kept, errs
}

// order lists the rewards that received rows, in the partner's reward order, so batches are deterministic.
func (rt *rewardRouter) order(by map[string][]CouponRow) []*domain.Reward {
	var out []*domain.Reward
	for _, rw := range rt.ordered {
		if _, ok := by[rw.ID]; ok {
			out = append(out, rw)
		}
	}
	return out
}

// batchReward is the batch's own reward: the file's default, else the only reward it holds, else none.
func (rt *rewardRouter) batchReward(held []domain.BatchReward) string {
	switch {
	case rt.fallback != nil:
		return rt.fallback.ID
	case len(held) == 1:
		return held[0].RewardID
	}
	return ""
}

func (s *CouponAdminService) GetBatch(ctx context.Context, a Actor, id string) (*domain.CouponBatch, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	return s.store.Repos().Batches.Get(ctx, id)
}

func (s *CouponAdminService) ListBatches(ctx context.Context, a Actor, rewardID string, p port.Page) ([]domain.CouponBatch, int64, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, 0, err
	}
	return s.store.Repos().Batches.List(ctx, rewardID, p)
}

// Publish makes a staged batch live. Each voucher keeps the expiry date from the QSR file.
func (s *CouponAdminService) Publish(ctx context.Context, a Actor, id string) (*domain.CouponBatch, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	var out *domain.CouponBatch
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		b, err := r.Batches.Get(ctx, id)
		if err != nil {
			return err
		}
		if b.Status != domain.BatchStaged {
			return domain.Conflict(domain.CodeBatchNotStaged, "only a staged batch can be published")
		}
		if b.ValidRows == 0 {
			return domain.Validation(domain.CodeBatchHasNoRows, "the batch has no valid rows to publish")
		}
		now := s.clock.Now()
		if _, err := r.Coupons.Publish(ctx, b.ID); err != nil {
			return err
		}
		b.Status, b.PublishedAt = domain.BatchPublished, &now
		if err := r.Batches.Save(ctx, b); err != nil {
			return err
		}
		out = b
		return s.audit.Record(ctx, r, a, "coupon_batch.publish", "coupon_batch", id, map[string]any{"coupons": b.ValidRows})
	})
	return out, err
}

func (s *CouponAdminService) Cancel(ctx context.Context, a Actor, id string) (*domain.CouponBatch, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	var out *domain.CouponBatch
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		b, err := r.Batches.Get(ctx, id)
		if err != nil {
			return err
		}
		if b.Status != domain.BatchStaged {
			return domain.Conflict(domain.CodeBatchNotStaged, "only a staged batch can be cancelled")
		}
		if _, err := r.Coupons.DeleteStaged(ctx, b.ID); err != nil {
			return err
		}
		b.Status = domain.BatchCancelled
		if err := r.Batches.Save(ctx, b); err != nil {
			return err
		}
		out = b
		return s.audit.Record(ctx, r, a, "coupon_batch.cancel", "coupon_batch", id, nil)
	})
	return out, err
}

func (s *CouponAdminService) List(ctx context.Context, a Actor, f port.CouponFilter) ([]domain.Coupon, int64, error) {
	if err := a.Require(domain.PermViewCouponCodes); err != nil {
		return nil, 0, err
	}
	return s.store.Repos().Coupons.Search(ctx, f)
}

// CouponLookup is the support view of a voucher: its reward, batch, upload, expiry and status and, if issued, who got
// it (masked), when, what they paid and the Claim ID, with the status history.
type CouponLookup struct {
	Coupon     domain.Coupon
	Status     domain.CouponStatus // as of now
	RewardName string
	Partner    string
	UserMobile string
	Batch      *domain.CouponBatch
	UploadedBy string
	PointsPaid int64
	ClaimRef   string
	LootSetRef string
	History    []domain.CouponEvent
}

func (s *CouponAdminService) Lookup(ctx context.Context, a Actor, code string) ([]CouponLookup, error) {
	if err := a.Require(domain.PermViewCouponCodes); err != nil {
		return nil, err
	}
	repos := s.store.Repos()
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, domain.Validation(domain.CodeInvalidInput, "code is required")
	}
	found, err := repos.Coupons.FindByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := make([]CouponLookup, 0, len(found))
	for _, c := range found {
		l := CouponLookup{Coupon: c, Status: c.EffectiveStatus(now)}
		if rw, err := repos.Rewards.GetByID(ctx, c.RewardID); err == nil {
			l.RewardName = rw.Name
		}
		if p, err := repos.Partners.GetByID(ctx, c.PartnerID); err == nil {
			l.Partner = p.Name
		}
		if c.BatchID != "" {
			if b, err := repos.Batches.Get(ctx, c.BatchID); err == nil {
				l.Batch = b
				if b.UploadedBy != "" {
					if adm, err := repos.Admins.GetByID(ctx, b.UploadedBy); err == nil {
						l.UploadedBy = firstNonBlank(adm.Name, adm.Email)
					}
				}
			}
		}
		if c.IssuedTo != "" {
			if u, err := repos.Users.GetByID(ctx, c.IssuedTo); err == nil {
				l.UserMobile = u.Mobile.Masked()
			}
		}
		if c.ClaimID != "" {
			if cl, err := repos.Claims.Get(ctx, c.ClaimID); err == nil {
				l.PointsPaid, l.ClaimRef = cl.CoinCost, domain.ClaimRef(cl.Number, cl.CreatedAt)
				if cl.Tier == domain.TierLoot {
					l.LootSetRef = domain.LootSetRef(cl.Number)
				}
			}
		}
		l.History = domain.CouponHistory(c, l.Batch, l.UploadedBy, now)
		out = append(out, l)
	}
	return out, nil
}

func firstNonBlank(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// Remove takes unclaimed coupons out of circulation. Claimed coupons are never touched. Removing a whole partner
// needs a super admin, and any removal can be undone for seven days.
func (s *CouponAdminService) Remove(ctx context.Context, a Actor, scope domain.RemovalScope, ref string) (*domain.CouponRemoval, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	if !scope.Valid() || ref == "" {
		return nil, domain.Validation(domain.CodeInvalidInput, "scope must be code, batch, reward or partner, with a reference")
	}
	if scope == domain.ScopePartner {
		if err := a.Require(domain.PermRemovePartner); err != nil {
			return nil, err
		}
	}
	var out *domain.CouponRemoval
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		now := s.clock.Now()
		rem := &domain.CouponRemoval{ID: s.ids.NewID(), Scope: scope, ScopeRef: ref, PerformedBy: a.ID, CreatedAt: now}
		if err := r.Removals.Create(ctx, rem); err != nil {
			return err
		}
		n, err := r.Coupons.Remove(ctx, scope, ref, rem.ID, now)
		if err != nil {
			return err
		}
		rem.Removed = int(n)
		if err := r.Removals.Save(ctx, rem); err != nil {
			return err
		}
		out = rem
		return s.audit.Record(ctx, r, a, "coupon.remove", "coupon_removal", rem.ID, map[string]any{"scope": scope, "ref": ref, "removed": n})
	})
	return out, err
}

func (s *CouponAdminService) UndoRemoval(ctx context.Context, a Actor, id string) (*domain.CouponRemoval, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	var out *domain.CouponRemoval
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		rem, err := r.Removals.Get(ctx, id)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		if err := rem.CanUndo(now); err != nil {
			return err
		}
		if rem.Scope == domain.ScopePartner {
			if err := a.Require(domain.PermRemovePartner); err != nil {
				return err
			}
		}
		restored, err := r.Coupons.Undo(ctx, rem.ID, now)
		if err != nil {
			return err
		}
		rem.UndoneAt = &now
		if err := r.Removals.Save(ctx, rem); err != nil {
			return err
		}
		out = rem
		return s.audit.Record(ctx, r, a, "coupon.undo_removal", "coupon_removal", id, map[string]any{"restored": restored})
	})
	return out, err
}

type StockSummary struct {
	port.StockRow
	DaysLeft *float64
	Low      bool
}

// Stock reports live stock per reward with days of stock left at the recent claim rate.
func (s *CouponAdminService) Stock(ctx context.Context, a Actor) ([]StockSummary, error) {
	if err := a.Require(domain.PermViewDashboard); err != nil {
		return nil, err
	}
	rows, err := s.store.Repos().Coupons.StockRows(ctx, s.clock.Now())
	if err != nil {
		return nil, err
	}
	out := make([]StockSummary, len(rows))
	for i, row := range rows {
		out[i] = StockSummary{StockRow: row, Low: row.Available <= row.LowStockLevel}
		if row.AvgDailyUse > 0 {
			d := float64(row.Available) / row.AvgDailyUse
			out[i].DaysLeft = &d
		}
	}
	return out, nil
}

// SweepExpired moves lapsed coupons out of stock; run by the maintenance job.
func (s *CouponAdminService) SweepExpired(ctx context.Context) (int64, error) {
	return s.store.Repos().Coupons.SweepExpired(ctx, s.clock.Now())
}

// DeleteBatch removes a batch that never went live (staged, or already cancelled) with any vouchers still staged in it.
// A published batch has handed vouchers to users, so it is kept; remove its vouchers or the reward instead.
func (s *CouponAdminService) DeleteBatch(ctx context.Context, a Actor, id string) (*DeleteResult, error) {
	if err := a.Require(domain.PermManageCoupons); err != nil {
		return nil, err
	}
	res := &DeleteResult{ID: id}
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		b, err := r.Batches.Get(ctx, id)
		if err != nil {
			return err
		}
		if b.Status == domain.BatchPublished {
			return domain.Conflict(domain.CodeConflict, "a published batch cannot be deleted; its vouchers may already be with users")
		}
		if res.CouponsDeleted, err = r.Coupons.DeleteStaged(ctx, id); err != nil {
			return err
		}
		if err := r.Batches.Delete(ctx, id); err != nil {
			return err
		}
		res.BatchesDeleted = 1
		return s.audit.Record(ctx, r, a, "coupon_batch.delete", "coupon_batch", id, map[string]any{"file": b.FileName, "status": b.Status, "coupons_deleted": res.CouponsDeleted})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
