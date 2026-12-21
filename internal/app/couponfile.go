package app

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

// MaxCouponRows is the most rows one voucher file may hold (PRD section 14).
const MaxCouponRows = 50_000

// Voucher code length bounds from PRD section 14.
const (
	minCouponCodeLen = 8
	maxCouponCodeLen = 12
	maxRowErrors     = 5000 // keeps one bad file from bloating the batch record
)

// FileField is a column a voucher file can carry. A partner's saved layout maps each field to the header the QSR uses.
type FileField string

const (
	FieldCode   FileField = "code"
	FieldExpiry FileField = "expiry"
	FieldReward FileField = "reward" // reward id or name, when one file holds vouchers for several rewards
	FieldValue  FileField = "value"  // face value in Rs, summed to check a Loot set
	FieldSet    FileField = "set"    // Loot set label, when the file groups the vouchers of a set itself
)

// fieldAliases are the headers recognised without a saved layout. A new field is one entry here.
var fieldAliases = map[FileField][]string{
	FieldCode:   {"code", "coupon_code", "coupon", "couponcode", "voucher_code", "voucher", "vouchercode"},
	FieldExpiry: {"expiry", "expiry_date", "expires_at", "expires", "valid_till", "valid_until", "date_of_expiry", "expiration_date"},
	FieldReward: {"reward", "reward_id", "reward_name", "offer"},
	FieldValue:  {"value", "face_value", "amount", "denomination", "value_inr"},
	FieldSet:    {"set", "set_id", "loot_set", "loot_set_id"},
}

// CouponRow is one voucher read from an uploaded file, with its source line for error reporting.
type CouponRow struct {
	Line       int
	Code       string
	ExpiryText string    // the cell as written, for error messages
	Expiry     time.Time // zero when missing or unreadable
	Reward     string
	Value      int64
	HasValue   bool
	Set        string
}

// Table is a file read into rows of cells, whatever the format. Header is set when the format carries one explicitly
// (JSON keys); for CSV and Excel it stays nil and the first row is a header only if it looks like one.
type Table struct {
	Header []string
	Rows   []TableRow
}

type TableRow struct {
	Line  int
	Cells []string
}

// TableReader turns one file format into a Table. Supporting a new format is one reader and one registration.
type TableReader interface {
	Read(data []byte) (*Table, error)
}

// tableReaders maps a lower-case file extension to its reader.
var tableReaders = map[string]TableReader{
	".csv":  csvReader{},
	".txt":  csvReader{},
	".json": jsonReader{},
	".xlsx": xlsxReader{},
}

// ParseCouponFile reads a CSV, Excel (.xlsx) or JSON voucher file. Columns are found by the partner's saved layout
// first, then by common header names; a file with no recognisable header is read as code then expiry. Rows are not
// judged here, only read: ValidateCouponRows does the checks.
func ParseCouponFile(name string, data []byte, layout map[string]string) ([]CouponRow, error) {
	if err := domain.ValidateUploadName(name); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(name))
	reader, ok := tableReaders[ext]
	if !ok {
		if ext == ".xls" {
			return nil, domain.Validation(domain.CodeInvalidInput, "old .xls files are not supported: save the sheet as .xlsx or CSV")
		}
		return nil, domain.Validation(domain.CodeInvalidInput, "upload a .csv, .xlsx or .json file")
	}
	// The content has to match the extension: an .xlsx is a zip, a .csv or .json is text with no binary bytes.
	if ext == ".xlsx" && !bytes.HasPrefix(data, []byte("PK\x03\x04")) || ext != ".xlsx" && bytes.IndexByte(data, 0) >= 0 {
		return nil, domain.Validation(domain.CodeInvalidInput, "the file content does not match its type")
	}
	table, err := reader.Read(data)
	if err != nil {
		return nil, err
	}
	if len(table.Rows) > MaxCouponRows {
		return nil, domain.Validation(domain.CodeInvalidInput, "a file can hold at most 50,000 rows")
	}
	return mapRows(table, layout), nil
}

func normHeader(h string) string {
	return strings.NewReplacer(" ", "_", "-", "_").Replace(strings.ToLower(strings.TrimSpace(h)))
}

