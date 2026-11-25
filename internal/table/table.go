// Package table loads and saves tabular data (CSV).
package table

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
)

type Table struct {
	Headers []string
	Rows    [][]string
	Types   []string
}

// LoadCSV reads a CSV file (UTF-8, optional BOM). Ragged rows are padded.
func LoadCSV(path string) (*Table, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, errors.New("file is empty")
	}
	t := &Table{Headers: recs[0], Rows: recs[1:]}
	n := len(t.Headers)
	for i, row := range t.Rows {
		for len(row) < n {
			row = append(row, "")
		}
		t.Rows[i] = row[:n]
	}
	return t, nil
}

// SaveCSV writes the table as CSV.
func (t *Table) SaveCSV(path string) error {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(t.Headers); err != nil {
		return err
	}
	if err := w.WriteAll(t.Rows); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// Column returns all cells of column i.
func (t *Table) Column(i int) []string {
	out := make([]string, len(t.Rows))
	for r, row := range t.Rows {
		out[r] = row[i]
	}
	return out
}
