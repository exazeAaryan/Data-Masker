// MaskVault – reversible, type-aware masking of CSV columns before sharing
// data with an AI. No vault file: everything is derived from your password
// using NIST FF1 format-preserving encryption, date shifting and numeric scaling.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"maskvault/internal/mask"
	"maskvault/internal/table"
)

const (
	modeText   = "Text / ID (keep shape)"
	modeDate   = "Date (shift)"
	modeNumber = "Number (scale only)"
	modeDateKP = "Date (keep month)"
)

var modeNames = map[string]mask.Mode{
	modeText: mask.Text, modeDate: mask.Date, modeNumber: mask.Number, modeDateKP: mask.DateKeep,
}

func nameOf(m mask.Mode) string {
	for n, v := range modeNames {
		if v == m {
			return n
		}
	}
	return modeText
}

type colUI struct {
	mode   *widget.Select
	layout *widget.Select
	enc    *widget.Check
	dec    *widget.Check
}

type App struct {
	win fyne.Window

	tbl     *table.Table
	eng     *mask.Engine
	masked  map[string]mask.Spec // columns currently masked (restored from profile)
	profile *mask.Profile        // loaded profile, used to verify the password

	grid    *widget.Table
	colsBox *fyne.Container
	status  *widget.Label
	pwLabel *widget.Label
	cols    []*colUI
}

func main() {
	a := app.New()
	w := a.NewWindow("MaskVault")
	w.Resize(fyne.NewSize(1150, 680))
	ui := &App{win: w, masked: map[string]mask.Spec{}}
	w.SetContent(ui.build())
	w.ShowAndRun()
}

