package app

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
)

type csvReader struct{}

func (csvReader) Read(data []byte) (*Table, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	t := &Table{}
	line := 0
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return t, nil
		}
		if err != nil {
			return nil, domain.Validation(domain.CodeInvalidInput, "the CSV file could not be read: "+err.Error())
		}
		line++
		t.Rows = append(t.Rows, TableRow{Line: line, Cells: rec})
	}
}

type jsonReader struct{}

// Read accepts an array of codes or of objects; an object's keys are the headers.
func (jsonReader) Read(data []byte) (*Table, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, domain.Validation(domain.CodeInvalidInput, "the JSON file must be an array of codes or of objects such as {\"code\": ..., \"expiry\": ...}")
	}
	t := &Table{}
	index := map[string]int{}
	objs := make([]map[string]any, len(raw))
	for i, item := range raw {
		var s string
		if json.Unmarshal(item, &s) == nil {
			t.Rows = append(t.Rows, TableRow{Line: i + 1, Cells: []string{s}})
			continue
		}
		var obj map[string]any
		if json.Unmarshal(item, &obj) != nil {
			t.Rows = append(t.Rows, TableRow{Line: i + 1})
			continue
		}
		objs[i] = obj
		for k := range obj {
			if _, seen := index[k]; !seen {
				index[k] = len(t.Header)
				t.Header = append(t.Header, k)
			}
		}
	}
	if len(index) == 0 {
		return t, nil
	}
	// Rebuild in file order now the header is complete; plain strings land in the code column.
	rows := make([]TableRow, 0, len(raw))
	for i, item := range raw {
		cells := make([]string, len(t.Header))
		var s string
		switch {
		case objs[i] != nil:
			for k, v := range objs[i] {
				cells[index[k]] = jsonCell(v)
			}
		case json.Unmarshal(item, &s) == nil:
			cells[codeColumn(t.Header)] = s
		}
		rows = append(rows, TableRow{Line: i + 1, Cells: cells})
	}
	t.Rows = rows
	return t, nil
}

func codeColumn(header []string) int {
	if i, ok := resolveColumns(header, nil)[FieldCode]; ok {
		return i
	}
	return 0
}

func jsonCell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

type xlsxReader struct{}

// Read takes the first sheet. Cells are read raw so a date cell arrives as its serial number, which parseExpiry knows.
func (xlsxReader) Read(data []byte) (*Table, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 200 << 20, UnzipXMLSizeLimit: 50 << 20})
	if err != nil {
		return nil, domain.Validation(domain.CodeInvalidInput, "the Excel file could not be read: "+err.Error())
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return &Table{}, nil
	}
	rows, err := f.Rows(sheets[0])
	if err != nil {
		return nil, domain.Validation(domain.CodeInvalidInput, "the Excel sheet could not be read: "+err.Error())
	}
	defer rows.Close()
	t := &Table{}
	line := 0
	for rows.Next() {
		line++
		cells, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, domain.Validation(domain.CodeInvalidInput, "the Excel sheet could not be read: "+err.Error())
		}
		if allBlank(cells) {
			continue
		}
		t.Rows = append(t.Rows, TableRow{Line: line, Cells: cells})
		if len(t.Rows) > MaxCouponRows {
			break // enough to reject the file; do not read a million-row sheet
		}
	}
	return t, nil
}

func allBlank(cells []string) bool {
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}
