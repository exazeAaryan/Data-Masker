package table

import (
	"errors"
	"net/url"
	"strings"
)

// Supported database kinds (also the database/sql driver names).
const (
	SQLServer = "sqlserver"
	Oracle    = "oracle"
)

// ConnString builds a driver name and connection URL.
// For SQL Server `db` is the database; for Oracle it is the service name.
func ConnString(kind, host, db, user, pass string, tls bool) (driver, conn string, err error) {
	host, db, user = strings.TrimSpace(host), strings.TrimSpace(db), strings.TrimSpace(user)
	if host == "" || db == "" || user == "" {
		return "", "", errors.New("server, database/service name and user are required")
	}
	switch kind {
	case SQLServer:
		if !strings.Contains(host, ":") {
			host += ":1433"
		}
		u := &url.URL{
			Scheme:   "sqlserver",
			User:     url.UserPassword(user, pass),
			Host:     host,
			RawQuery: url.Values{"database": {db}, "encrypt": {"true"}}.Encode(),
		}
		return SQLServer, u.String(), nil
	case Oracle:
		if !strings.Contains(host, ":") {
			host += ":1521"
		}
		u := &url.URL{
			Scheme: "oracle",
			User:   url.UserPassword(user, pass),
			Host:   host,
			Path:   "/" + db,
		}
		if tls {
			u.RawQuery = url.Values{"SSL": {"true"}, "SSL VERIFY": {"true"}}.Encode()
		}
		return Oracle, u.String(), nil
	}
	return "", "", errors.New("unknown database type")
}
