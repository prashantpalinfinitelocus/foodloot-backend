package app

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

var fileNow = time.Date(2027, 3, 1, 12, 0, 0, 0, domain.IST)

func TestParseCSVFindsColumnsByHeaderAndLayout(t *testing.T) {
	rows, err := ParseCouponFile("a.csv", []byte("Note,Voucher Code,Valid Till,Reward\nx,ABCD1234,02-01-2028,Rs 50 off\n"), nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "ABCD1234", rows[0].Code)
	assert.Equal(t, "Rs 50 off", rows[0].Reward)
	assert.Equal(t, time.Date(2028, 1, 2, 23, 59, 59, 0, domain.IST), rows[0].Expiry, "a bare date is valid through that IST day")

	rows, err = ParseCouponFile("b.csv", []byte("Serial,Ends\nZZZZ9999,2028-01-02\n"), map[string]string{"code": "Serial", "expiry": "Ends"})
	require.NoError(t, err)
	assert.Equal(t, "ZZZZ9999", rows[0].Code, "the partner's saved layout maps their headers")
	assert.False(t, rows[0].Expiry.IsZero())
}

func TestParseHeaderlessCSVReadsCodeThenExpiry(t *testing.T) {
	rows, err := ParseCouponFile("a.csv", []byte("ABCD1234,2028-01-02\nEFGH5678\n"), nil)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.False(t, rows[0].Expiry.IsZero())
	assert.True(t, rows[1].Expiry.IsZero())
}

func TestParseJSONArraysOfCodesAndObjects(t *testing.T) {
	rows, err := ParseCouponFile("a.json", []byte(`[{"code":"ABCD1234","expiry":"2028-01-02","value":3333,"set":"S1"},{"code":"EFGH5678"}]`), nil)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, int64(3333), rows[0].Value)
	assert.Equal(t, "S1", rows[0].Set)
	assert.True(t, rows[1].Expiry.IsZero())

	rows, err = ParseCouponFile("b.json", []byte(`["ABCD1234","EFGH5678"]`), nil)
	require.NoError(t, err)
	assert.Equal(t, "EFGH5678", rows[1].Code)

	_, err = ParseCouponFile("c.json", []byte(`{"not":"an array"}`), nil)
	assert.Error(t, err)
}

func TestParseXLSXReadsDatesAsSerialsOrText(t *testing.T) {
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	require.NoError(t, f.SetSheetRow(sheet, "A1", &[]any{"Code", "Expiry date"}))
	require.NoError(t, f.SetSheetRow(sheet, "A2", &[]any{"ABCD1234", time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC)}))
	require.NoError(t, f.SetSheetRow(sheet, "A3", &[]any{"EFGH5678", "03-01-2028"}))
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))

	rows, err := ParseCouponFile("a.xlsx", buf.Bytes(), nil)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, 2, rows[0].Line, "line numbers are spreadsheet rows, header included")
	assert.Equal(t, time.Date(2028, 1, 2, 23, 59, 59, 0, domain.IST), rows[0].Expiry)
	assert.Equal(t, time.Date(2028, 1, 3, 23, 59, 59, 0, domain.IST), rows[1].Expiry)
}

func TestParseRejectsUnknownFormatsAndOversizeFiles(t *testing.T) {
	_, err := ParseCouponFile("a.xls", nil, nil)
	assert.Error(t, err)
	_, err = ParseCouponFile("a.pdf", nil, nil)
	assert.Error(t, err)

	items := make([]string, MaxCouponRows+1)
	for i := range items {
		items[i] = "ABCD1234"
	}
	big, _ := json.Marshal(items)
	_, err = ParseCouponFile("big.json", big, nil)
	assert.Error(t, err, "50,000 rows is the limit")
	items = items[:MaxCouponRows]
	big, _ = json.Marshal(items)
	_, err = ParseCouponFile("ok.json", big, nil)
	assert.NoError(t, err)
}

func TestValidateCouponRowsAppliesEveryPRDCheck(t *testing.T) {
	future := fileNow.AddDate(0, 6, 0)
	rows := []CouponRow{
		{Line: 2, Code: "GOODCODE1", ExpiryText: "x", Expiry: future},
		{Line: 3, Code: "", ExpiryText: "x", Expiry: future},
		{Line: 4, Code: "SHORT", ExpiryText: "x", Expiry: future},
		{Line: 5, Code: "WAYTOOLONGCODE1", ExpiryText: "x", Expiry: future},
		{Line: 6, Code: "NOEXPIRY1"},
		{Line: 7, Code: "BADEXPIRY1", ExpiryText: "soon"},
		{Line: 8, Code: "PASTEXP11", ExpiryText: "x", Expiry: fileNow.Add(-time.Hour)},
		{Line: 9, Code: "GOODCODE1", ExpiryText: "x", Expiry: future},
		{Line: 10, Code: "HAVEALREADY", ExpiryText: "x", Expiry: future},
		{Line: 11, Code: "SPACE IN1", ExpiryText: "x", Expiry: future},
		{Line: 12, Code: "ABCDEFGH", ExpiryText: "x", Expiry: future},
		{Line: 13, Code: "ABCDEFGHIJKL", ExpiryText: "x", Expiry: future},
	}
	valid, errs, n := ValidateCouponRows(rows, map[string]bool{"HAVEALREADY": true}, fileNow)
	assert.Len(t, valid, 3, "8 and 12 characters are the inclusive bounds")
	assert.Equal(t, 9, n)
	reasons := map[int]string{}
	for _, e := range errs {
		reasons[e.Row] = e.Reason
	}
	assert.Contains(t, reasons[3], "missing voucher code")
	assert.Contains(t, reasons[4], "8 to 12")
	assert.Contains(t, reasons[5], "8 to 12")
	assert.Equal(t, "missing expiry date", reasons[6])
	assert.Contains(t, reasons[7], "not a date")
	assert.Contains(t, reasons[8], "past")
	assert.Contains(t, reasons[9], "duplicate")
	assert.Contains(t, reasons[10], "already uploaded")
	assert.Contains(t, reasons[11], "spaces")
}