func (a *App) build() fyne.CanvasObject {
	a.status = widget.NewLabel("Open a CSV file to begin.")
	a.pwLabel = widget.NewLabel("Password: not set")
	a.colsBox = container.NewVBox()

	a.grid = widget.NewTable(
		func() (int, int) {
			if a.tbl == nil {
				return 0, 0
			}
			return len(a.tbl.Rows), len(a.tbl.Headers)
		},
		func() fyne.CanvasObject {
			l := widget.NewLabel("wide template cell text")
			l.Truncation = fyne.TextTruncateEllipsis
			return l
		},
		func(id widget.TableCellID, o fyne.CanvasObject) {
			o.(*widget.Label).SetText(a.tbl.Rows[id.Row][id.Col])
		},
	)
	a.grid.ShowHeaderRow = true
	a.grid.CreateHeader = func() fyne.CanvasObject {
		l := widget.NewLabel("header")
		l.TextStyle = fyne.TextStyle{Bold: true}
		return l
	}
	a.grid.UpdateHeader = func(id widget.TableCellID, o fyne.CanvasObject) {
		if id.Col >= 0 && a.tbl != nil && id.Col < len(a.tbl.Headers) {
			o.(*widget.Label).SetText(a.tbl.Headers[id.Col])
		}
	}

	apply := widget.NewButton("Apply", a.apply)
	apply.Importance = widget.HighImportance
	toolbar := container.NewHBox(
		widget.NewButton("Open CSV…", a.openCSV),
		widget.NewButton("Connect to Database...", a.connectDBDialog),
		widget.NewButton("Set password…", func() { a.passwordDialog(nil) }),
		widget.NewButton("Load profile…", a.loadProfileDialog),
		widget.NewSeparator(), apply,
		widget.NewButton("Save CSV…", a.exportCSV),
		widget.NewButton("Export AI pack…", a.exportAIPack),
	)

	left := container.NewBorder(
		widget.NewLabelWithStyle("Columns", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		nil, nil, nil, container.NewVScroll(a.colsBox))
	split := container.NewHSplit(left, a.grid)
	split.Offset = 0.34
	return container.NewBorder(container.NewVBox(toolbar, a.pwLabel), a.status, nil, nil, split)
}

// refreshColumns rebuilds the per-column controls. Decrypt is enabled only for
// columns known to be masked; Encrypt/mode are locked for those columns.
func (a *App) refreshColumns() {
	a.colsBox.Objects = nil
	a.cols = make([]*colUI, len(a.tbl.Headers))
	for i, h := range a.tbl.Headers {
		spec, isMasked := a.masked[h]
		if !isMasked {
			// spec = mask.Suggest(a.tbl.Column(i))
			spec = a.suggest(i)
		}
		c := &colUI{}
		c.mode = widget.NewSelect([]string{modeText, modeNumber, modeDateKP, modeDate}, nil)
		c.layout = widget.NewSelect(mask.DateLayouts, nil)
		c.mode.SetSelected(nameOf(spec.Mode))
		if spec.Layout != "" {
			c.layout.SetSelected(spec.Layout)
		} else {
			c.layout.SetSelected(mask.DateLayouts[0])
		}
		c.mode.OnChanged = func(s string) {
			if m := modeNames[s]; m == mask.Date || m == mask.DateKeep {
				c.layout.Show()
			} else {
				c.layout.Hide()
			}
		}
		c.mode.OnChanged(c.mode.Selected)
		c.enc = widget.NewCheck("Encrypt", nil)
		c.dec = widget.NewCheck("Decrypt", nil)
		c.enc.OnChanged = func(on bool) {
			if on {
				c.dec.SetChecked(false)
			}
		}
		c.dec.OnChanged = func(on bool) {
			if on {
				c.enc.SetChecked(false)
			}
		}
		if isMasked {
			c.enc.Disable()
			c.mode.Disable()
			c.layout.Disable()
		} else {
			c.dec.Disable()
		}
		a.cols[i] = c

		title := h
		if isMasked {
			title += "  🔒"
		}
		name := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		name.Truncation = fyne.TextTruncateEllipsis
		a.colsBox.Add(container.NewVBox(name, c.mode, c.layout, container.NewHBox(c.enc, c.dec), widget.NewSeparator()))
	}
	a.colsBox.Refresh()
	for i := range a.tbl.Headers {
		a.grid.SetColumnWidth(i, 160)
	}
	a.grid.Refresh()
}

func (a *App) specFor(i int) mask.Spec {
	c := a.cols[i]
	s := mask.Spec{Mode: modeNames[c.mode.Selected]}
	if s.Mode == mask.Date || s.Mode == mask.DateKeep {
		s.Layout = c.layout.Selected
	}
	return s
}

// ---------- actions ----------

func (a *App) apply() {
	if a.tbl == nil {
		a.fail(errors.New("open a CSV file first"))
		return
	}
	picked := false
	for _, c := range a.cols {
		picked = picked || c.enc.Checked || c.dec.Checked
	}
	if !picked {
		a.setStatus("Nothing selected. Tick Encrypt or Decrypt on at least one column.")
		return
	}
	if a.eng == nil {
		a.passwordDialog(a.apply)
		return
	}

	// Compute everything first; only commit if every column succeeds.
	type result struct {
		col   int
		cells []string
		spec  mask.Spec
		enc   bool
	}
	var results []result
	for i, h := range a.tbl.Headers {
		c := a.cols[i]
		if !c.enc.Checked && !c.dec.Checked {
			continue
		}
		decrypt := c.dec.Checked
		spec := a.specFor(i)
		if decrypt {
			spec = a.masked[h]
		}
		out := make([]string, len(a.tbl.Rows))
		for r, row := range a.tbl.Rows {
			v, err := a.eng.Apply(spec, h, row[i], decrypt)
			if err != nil {
				a.fail(fmt.Errorf("column %q, row %d: %w\n\nNothing was changed. Pick a different mode for this column.", h, r+1, err))
				return
			}
			out[r] = v
		}
		results = append(results, result{i, out, spec, !decrypt})
	}
	nEnc, nDec := 0, 0
	for _, res := range results {
		h := a.tbl.Headers[res.col]
		for r := range a.tbl.Rows {
			a.tbl.Rows[r][res.col] = res.cells[r]
		}
		if res.enc {
			a.masked[h] = res.spec
			nEnc++
		} else {
			delete(a.masked, h)
			nDec++
		}
	}
	a.refreshColumns()
	a.setStatus(fmt.Sprintf("Encrypted %d column(s), decrypted %d column(s).", nEnc, nDec))
}

func (a *App) exportAIPack() {
	if a.tbl == nil {
		a.fail(errors.New("open a CSV file first"))
		return
	}
	var unmasked []string
	for _, h := range a.tbl.Headers {
		if _, ok := a.masked[h]; !ok {
			unmasked = append(unmasked, h)
		}
	}
	write := func() {
		d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
			if err != nil {
				a.fail(err)
				return
			}
			if w == nil {
				return
			}
			path := w.URI().Path()
			w.Close()
			if err := os.WriteFile(path, []byte(buildAIPack(a.tbl, a.masked, 20)), 0o644); err != nil {
				a.fail(err)
				return
			}
			a.setStatus("AI pack saved: " + path)
		}, a.win)
		d.SetFileName("ai_pack.txt")
		d.Show()
	}
	if len(unmasked) > 0 {
		dialog.ShowConfirm("Unmasked columns",
			"These columns are NOT masked and their first rows will be included in the pack:\n\n"+
				strings.Join(unmasked, ", ")+"\n\nContinue?",
			func(ok bool) {
				if ok {
					write()
				}
			}, a.win)
		return
	}
	write()
}

