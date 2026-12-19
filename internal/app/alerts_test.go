package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCountWordingAgreesWithTheNumber(t *testing.T) {
	cases := []struct {
		n      int
		plural string
		verb   string
	}{
		{1, "1 voucher", "expires"},
		{0, "0 vouchers", "expire"},
		{2, "2 vouchers", "expire"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.plural, plural(tc.n, "voucher"))
		assert.Equal(t, tc.verb, verbFor(tc.n, "expires", "expire"))
	}
}

func TestOverviewHasNoFraudReviewTask(t *testing.T) {
	for _, r := range DefaultAlertRules() {
		assert.NotEqual(t, "open_flags", r.Kind(), "fraud review is not an Overview to-do")
	}
}
