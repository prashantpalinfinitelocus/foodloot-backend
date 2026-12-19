package integration

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app/port"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

func xlsxBytes(t *testing.T, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	for i, r := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, err)
		require.NoError(t, f.SetSheetRow(f.GetSheetName(0), cell, &r))
	}
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	return buf.Bytes()
}

func TestOneExcelFileFeedsSeveralRewardsAndKeepsFileExpiry(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	expiry := time.Date(2027, 9, 15, 0, 0, 0, 0, time.UTC)
	loot := func(i, v int) []any {
		return []any{"PLACEHOLDER", expiry, c.loot.Name, v, fmt.Sprintf("S%d", i)}
	}
	file := xlsxBytes(t, [][]any{
		{"Voucher Code", "Expiry date", "Reward", "Value", "Set"},
		{"BITEROW001", expiry, c.bite.Name, 20, ""},
		{"BITEROW002", expiry, c.bite.ID, 20, ""},
		{"BITEROW003", nil, c.bite.Name, 20, ""},
		{"BITEROW004", expiry, "No such reward", 20, ""},
		{"BITEROW005", expiry, "", 20, ""},
		loot(1, 3333), loot(1, 3333), loot(1, 3333),
		loot(2, 3333), loot(2, 3333), loot(2, 3000),
	})
	// Rows of one set need distinct codes; overwrite the placeholders.
	for i := 7; i <= 12; i++ {
		cell := fmt.Sprintf("A%d", i)
		require.NoError(t, setCell(&file, cell, fmt.Sprintf("LOOT%06d", i)))
	}
	batch, err := e.coupons.UploadFile(e.ctx, e.admin, app.UploadInput{PartnerID: c.partner.ID, FileName: "mixed.xlsx", Data: file})
	require.NoError(t, err)

	assert.Equal(t, 11, batch.TotalRows)
	assert.Equal(t, 5, batch.ValidRows, "two bite vouchers and one complete Rs 9,999 Loot set")
	assert.Equal(t, 6, batch.ErrorRows)
	reasons := map[int]string{}
	for _, re := range batch.Errors {
		reasons[re.Row] = re.Reason
	}
	assert.Equal(t, "missing expiry date", reasons[4])
	assert.Contains(t, reasons[5], "unknown reward")
	assert.Contains(t, reasons[6], "missing reward")
	assert.Contains(t, reasons[10], "must be exactly Rs 9999", "the second set adds up to Rs 9,666")
	assert.Empty(t, batch.RewardID, "a multi-reward file belongs to no single reward")
	require.Len(t, batch.Rewards, 2)

	_, err = e.coupons.Publish(e.ctx, e.admin, batch.ID)
	require.NoError(t, err)
	stock, err := e.store.Repos().Coupons.StockByReward(e.ctx, []string{c.bite.ID, c.loot.ID}, e.clock.Now())
	require.NoError(t, err)
	assert.Equal(t, 2, stock[c.bite.ID])
	assert.Equal(t, 3, stock[c.loot.ID])

	coupons, _, err := e.coupons.List(e.ctx, e.admin, port.CouponFilter{BatchID: batch.ID, Page: port.Page{Limit: 50}})
	require.NoError(t, err)
	for _, cp := range coupons {
		assert.Equal(t, time.Date(2027, 9, 15, 23, 59, 59, 0, domain.IST), cp.ExpiresAt.In(domain.IST), "expiry comes from the file, not a default")
	}
	for _, reward := range []string{c.bite.ID, c.loot.ID} {
		list, total, err := e.coupons.ListBatches(e.ctx, e.admin, reward, port.Page{Limit: 10})
		require.NoError(t, err)
		assert.EqualValues(t, 1, total, "the batch shows under each reward it holds")
		assert.Equal(t, batch.ID, list[0].ID)
	}
}

func setCell(file *[]byte, cell, value string) error {
	f, err := excelize.OpenReader(bytes.NewReader(*file))
	if err != nil {
		return err
	}
	if err := f.SetCellValue(f.GetSheetName(0), cell, value); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return err
	}
	*file = buf.Bytes()
	return nil
}

func TestUploadWithLayoutIsSavedOnThePartner(t *testing.T) {
	e := newEnv(t)
	c := e.seedCatalog()
	csv := "Serial,Ends\nSERIAL0001,2027-10-01\n"
	layout := map[string]string{"code": "Serial", "expiry": "Ends"}
	b, err := e.coupons.UploadFile(e.ctx, e.admin, app.UploadInput{RewardID: c.bite.ID, FileName: "p.csv", Data: []byte(csv), Layout: layout})
	require.NoError(t, err)
	assert.Equal(t, 1, b.ValidRows)

	again, err := e.coupons.UploadFile(e.ctx, e.admin, app.UploadInput{RewardID: c.bite.ID, FileName: "q.csv", Data: []byte("Serial,Ends\nSERIAL0002,2027-10-01\n")})
	require.NoError(t, err)
	assert.Equal(t, 1, again.ValidRows, "the saved layout is applied without being sent again")
}

func TestUploadWithoutRewardOrPartnerIsRejected(t *testing.T) {
	e := newEnv(t)
	_, err := e.coupons.UploadFile(e.ctx, e.admin, app.UploadInput{FileName: "a.csv", Data: []byte("code,expiry\n")})
	assert.Equal(t, domain.CodeInvalidInput, errCode(err))
}
