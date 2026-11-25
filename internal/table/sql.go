package table

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"

	_ "github.com/microsoft/go-mssqldb" // Azure SQL / SQL Server: driver name "sqlserver"
)

const QueryTimeout = 60 * time.Second

var selectOnly = regexp.MustCompile(`(?is)^\s*(select|with)\b`)
var forbidden = regexp.MustCompile(`(?i)\b(insert|update|delete|drop|alter|truncate|merge|exec|execute|create|grant|revoke)\b`)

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

func LoadSQL(db *sql.DB, query string, limit int) (*Table, error) {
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
	layouts := make([]string, len(cols))
	if cts, err := rows.ColumnTypes(); err == nil {
		for i, ct := range cts {
			name := strings.ToUpper(ct.DatabaseTypeName())
			t.Types[i] = name
			layouts[i] = "2006-01-02 15:04:05"
			if name == "DATE" {
				layouts[i] = "2006-01-02"
			}
		}
	}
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
				// One layout per column, so every cell parses the same way later.
				lay := layouts[i]
				if lay == "" {
					lay = "2006-01-02 15:04:05"
				}
				row[i] = x.Format(lay)

			}
		}
		t.Rows = append(t.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(t.Headers) == 0 {
		return nil, errors.New("query returned no columns")
	}
	return t, nil
}