// resolveColumns finds each field's column index in the header. A partner's layout wins over the built-in aliases.
func resolveColumns(header []string, layout map[string]string) map[FileField]int {
	index := make(map[string]int, len(header))
	for i, h := range header {
		if _, dup := index[normHeader(h)]; !dup {
			index[normHeader(h)] = i
		}
	}
	cols := make(map[FileField]int)
	for field, aliases := range fieldAliases {
		candidates := aliases
		if custom := layout[string(field)]; custom != "" {
			candidates = append([]string{normHeader(custom)}, aliases...)
		}
		for _, cand := range candidates {
			if i, ok := index[cand]; ok {
				cols[field] = i
				break
			}
		}
	}
	return cols
}

// looksLikeHeader is true when any cell names a voucher file column, by the partner's layout or a common alias, so a
// plain list of codes with no header still reads as data.
func looksLikeHeader(rec []string, layout map[string]string) bool {
	known := map[string]bool{}
	for field, aliases := range fieldAliases {
		for _, a := range aliases {
			known[a] = true
		}
		if custom := layout[string(field)]; custom != "" {
			known[normHeader(custom)] = true
		}
	}
	for _, h := range rec {
		if known[normHeader(h)] {
			return true
		}
	}
	return false
}

func mapRows(t *Table, layout map[string]string) []CouponRow {
	if t.Header == nil && len(t.Rows) > 0 && looksLikeHeader(t.Rows[0].Cells, layout) {
		t.Header, t.Rows = t.Rows[0].Cells, t.Rows[1:]
	}
	cols := map[FileField]int{FieldCode: 0, FieldExpiry: 1}
	if t.Header != nil {
		cols = resolveColumns(t.Header, layout)
		if _, ok := cols[FieldCode]; !ok {
			cols[FieldCode] = 0
		}
	}
	cell := func(r TableRow, f FileField) string {
		if i, ok := cols[f]; ok && i < len(r.Cells) {
			return strings.TrimSpace(r.Cells[i])
		}
		return ""
	}
	rows := make([]CouponRow, 0, len(t.Rows))
	for _, r := range t.Rows {
		row := CouponRow{Line: r.Line, Code: cell(r, FieldCode), ExpiryText: cell(r, FieldExpiry), Reward: cell(r, FieldReward), Set: cell(r, FieldSet)}
		row.Expiry = parseExpiry(row.ExpiryText)
		if v := cell(r, FieldValue); v != "" {
			if n, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64); err == nil && n >= 0 {
				row.Value, row.HasValue = int64(n), true
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// expiryLayouts are the date spellings accepted, day-first for the slash and dash forms as in India.
var expiryLayouts = []string{
	"2006-01-02", "02-01-2006", "02/01/2006", "2-1-2006", "2/1/2006", "02-Jan-2006", "2 Jan 2006", "02 Jan 2006",
	"2006-01-02 15:04", "2006-01-02 15:04:05", "02-01-2006 15:04", time.RFC3339,
}

// parseExpiry reads an expiry cell. A bare date means the end of that IST day, so a voucher "valid till 02-01-2028"
// is usable all through the 2nd. An Excel date serial (a raw spreadsheet date cell) is understood too.
func parseExpiry(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && n > 20000 && n < 80000 {
		return endOfISTDay(excelSerialDate(n))
	}
	for _, layout := range expiryLayouts {
		t, err := time.ParseInLocation(layout, s, domain.IST)
		if err != nil {
			continue
		}
		if strings.Contains(layout, "15:04") || layout == time.RFC3339 {
			return t
		}
		return endOfISTDay(t)
	}
	return time.Time{}
}

func endOfISTDay(t time.Time) time.Time {
	return domain.StartOfISTDay(t).AddDate(0, 0, 1).Add(-time.Second)
}

// excelSerialDate converts a spreadsheet serial (days since 1899-12-30) to that calendar date in IST.
func excelSerialDate(n float64) time.Time {
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, domain.IST)
	return base.AddDate(0, 0, int(n))
}

// ValidateCouponRows splits rows into usable ones and per-row errors: missing or malformed code, missing, past or
// within-7-days expiry, repeated in the file, or already present for the partner. Errors are capped so one bad file cannot bloat
// the batch record, but every bad row is counted.
func ValidateCouponRows(rows []CouponRow, existing map[string]bool, now time.Time) (valid []CouponRow, errs []domain.RowError, errorRows int) {
	seen := make(map[string]bool, len(rows))
	reject := func(row CouponRow, reason string) {
		errorRows++
		if len(errs) < maxRowErrors {
			errs = append(errs, domain.RowError{Row: row.Line, Code: row.Code, Reason: reason})
		}
	}
	for _, row := range rows {
		switch {
		case row.Code == "":
			reject(row, "missing voucher code")
		case len(row.Code) < minCouponCodeLen || len(row.Code) > maxCouponCodeLen:
			reject(row, "code must be 8 to 12 characters")
		case strings.IndexFunc(row.Code, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0:
			reject(row, "code must not contain spaces or control characters")
		case row.ExpiryText == "":
			reject(row, "missing expiry date")
		case row.Expiry.IsZero():
			reject(row, "expiry date is not a date (use DD-MM-YYYY or YYYY-MM-DD)")
		case !row.Expiry.After(now):
			reject(row, "expiry date is in the past")
		case row.Expiry.Before(now.Add(domain.MinRemainingValidity)):
			reject(row, "expires within 7 days: a voucher needs at least 7 days of validity left to be uploaded")
		case seen[row.Code]:
			reject(row, "duplicate code in this file")
		case existing[row.Code]:
			reject(row, "code already uploaded for this partner")
		default:
			seen[row.Code] = true
			valid = append(valid, row)
		}
	}
	return valid, errs, errorRows
}

// CheckLootSets keeps only complete Loot sets that add up to exactly Rs 9,999. A set is the rows sharing a Set label,
// or, when the file has none, each run of setSize consecutive rows. A set's total is the sum of its Value cells, or
// faceValue per voucher when the file gives no values. Rows of a bad set are rejected together.
func CheckLootSets(rows []CouponRow, setSize int, faceValue int64) (ok []CouponRow, errs []domain.RowError) {
	if setSize < 1 {
		setSize = 1
	}
	groups := lootGroups(rows, setSize)
	for _, g := range groups {
		reason := ""
		switch {
		case len(g.rows) != setSize:
			reason = fmt.Sprintf("incomplete Loot set: it has %d voucher(s), a set needs %d", len(g.rows), setSize)
		case g.total(faceValue) != domain.LootValueINR:
			reason = fmt.Sprintf("Loot set totals Rs %d, it must be exactly Rs %d", g.total(faceValue), domain.LootValueINR)
		}
		for _, r := range g.rows {
			if reason == "" {
				ok = append(ok, r)
			} else {
				errs = append(errs, domain.RowError{Row: r.Line, Code: r.Code, Reason: reason})
			}
		}
	}
	sort.SliceStable(ok, func(i, j int) bool { return ok[i].Line < ok[j].Line })
	return ok, errs
}

type lootGroup struct{ rows []CouponRow }

func (g lootGroup) total(faceValue int64) int64 {
	var sum int64
	for _, r := range g.rows {
		if r.HasValue {
			sum += r.Value
		} else {
			sum += faceValue
		}
	}
	return sum
}

func lootGroups(rows []CouponRow, setSize int) []lootGroup {
	var out []lootGroup
	byLabel := map[string]int{}
	var run lootGroup
	for _, r := range rows {
		if r.Set != "" {
			i, ok := byLabel[r.Set]
			if !ok {
				i = len(out)
				byLabel[r.Set] = i
				out = append(out, lootGroup{})
			}
			out[i].rows = append(out[i].rows, r)
			continue
		}
		run.rows = append(run.rows, r)
		if len(run.rows) == setSize {
			out = append(out, run)
			run = lootGroup{}
		}
	}
	if len(run.rows) > 0 {
		out = append(out, run)
	}
	return out
}

// ErrorsCSV renders rejected rows so an admin can fix and re-upload them.
func ErrorsCSV(errs []domain.RowError) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"row", "code", "reason"})
	for _, e := range errs {
		_ = w.Write([]string{strconv.Itoa(e.Row), e.Code, e.Reason})
	}
	w.Flush()
	return buf.Bytes()
}
