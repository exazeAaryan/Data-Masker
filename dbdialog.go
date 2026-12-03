package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"maskvault/internal/mask"
	"maskvault/internal/table"
)

// connectDBDialog asks for connection details and a SELECT query, loads the rows
// into the grid, then closes the connection immediately. Credentials are never
// stored, logged or written to the profile.
func (a *App) connectDBDialog() {
	const nameSQL, nameOra = "Azure SQL / SQL Server", "Oracle"
	kind := widget.NewSelect([]string{nameSQL, nameOra}, nil)
	server := widget.NewEntry()
	database := widget.NewEntry()
	user := widget.NewEntry()
	pass := widget.NewPasswordEntry()
	tls := widget.NewCheck("Use TLS", nil)
	query := widget.NewMultiLineEntry()
	query.SetMinRowsVisible(4)
	limit := widget.NewEntry()
	limit.SetText("50000")

	dbLabel := widget.NewLabel("Database")
	kind.OnChanged = func(k string) {
		if k == nameOra {
			server.SetPlaceHolder("dbhost.example.com[:1521]")
			database.SetPlaceHolder("service name, e.g. ORCLPDB1")
			dbLabel.SetText("Service name")
			tls.SetChecked(false)
			tls.Enable()
			query.SetText("SELECT * FROM SCHEMA.YOUR_TABLE FETCH FIRST 1000 ROWS ONLY")
		} else {
			server.SetPlaceHolder("myserver.database.windows.net")
			database.SetPlaceHolder("")
			dbLabel.SetText("Database")
			tls.SetChecked(true) // always encrypted for SQL Server
			tls.Disable()
			query.SetText("SELECT TOP 1000 * FROM dbo.YourTable")
		}
	}
	kind.SetSelected(nameSQL)

	items := []*widget.FormItem{
		widget.NewFormItem("Database type", kind),
		widget.NewFormItem("Server", server),
		widget.NewFormItem("", container.NewHBox(dbLabel, database)),
		widget.NewFormItem("User", user),
		widget.NewFormItem("Password", pass),
		widget.NewFormItem("", tls),
		widget.NewFormItem("Query (SELECT only)", query),
		widget.NewFormItem("Max rows", limit),
	}
	f := dialog.NewForm("Connect to a database", "Load", "Cancel", items, func(ok bool) {
		if !ok {
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(limit.Text))
		if err != nil || n <= 0 {
			a.fail(errors.New("Max rows must be a positive number"))
			return
		}
		k := table.SQLServer
		if kind.Selected == nameOra {
			k = table.Oracle
		}
		drv, conn, err := table.ConnString(k, server.Text, database.Text, user.Text, pass.Text, tls.Checked)
		if err != nil {
			a.fail(err)
			return
		}
		q := query.Text

		progress := dialog.NewCustomWithoutButtons("Loading…", widget.NewProgressBarInfinite(), a.win)
		progress.Show()
		go func() {
			db, err := table.OpenSQL(drv, conn)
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
	f.Resize(fyne.NewSize(620, 560))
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

// suggest picks a masking mode for column i, using the database column type
// when there is one, otherwise the cell contents.
func (a *App) suggest(i int) mask.Spec {
	cells := a.tbl.Column(i)
	if i < len(a.tbl.Types) && a.tbl.Types[i] != "" {
		return suggestFromDBType(a.tbl.Types[i], cells)
	}
	return mask.Suggest(cells)
}

func suggestFromDBType(typ string, cells []string) mask.Spec {
	switch {
	case typ == "DECIMAL" || typ == "NUMERIC" || typ == "MONEY" || typ == "SMALLMONEY" ||
		typ == "FLOAT" || typ == "REAL" || strings.HasPrefix(typ, "BINARY_"): // BINARY_FLOAT/DOUBLE (Oracle)
		return mask.Spec{Mode: mask.Number}
	case typ == "DATE" || typ == "SMALLDATETIME" || strings.HasPrefix(typ, "DATETIME") || strings.HasPrefix(typ, "TIMESTAMP"):
		// The loader picks one layout per column from the data, so detect it the same way.
		if s := mask.Suggest(cells); s.Mode == mask.DateKeep {
			return s
		}
		return mask.Spec{Mode: mask.DateKeep, Layout: "2006-01-02 15:04:05"}
	case strings.Contains(typ, "CHAR") || strings.Contains(typ, "TEXT") || strings.Contains(typ, "CLOB"):
		return mask.Spec{Mode: mask.Text} // VARCHAR2/NVARCHAR2/CHAR...: keeps leading zeros in IDs
	}
	return mask.Suggest(cells) // INT/BIGINT/Oracle NUMBER: could be an ID or an amount, so look at the data
}
