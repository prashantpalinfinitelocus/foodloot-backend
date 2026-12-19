package domain

import "context"

// RegionGroup is a commercial area a reward is offered in. A partner stays one brand, but each reward is tagged with
// the groups it is offered in; a user sees and claims only rewards for their own group, or tagged All India.
type RegionGroup string

const (
	RegionAllIndia  RegionGroup = "all"
	RegionSouthWest RegionGroup = "south_west"
	RegionNorthEast RegionGroup = "north_east"
)

// DefaultRegionGroup is where a request with no usable location lands, so every user always resolves to a group.
// Which group is the fallback is a commercial call, still to be confirmed with each QSR.
const DefaultRegionGroup = RegionNorthEast

// regionGroupInfo is the declarative table of groups: label for the UI and the states each one covers. A new group is
// one entry here (and a tag on its rewards); nothing else changes.
var regionGroupInfo = []struct {
	Group  RegionGroup
	Label  string
	States []string // state or union territory codes, without the IN prefix
}{
	{RegionSouthWest, "South & West", []string{"AP", "KA", "KL", "TN", "TG", "GA", "MH", "GJ", "PY", "LD", "DH", "AN"}},
	{RegionNorthEast, "North & East", []string{"DL", "HR", "PB", "UP", "RJ", "HP", "JK", "LA", "UK", "CH", "BR", "JH", "OD",
		"WB", "AS", "AR", "MN", "ML", "MZ", "NL", "SK", "TR", "CG", "MP"}},
}

var (
	regionGroupLabels = func() map[RegionGroup]string {
		m := map[RegionGroup]string{RegionAllIndia: "All India"}
		for _, g := range regionGroupInfo {
			m[g.Group] = g.Label
		}
		return m
	}()
	groupOfRegion = func() map[Region]RegionGroup {
		m := map[Region]RegionGroup{}
		for _, g := range regionGroupInfo {
			for _, s := range g.States {
				m[Region("IN"+s)] = g.Group
			}
		}
		return m
	}()
)

// Valid reports whether the group is All India or one of the configured groups.
func (g RegionGroup) Valid() bool { _, ok := regionGroupLabels[g]; return ok }

// Label is the name shown to users and admins.
func (g RegionGroup) Label() string { return regionGroupLabels[g] }

// RegionGroupOf maps a request's state to its group. An unknown or non-Indian location falls back to the default.
func RegionGroupOf(r Region) RegionGroup {
	if g, ok := groupOfRegion[r]; ok {
		return g
	}
	return DefaultRegionGroup
}

// RegionGroupOption is one selectable group, for the config endpoint and the admin reward form.
type RegionGroupOption struct {
	Value RegionGroup
	Label string
}

// RegionGroupOptions lists All India first, then every configured group in table order.
func RegionGroupOptions() []RegionGroupOption {
	out := []RegionGroupOption{{RegionAllIndia, regionGroupLabels[RegionAllIndia]}}
	for _, g := range regionGroupInfo {
		out = append(out, RegionGroupOption{g.Group, g.Label})
	}
	return out
}

type regionGroupKey struct{}

// WithRegionGroup carries the caller's group on the request context so services can scope rewards without every
// signature growing a region parameter.
func WithRegionGroup(ctx context.Context, g RegionGroup) context.Context {
	return context.WithValue(ctx, regionGroupKey{}, g)
}

// RegionGroupFrom is the caller's group, or the default when none was set (jobs, tests).
func RegionGroupFrom(ctx context.Context) RegionGroup {
	if g, ok := ctx.Value(regionGroupKey{}).(RegionGroup); ok && g.Valid() && g != RegionAllIndia {
		return g
	}
	return DefaultRegionGroup
}
