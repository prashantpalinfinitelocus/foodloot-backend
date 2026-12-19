package app

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func view(id string, face int64, perClaim int, cost int64) RewardView {
	return RewardView{Reward: domain.Reward{ID: id, FaceValueINR: face, CouponsPerClaim: perClaim, CoinCost: cost}}
}

func ids(vs []RewardView) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.Reward.ID
	}
	return out
}

func TestSortRewards(t *testing.T) {
	base := func() []RewardView {
		return []RewardView{view("a", 500, 1, 3000), view("b", 100, 1, 600), view("c", 3333, 3, 54600), view("d", 100, 1, 500)}
	}
	cases := []struct {
		key  string
		want []string
	}{
		{"", []string{"d", "b", "a", "c"}}, // no choice = Value: low to high, as the sheet shows
		{SortPointsAsc, []string{"d", "b", "a", "c"}},
		{SortPointsDesc, []string{"c", "a", "b", "d"}},
		{SortValueAsc, []string{"d", "b", "a", "c"}},
		{SortValueDesc, []string{"c", "a", "d", "b"}},
		{"asc", []string{"d", "b", "a", "c"}},
		{"desc", []string{"c", "a", "b", "d"}},
	}
	for _, c := range cases {
		t.Run("key="+c.key, func(t *testing.T) {
			vs := base()
			sortRewards(vs, c.key)
			assert.Equal(t, c.want, ids(vs))
		})
	}
}

func TestValidateSort(t *testing.T) {
	assert.NoError(t, validateSort(""))
	assert.NoError(t, validateSort(SortValueDesc))
	assert.Error(t, validateSort("cheapest"))
}

func TestMatchesBrand(t *testing.T) {
	p := domain.Partner{Name: "Wow! Momo", Slug: "wow-momo"}
	assert.True(t, matchesBrand(p, ""))
	assert.True(t, matchesBrand(p, "  WOW "))
	assert.True(t, matchesBrand(p, "momo"))
	assert.True(t, matchesBrand(p, "wow-m"))
	assert.False(t, matchesBrand(p, "domino"))
}

// Rewards that tie on the main key come out in one fixed order, whatever order they arrive in.
func TestSortRewardsTiesAreDeterministic(t *testing.T) {
	mk := func(id, name string, face int64, cost int64) RewardView {
		v := view(id, face, 1, cost)
		v.Reward.Name = name
		return v
	}
	rows := []RewardView{
		mk("1", "Flat 100 off", 100, 150), mk("2", "10% off", 100, 60), mk("3", "Flat 500 off", 500, 150),
		mk("4", "Free float", 60, 150), mk("5", "Flat 50 off", 50, 60), mk("6", "Another 100 off", 100, 150),
	}
	want := map[string][]string{
		SortValueDesc:  {"3", "2", "6", "1", "4", "5"}, // 500; 100 by cheapest Points then name; 60; 50
		SortValueAsc:   {"5", "4", "2", "6", "1", "3"},
		SortPointsAsc:  {"2", "5", "3", "6", "1", "4"}, // 60 Points, biggest value first; 150 Points, biggest first
		SortPointsDesc: {"3", "6", "1", "4", "2", "5"},
	}
	for key, order := range want {
		for shift := 0; shift < len(rows); shift++ { // every arrival order gives the same answer
			vs := append(append([]RewardView{}, rows[shift:]...), rows[:shift]...)
			sortRewards(vs, key)
			assert.Equal(t, order, ids(vs), "%s, arrival shifted by %d", key, shift)
		}
	}
}