func (a *App) openCSV() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			a.fail(err)
			return
		}
		if r == nil {
			return
		}
		path := r.URI().Path()
		r.Close()
		t, err := table.LoadCSV(path)
		if err != nil {
			a.fail(err)
			return
		}
		a.tbl = t
		a.masked = map[string]mask.Spec{}
		if p, err := mask.LoadProfile(path + ".mvprofile"); err == nil { // auto-load sidecar
			a.useProfile(p)
		}
		a.refreshColumns()
		a.setStatus(fmt.Sprintf("Loaded %d rows × %d columns.", len(t.Rows), len(t.Headers)))
	}, a.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".csv"}))
	d.Show()
}

func (a *App) exportCSV() {
	if a.tbl == nil {
		a.fail(errors.New("nothing to save"))
		return
	}
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			a.fail(err)
			return
		}
		if w == nil {
			return
		}
		path := w.URI().Path()
		w.Close()
		if err := a.tbl.SaveCSV(path); err != nil {
			a.fail(err)
			return
		}
		msg := "Saved " + path
		if a.eng != nil && len(a.masked) > 0 {
			p := &mask.Profile{Check: a.eng.Check(), Columns: a.masked}
			if err := p.Save(path + ".mvprofile"); err != nil {
				a.fail(err)
				return
			}
			msg += "  (+ .mvprofile: which columns are masked; contains no data or secrets)"
		}
		a.setStatus(msg)
	}, a.win)
	d.SetFileName("masked.csv")
	d.Show()
}

// ---------- profile & password ----------

// useProfile marks the profile's columns (that exist in this file) as masked.
func (a *App) useProfile(p *mask.Profile) {
	a.profile = p
	a.masked = map[string]mask.Spec{}
	if a.tbl != nil {
		for _, h := range a.tbl.Headers {
			if s, ok := p.Columns[h]; ok {
				a.masked[h] = s
			}
		}
	}
	a.verifyPassword()
}

// verifyPassword rejects a password that doesn't match the loaded profile.
func (a *App) verifyPassword() {
	if a.eng != nil && a.profile != nil && a.profile.Check != "" && a.profile.Check != a.eng.Check() {
		a.eng = nil
		a.pwLabel.SetText("Password: not set")
		a.fail(errors.New("this password does not match the one used to mask these columns"))
	}
}

func (a *App) loadProfileDialog() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			a.fail(err)
			return
		}
		if r == nil {
			return
		}
		path := r.URI().Path()
		r.Close()
		p, err := mask.LoadProfile(path)
		if err != nil {
			a.fail(err)
			return
		}
		a.useProfile(p)
		if a.tbl != nil {
			a.refreshColumns()
		}
		a.setStatus(fmt.Sprintf("Profile loaded: %d masked column(s) recognised.", len(a.masked)))
	}, a.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".mvprofile"}))
	d.Show()
}

func (a *App) passwordDialog(then func()) {
	pw := widget.NewPasswordEntry()
	items := []*widget.FormItem{widget.NewFormItem("Password", pw)}
	var pw2 *widget.Entry
	if a.profile == nil { // new masking session: ask twice, a typo would make data unrecoverable
		pw2 = widget.NewPasswordEntry()
		items = append(items, widget.NewFormItem("Confirm", pw2))
	}
	f := dialog.NewForm("Masking password", "OK", "Cancel", items, func(ok bool) {
		if !ok {
			return
		}
		if len(pw.Text) < 10 {
			a.fail(errors.New("use at least 10 characters (a long passphrase is best:\nthere is no vault, so the password is the only protection)"))
			return
		}
		if pw2 != nil && pw2.Text != pw.Text {
			a.fail(errors.New("passwords do not match"))
			return
		}
		a.setStatus("Deriving key…")
		go func() { // 600k PBKDF2 rounds: keep the UI responsive
			e := mask.NewEngine(pw.Text)
			fyne.Do(func() {
				a.eng = e
				a.pwLabel.SetText("Password: set ✓")
				a.verifyPassword()
				if a.eng != nil {
					a.setStatus("Password accepted.")
					if then != nil {
						then()
					}
				}
			})
		}()
	}, a.win)
	f.Resize(fyne.NewSize(440, 220))
	f.Show()
}

func (a *App) setStatus(s string) { a.status.SetText(s) }
func (a *App) fail(err error)     { dialog.ShowError(err, a.win) }
