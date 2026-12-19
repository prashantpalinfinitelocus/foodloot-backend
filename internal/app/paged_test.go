package app

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
)

func TestPaged(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	cases := []struct {
		name string
		page port.Page
		want []int
	}{
		{"first page", port.Page{Limit: 2}, []int{1, 2}},
		{"middle page", port.Page{Limit: 2, Offset: 2}, []int{3, 4}},
		{"short last page", port.Page{Limit: 2, Offset: 4}, []int{5}},
		{"past the end is empty", port.Page{Limit: 2, Offset: 9}, []int{}},
		{"no limit returns all", port.Page{}, items},
		{"negative offset clamps", port.Page{Limit: 2, Offset: -3}, []int{1, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { assert.Equal(t, c.want, paged(items, c.page)) })
	}
}
