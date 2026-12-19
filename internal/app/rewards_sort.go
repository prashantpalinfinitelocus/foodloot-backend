package app

import (
	"sort"
	"strings"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// Catalogue sort keys accepted by GET /rewards.
const (
	SortPointsAsc  = "points_asc"
	SortPointsDesc = "points_desc"
	SortValueAsc   = "value_asc"
	SortValueDesc  = "value_desc"
)

func totalValue(r RewardView) int64 { return r.Reward.FaceValueINR * int64(r.Reward.CouponsPerClaim) }

// rewardSorters maps a sort key to its ordering; a new sort is one entry here. Legacy asc/desc mean points.
//
// Each ordering is total: after its main key it falls back to the next most useful one and finally to name and ID, so
// rewards that tie never swap places between requests or look unsorted on screen.
//   - value sorts break ties by Points, cheapest first;
//   - points sorts break ties by value, biggest first (the best deal at that price).
var rewardSorters = map[string]func(a, b RewardView) bool{
	SortPointsAsc:  byKeys(pointsAsc, valueDesc),
	SortPointsDesc: byKeys(pointsDesc, valueDesc),
	SortValueAsc:   byKeys(valueAsc, pointsAsc),
	SortValueDesc:  byKeys(valueDesc, pointsAsc),
	"asc":          byKeys(pointsAsc, valueDesc),
	"desc":         byKeys(pointsDesc, valueDesc),
}

// compare returns -1, 0 or 1 for how a orders against b on one key.
type compare func(a, b RewardView) int

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func pointsAsc(a, b RewardView) int  { return cmpInt(a.Reward.CoinCost, b.Reward.CoinCost) }
func pointsDesc(a, b RewardView) int { return -pointsAsc(a, b) }
func valueAsc(a, b RewardView) int   { return cmpInt(totalValue(a), totalValue(b)) }
func valueDesc(a, b RewardView) int  { return -valueAsc(a, b) }

// byKeys orders by each key in turn, then by name and ID so the result is the same on every call.
func byKeys(keys ...compare) func(a, b RewardView) bool {
	return func(a, b RewardView) bool {
		for _, k := range keys {
			if c := k(a, b); c != 0 {
				return c < 0
			}
		}
		if an, bn := strings.ToLower(a.Reward.Name), strings.ToLower(b.Reward.Name); an != bn {
			return an < bn
		}
		return a.Reward.ID < b.Reward.ID
	}
}

// DefaultSort is the order when the client picks none. Figma's sort sheet (08f) opens with "Value: low to high"
// ticked, so the list must really be in that order, not in whatever order the rewards were created.
const DefaultSort = SortValueAsc

// validateSort rejects an unknown sort key; empty is valid and means DefaultSort.
func validateSort(key string) error {
	if _, ok := rewardSorters[key]; key != "" && !ok {
		return domain.Validation(domain.CodeInvalidInput, "sort must be points_asc, points_desc, value_asc or value_desc")
	}
	return nil
}

// sortRewards orders views by a key already checked with validateSort; empty uses DefaultSort.
func sortRewards(views []RewardView, key string) {
	if key == "" {
		key = DefaultSort
	}
	if less, ok := rewardSorters[key]; ok {
		sort.SliceStable(views, func(i, j int) bool { return less(views[i], views[j]) })
	}
}

// matchesBrand reports whether the partner's name or slug contains the search text, ignoring case.
func matchesBrand(p domain.Partner, search string) bool {
	needle := strings.ToLower(strings.TrimSpace(search))
	return needle == "" || strings.Contains(strings.ToLower(p.Name), needle) || strings.Contains(strings.ToLower(p.Slug), needle)
}
