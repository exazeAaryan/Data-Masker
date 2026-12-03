package table

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	// Database drivers register themselves with database/sql.
	_ "github.com/microsoft/go-mssqldb" // Azure SQL / SQL Server: driver name "sqlserver"
	_ "github.com/sijms/go-ora/v2"      // Oracle (pure Go, no Oracle client needed): driver name "oracle"
)

// QueryTimeout bounds every query so a bad one can't hang the app.
const QueryTimeout = 60 * time.Second

var selectOnly = regexp.MustCompile(`(?is)^\s*(select|with)\b`)
var forbidden = regexp.MustCompile(`(?i)\b(insert|update|delete|drop|alter|truncate|merge|exec|execute|create|grant|revoke)\b`)

// OpenSQL connects using the given driver ("sqlserver") and connection string.
func OpenSQL(driver, connString string) (*sql.DB, error) {
	db, err := sql.Open(driver, connString)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// LoadSQL runs a read-only query and loads at most limit rows into a Table.
// All values become strings; DECIMAL/NUMERIC arrive as text so they stay exact.
func LoadSQL(db *sql.DB, query string, limit int) (*Table, error) {
	query = strings.TrimRight(strings.TrimSpace(query), "; \t\r\n") // Oracle rejects a trailing ';'
	if !selectOnly.MatchString(query) || forbidden.MatchString(query) {
		return nil, errors.New("only plain SELECT queries are allowed")
	}
	if limit <= 0 {
		limit = 50_000
	}
	ctx, cancel := context.WithTimeout(context.Background(), QueryTimeout)
	defer cancel()

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	t := &Table{Headers: cols, Types: make([]string, len(cols))}
	if cts, err := rows.ColumnTypes(); err == nil {
		for i, ct := range cts {
			t.Types[i] = strings.ToUpper(ct.DatabaseTypeName())
		}
	}

	// Time values are formatted after the scan: one layout per column, decided from the data
	// (Oracle DATE carries a time of day, SQL Server DATE does not), so every cell of a column
	// can later be parsed with the same layout.
	type timeCell struct {
		r, c int
		v    time.Time
	}
	var times []timeCell
	hasTime := make([]bool, len(cols))

	for rows.Next() {
		if len(t.Rows) >= limit {
			break
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			switch x := v.(type) {
			case nil:
				row[i] = ""
			case []byte:
				row[i] = string(x) // DECIMAL arrives as text, so it stays exact
			case time.Time:
				if x.Hour() != 0 || x.Minute() != 0 || x.Second() != 0 {
					hasTime[i] = true
				}
				times = append(times, timeCell{len(t.Rows), i, x})
			case float64:
				row[i] = strconv.FormatFloat(x, 'f', -1, 64) // never "1.2e+06"
			case float32:
				row[i] = strconv.FormatFloat(float64(x), 'f', -1, 32)
			default:
				row[i] = strings.TrimSpace(fmt.Sprint(x))
			}
		}
		t.Rows = append(t.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, tc := range times {
		lay := "2006-01-02"
		if hasTime[tc.c] {
			lay = "2006-01-02 15:04:05"
		}
		t.Rows[tc.r][tc.c] = tc.v.Format(lay)
	}
	if len(t.Headers) == 0 {
		return nil, errors.New("query returned no columns")
	}
	return t, nil
}
