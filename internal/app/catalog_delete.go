package app

import (
	"context"
	"fmt"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// DeleteResult says what a delete removed, so the admin sees the blast radius.
type DeleteResult struct {
	ID             string
	CouponsDeleted int64
	ClaimsDeleted  int64
	BatchesDeleted int64
}

// DeleteReward removes a reward with its coupon batches, coupons and claim records, in one transaction. It refuses when
// users already hold coupons of it, unless force is set and the environment allows it (a test-only switch).
func (s *CatalogAdminService) DeleteReward(ctx context.Context, a Actor, id string, force bool) (*DeleteResult, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	if force && !s.allowForceDelete {
		return nil, domain.Forbidden(domain.CodeForbidden, "force delete is disabled on this environment")
	}
	res := &DeleteResult{ID: id}
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		rw, err := r.Rewards.GetByID(ctx, id)
		if err != nil {
			return err
		}
		feeds, err := r.Feeds.List(ctx, false)
		if err != nil {
			return err
		}
		for _, f := range feeds {
			if f.RewardID == id {
				return domain.Conflict(domain.CodeConflict, fmt.Sprintf("voucher feed %q delivers to this reward; delete or repoint the feed first", f.Name))
			}
		}
		claimed, err := r.Coupons.CountIssued(ctx, id)
		if err != nil {
			return err
		}
		if claimed > 0 && !force {
			msg := fmt.Sprintf("%d coupon(s) of this reward are already claimed by users, so it cannot be deleted; pause it instead", claimed)
			if s.allowForceDelete {
				msg += " (or add ?force=true to remove the claims too)"
			}
			return domain.Conflict(domain.CodeConflict, msg)
		}
		if res.CouponsDeleted, err = r.Coupons.DeleteByReward(ctx, id); err != nil {
			return err
		}
		if res.ClaimsDeleted, err = r.Claims.DeleteByReward(ctx, id); err != nil {
			return err
		}
		if res.BatchesDeleted, err = r.Batches.DeleteByReward(ctx, id); err != nil {
			return err
		}
		if err := r.Rewards.Delete(ctx, id); err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "reward.delete", "reward", id, map[string]any{
			"name": rw.Name, "force": force, "coupons_deleted": res.CouponsDeleted, "claims_deleted": res.ClaimsDeleted, "batches_deleted": res.BatchesDeleted,
		})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// DeletePartner removes a partner that has no rewards left. Its leftover upload batches (which hold no vouchers once
// every reward is gone) go with it; a voucher feed must be removed first.
func (s *CatalogAdminService) DeletePartner(ctx context.Context, a Actor, id string) (*DeleteResult, error) {
	if err := a.Require(domain.PermManageCatalog); err != nil {
		return nil, err
	}
	res := &DeleteResult{ID: id}
	err := s.store.Atomic(ctx, func(r port.Repositories) error {
		p, err := r.Partners.GetByID(ctx, id)
		if err != nil {
			return err
		}
		rewards, err := r.Rewards.List(ctx, port.RewardFilter{PartnerID: id})
		if err != nil {
			return err
		}
		if len(rewards) > 0 {
			return domain.Conflict(domain.CodeConflict, fmt.Sprintf("this partner still has %d reward(s); delete them first", len(rewards)))
		}
		feeds, err := r.Feeds.List(ctx, false)
		if err != nil {
			return err
		}
		for _, f := range feeds {
			if f.PartnerID == id {
				return domain.Conflict(domain.CodeConflict, fmt.Sprintf("voucher feed %q belongs to this partner; delete the feed first", f.Name))
			}
		}
		if res.BatchesDeleted, err = r.Batches.DeleteByPartner(ctx, id); err != nil {
			return err
		}
		if err := r.Partners.Delete(ctx, id); err != nil {
			return err
		}
		return s.audit.Record(ctx, r, a, "partner.delete", "partner", id, map[string]any{"slug": p.Slug, "name": p.Name, "batches_deleted": res.BatchesDeleted})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
