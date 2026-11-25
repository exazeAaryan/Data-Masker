package main

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"maskvault/internal/mask"
	"maskvault/internal/table"
)

func (a *App) connectDBDialog() {
	server := widget.NewEntry()
	server.SetPlaceHolder("myserver.database.windows.net")
	database := widget.NewEntry()
	user := widget.NewEntry()
	pass := widget.NewPasswordEntry()
	query := widget.NewMultiLineEntry()
	query.SetText("SELECT TOP 1000 * FROM dbo.YourTable")
	query.SetMinRowsVisible(4)
	limit := widget.NewEntry()
	limit.SetText("50000")

	items := []*widget.FormItem{
		widget.NewFormItem("Server", server),
		widget.NewFormItem("Database", database),
		widget.NewFormItem("User", user),
		widget.NewFormItem("Password", pass),
		widget.NewFormItem("Query (SELECT only)", query),
		widget.NewFormItem("Max rows", limit),
	}
	f := dialog.NewForm("Connect to Azure SQL / SQL Server", "Load", "Cancel", items, func(ok bool) {
		if !ok {
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(limit.Text))
		if err != nil || n <= 0 {
			a.fail(errors.New("Max rows must be a positive number"))
			return
		}
		if strings.TrimSpace(server.Text) == "" || strings.TrimSpace(database.Text) == "" || strings.TrimSpace(user.Text) == "" {
			a.fail(errors.New("server, database and user are required"))
			return
		}
		host := strings.TrimSpace(server.Text)
		if !strings.Contains(host, ":") {
			host += ":1433"
		}
		u := &url.URL{
			Scheme:   "sqlserver",
			User:     url.UserPassword(strings.TrimSpace(user.Text), pass.Text),
			Host:     host,
			RawQuery: url.Values{"database": {strings.TrimSpace(database.Text)}, "encrypt": {"true"}}.Encode(),
		}
		q := query.Text

		progress := dialog.NewCustomWithoutButtons("Loading…", widget.NewProgressBarInfinite(), a.win)
		progress.Show()
		go func() {
			db, err := table.OpenSQL("sqlserver", u.String())
			var t *table.Table
			if err == nil {
				t, err = table.LoadSQL(db, q, n)
				db.Close() // credentials are not kept
			}
			fyne.Do(func() {
				progress.Hide()
				if err != nil {
					a.fail(err)
					return
				}
				a.loadTable(t, n)
			})
		}()
	}, a.win)
	f.Resize(fyne.NewSize(580, 480))
	f.Show()
}

// loadTable puts a table (not from a file) into the grid.
func (a *App) loadTable(t *table.Table, limit int) {
	a.tbl = t
	a.masked = map[string]mask.Spec{}
	a.profile = nil
	a.refreshColumns()
	msg := fmt.Sprintf("Loaded %d rows × %d columns from the database.", len(t.Rows), len(t.Headers))
	if len(t.Rows) >= limit {
		msg += fmt.Sprintf(" (stopped at the %d-row limit)", limit)
	}
	a.setStatus(msg)
}

// suggest picks a masking mode for column i: from the database column type when
// there is one, otherwise from the cell contents.
func (a *App) suggest(i int) mask.Spec {
	cells := a.tbl.Column(i)
	if i < len(a.tbl.Types) && a.tbl.Types[i] != "" {
		return suggestFromDBType(a.tbl.Types[i], cells)
	}
	return mask.Suggest(cells)
}

func suggestFromDBType(typ string, cells []string) mask.Spec {
	switch typ {
	case "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY", "FLOAT", "REAL":
		return mask.Spec{Mode: mask.Number}
	case "DATE":
		return mask.Spec{Mode: mask.DateKeep, Layout: "2006-01-02"}
	case "DATETIME", "DATETIME2", "SMALLDATETIME", "DATETIMEOFFSET":
		return mask.Spec{Mode: mask.DateKeep, Layout: "2006-01-02 15:04:05"}
	case "VARCHAR", "NVARCHAR", "CHAR", "NCHAR", "TEXT", "NTEXT":
		return mask.Spec{Mode: mask.Text} // e.g. account numbers stored as text keep leading zeros
	}
	return mask.Suggest(cells) // INT/BIGINT etc: could be an ID or an amount, so look at the data
}
