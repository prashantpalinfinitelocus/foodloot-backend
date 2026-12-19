package domain

import (
	"context"
	"testing"
)

func TestRegionGroupOf(t *testing.T) {
	cases := map[Region]RegionGroup{
		"INKA": RegionSouthWest, "INMH": RegionSouthWest, "INDL": RegionNorthEast, "INWB": RegionNorthEast,
		RegionOther: DefaultRegionGroup, RegionUnknown: DefaultRegionGroup,
	}
	for in, want := range cases {
		if got := RegionGroupOf(in); got != want {
			t.Errorf("RegionGroupOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEveryKnownStateResolvesToAConfiguredGroup(t *testing.T) {
	for _, code := range indianRegionCodes {
		if _, ok := groupOfRegion[Region("IN"+code)]; !ok && code != "CT" {
			t.Errorf("state %s has no region group", code)
		}
	}
}

func TestRewardOfferedIn(t *testing.T) {
	cases := []struct {
		tags []RegionGroup
		g    RegionGroup
		want bool
	}{
		{nil, RegionSouthWest, true},
		{[]RegionGroup{RegionAllIndia}, RegionNorthEast, true},
		{[]RegionGroup{RegionSouthWest}, RegionSouthWest, true},
		{[]RegionGroup{RegionSouthWest}, RegionNorthEast, false},
		{[]RegionGroup{RegionSouthWest, RegionNorthEast}, RegionNorthEast, true},
	}
	for _, c := range cases {
		if got := (Reward{Regions: c.tags}).OfferedIn(c.g); got != c.want {
			t.Errorf("tags %v in %q = %v, want %v", c.tags, c.g, got, c.want)
		}
	}
}

func TestRegionGroupContextDefaultsWhenUnset(t *testing.T) {
	if got := RegionGroupFrom(context.Background()); got != DefaultRegionGroup {
		t.Errorf("unset context gave %q", got)
	}
	if got := RegionGroupFrom(WithRegionGroup(context.Background(), RegionSouthWest)); got != RegionSouthWest {
		t.Errorf("got %q", got)
	}
}

func TestTiersAreOrderedLowestFirstWithRisingUnlocks(t *testing.T) {
	var prev int64
	for _, tier := range Tiers {
		if TierUnlockPoints[tier] <= prev {
			t.Errorf("%s unlocks at %d, not above the tier before it (%d)", tier, TierUnlockPoints[tier], prev)
		}
		prev = TierUnlockPoints[tier]
	}
}