func TestValidateCouponRowsFlagsVouchersExpiringWithinSevenDays(t *testing.T) {
	cases := []struct {
		name   string
		expiry time.Time
		ok     bool
	}{
		{"tomorrow", fileNow.AddDate(0, 0, 1), false},
		{"six days left", fileNow.AddDate(0, 0, 6), false},
		{"just under seven days", fileNow.Add(7*24*time.Hour - time.Minute), false},
		{"exactly seven days", fileNow.Add(7 * 24 * time.Hour), true},
		{"a month", fileNow.AddDate(0, 1, 0), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			valid, errs, n := ValidateCouponRows([]CouponRow{{Line: 2, Code: "SOONCODE1", ExpiryText: "x", Expiry: tc.expiry}}, nil, fileNow)
			if tc.ok {
				assert.Len(t, valid, 1)
				assert.Zero(t, n)
				return
			}
			require.Len(t, errs, 1)
			assert.Equal(t, 1, n)
			assert.Contains(t, errs[0].Reason, "7 days")
		})
	}
}

func TestCheckLootSets(t *testing.T) {
	row := func(line int, code string, v int64, set string) CouponRow {
		return CouponRow{Line: line, Code: code, Value: v, HasValue: true, Set: set}
	}
	t.Run("sets of values by consecutive run", func(t *testing.T) {
		ok, errs := CheckLootSets([]CouponRow{
			row(2, "AAAAAAA1", 3333, ""), row(3, "AAAAAAA2", 3333, ""), row(4, "AAAAAAA3", 3333, ""), // 9,999
			row(5, "BBBBBBB1", 3333, ""), row(6, "BBBBBBB2", 3333, ""), row(7, "BBBBBBB3", 3000, ""), // 9,666
			row(8, "CCCCCCC1", 3333, ""), // incomplete
		}, 3, 3333)
		assert.Len(t, ok, 3)
		require.Len(t, errs, 4)
		assert.Contains(t, errs[0].Reason, "must be exactly Rs 9999")
		assert.Contains(t, errs[3].Reason, "incomplete Loot set")
	})
	t.Run("explicit set labels and varying values", func(t *testing.T) {
		rows := []CouponRow{row(2, "AAAAAAA1", 999, "S1"), row(3, "BBBBBBB1", 9999, "S2")}
		for i := 0; i < 9; i++ {
			rows = append(rows, row(10+i, "CCCCCCC"+string(rune('a'+i)), 1000, "S1"))
		}
		ok, errs := CheckLootSets(rows, 10, 0)
		assert.Len(t, ok, 10, "S1 is 999 + 9 x 1000 = 9,999; S2 is one voucher where ten are needed")
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0].Reason, "incomplete")
	})
	t.Run("face value stands in when the file has no values", func(t *testing.T) {
		rows := []CouponRow{{Line: 2, Code: "AAAAAAA1"}, {Line: 3, Code: "AAAAAAA2"}, {Line: 4, Code: "AAAAAAA3"}}
		ok, _ := CheckLootSets(rows, 3, 3333)
		assert.Len(t, ok, 3)
		ok, _ = CheckLootSets(rows, 3, 3000)
		assert.Empty(t, ok)
	})
}

func TestSampleRowsAreTheFirstReadyRowsInFileOrder(t *testing.T) {
	st := func(line int, code string) stagedCoupon {
		return stagedCoupon{row: CouponRow{Line: line, Code: code, Expiry: fileNow}, rewardID: "r1"}
	}
	// Grouped by reward the staged order is not the file order; row 3 was rejected so it is absent.
	got := sampleRows([]stagedCoupon{st(9, "NINE0000"), st(2, "TWO00000"), st(4, "FOUR0000"), st(5, "FIVE0000")})
	require.Len(t, got, sampleCount)
	assert.Equal(t, []int{2, 4, 5}, []int{got[0].Row, got[1].Row, got[2].Row})
	assert.Equal(t, "TWO00000", got[0].Code)
	assert.Empty(t, sampleRows(nil))
}
