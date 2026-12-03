package table

import (
	"database/sql"
	"database/sql/driver"
	"io"
	"net/url"
	"testing"
	"time"
)

// ---- minimal fake database/sql driver ----
type fakeDriver struct{}
type fakeConn struct{}
type fakeStmt struct{ q string }
type fakeRows struct {
	i int
}

var fakeQueries []string

func (fakeDriver) Open(string) (driver.Conn, error)           { return fakeConn{}, nil }
func (fakeConn) Prepare(q string) (driver.Stmt, error)        { return fakeStmt{q}, nil }
func (fakeConn) Close() error                                 { return nil }
func (fakeConn) Begin() (driver.Tx, error)                    { return nil, io.EOF }
func (s fakeStmt) Close() error                               { return nil }
func (s fakeStmt) NumInput() int                              { return -1 }
func (s fakeStmt) Exec([]driver.Value) (driver.Result, error) { return nil, io.EOF }
func (s fakeStmt) Query([]driver.Value) (driver.Rows, error) {
	fakeQueries = append(fakeQueries, s.q)
	return &fakeRows{}, nil
}
func (r *fakeRows) Columns() []string { return []string{"ID", "AMOUNT", "D", "TS", "NOTE"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) ColumnTypeDatabaseTypeName(i int) string {
	return []string{"NUMBER", "BINARY_DOUBLE", "DATE", "TIMESTAMP", "VARCHAR2"}[i]
}
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.i >= 3 {
		return io.EOF
	}
	r.i++
	dest[0] = int64(r.i)
	dest[1] = 1234567.5 * float64(r.i) // would print as 1.2345675e+06 with fmt.Sprint
	dest[2] = time.Date(2024, 3, r.i, 0, 0, 0, 0, time.UTC)
	dest[3] = time.Date(2024, 3, r.i, 0, 0, 0, 0, time.UTC)
	if r.i == 2 {
		dest[3] = time.Date(2024, 3, 2, 13, 45, 9, 0, time.UTC) // one row has a time of day
	}
	if r.i == 3 {
		dest[4] = nil
	} else {
		dest[4] = []byte("abc")
	}
	return nil
}

func init() { sql.Register("fake", fakeDriver{}) }

func TestLoadSQLFormatting(t *testing.T) {
	db, _ := sql.Open("fake", "")
	tb, err := LoadSQL(db, "  SELECT * FROM t ;  ", 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := fakeQueries[len(fakeQueries)-1]; got != "SELECT * FROM t" {
		t.Fatalf("trailing semicolon not stripped: %q", got)
	}
	if tb.Rows[0][1] != "1234567.5" {
		t.Fatalf("float formatted as %q", tb.Rows[0][1])
	}
	if tb.Rows[0][2] != "2024-03-01" {
		t.Fatalf("all-midnight column should be date only, got %q", tb.Rows[0][2])
	}
	if tb.Rows[0][3] != "2024-03-01 00:00:00" || tb.Rows[1][3] != "2024-03-02 13:45:09" {
		t.Fatalf("column with times must use one datetime layout: %q %q", tb.Rows[0][3], tb.Rows[1][3])
	}
	if tb.Rows[2][4] != "" || tb.Rows[0][4] != "abc" {
		t.Fatal("null/bytes handling")
	}
	if tb.Types[0] != "NUMBER" || tb.Types[2] != "DATE" {
		t.Fatalf("types: %v", tb.Types)
	}
}

func TestLoadSQLLimitAndGuards(t *testing.T) {
	db, _ := sql.Open("fake", "")
	tb, err := LoadSQL(db, "select * from t", 2)
	if err != nil || len(tb.Rows) != 2 {
		t.Fatalf("limit not applied: %v %d", err, len(tb.Rows))
	}
	for _, bad := range []string{"DELETE FROM t", "select * from t; drop table t", "update t set a=1",
		"select * from t for update", "begin null; end;"} {
		if _, err := LoadSQL(db, bad, 10); err == nil {
			t.Fatalf("should reject %q", bad)
		}
	}
	// column names containing a keyword as a prefix must be allowed
	if _, err := LoadSQL(db, "select create_date, updated_at from t", 10); err != nil {
		t.Fatal(err)
	}
}

func TestConnString(t *testing.T) {
	d, c, err := ConnString(Oracle, "db.example.com", "ORCLPDB1", "scott", "p@ss:w/rd", true)
	if err != nil || d != "oracle" {
		t.Fatal(err, d)
	}
	u, err := url.Parse(c)
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	if u.Host != "db.example.com:1521" || u.Path != "/ORCLPDB1" || u.User.Username() != "scott" || pw != "p@ss:w/rd" {
		t.Fatalf("bad oracle url %s", c)
	}
	if u.Query().Get("SSL") != "true" {
		t.Fatal("tls flag missing")
	}
	_, c, _ = ConnString(Oracle, "h:1600", "svc", "u", "p", false)
	if u, _ := url.Parse(c); u.Host != "h:1600" || u.RawQuery != "" {
		t.Fatalf("explicit port / no tls: %s", c)
	}
	d, c, _ = ConnString(SQLServer, "x.database.windows.net", "db", "u", "p", true)
	if u, _ := url.Parse(c); d != "sqlserver" || u.Host != "x.database.windows.net:1433" || u.Query().Get("encrypt") != "true" {
		t.Fatalf("sqlserver url %s", c)
	}
	if _, _, err := ConnString(Oracle, "", "s", "u", "p", false); err == nil {
		t.Fatal("empty host must fail")
	}
}
