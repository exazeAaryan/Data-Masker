package main

import (
	"fmt"
	"strings"

	"maskvault/internal/mask"
	"maskvault/internal/table"
)

// buildAIPack returns schema + a small sample of the CURRENT (masked) table +
// a ready-to-paste prompt. The AI writes the dashboard from this; it is then
// deployed against the real data inside your own Azure tenant.
func buildAIPack(t *table.Table, masked map[string]mask.Spec, n int) string {
	if n > len(t.Rows) {
		n = len(t.Rows)
	}
	var b strings.Builder
	b.WriteString("=== SCHEMA ===\n")
	for i, h := range t.Headers {
		kind := "unmasked (original values)"
		if s, ok := masked[h]; ok {
			kind = "masked: " + describe(s)
		}
		fmt.Fprintf(&b, "- %s | inferred type: %s | %s\n", h, inferType(t.Column(i)), kind)
	}
	fmt.Fprintf(&b, "\nTotal rows in the real dataset: %d\n\n=== SAMPLE (%d rows, masked values are NOT real) ===\n", len(t.Rows), n)
	b.WriteString(strings.Join(t.Headers, ",") + "\n")
	for _, row := range t.Rows[:n] {
		b.WriteString(strings.Join(row, ",") + "\n")
	}
	b.WriteString(`
=== PROMPT ===
You are building a financial dashboard. The schema and sample rows above are
masked stand-ins: do not draw conclusions from the sample's values, and do not
try to reverse the masking. The dashboard will be deployed on Azure and will
read the REAL data from my own Azure data source, so:

1. Do not hard-code any data values from the sample.
2. Read the data through a configurable connection (Azure SQL / Blob CSV /
   Fabric); put connection details in environment variables or app settings.
3. Use only the columns listed in the schema; the column names are real.
4. Compute all KPIs (totals, averages, shares, growth rates, monthly and
   yearly groupings) from the data at runtime. Handle nulls and empty cells.
5. Suggested output: <fill in: Power BI measures / Streamlit app / HTML+JS
   app / SQL views>, with the charts and filters I describe below.

Dashboard requirements:
<describe the KPIs, charts and filters you want>
`)
	return b.String()
}

func describe(s mask.Spec) string {
	switch s.Mode {
	case mask.Text:
		return "format-preserving (same character classes and punctuation; equal values stay equal)"
	case mask.Number:
		return "scaled by a secret constant (ratios, shares, growth rates and ordering are preserved; absolute amounts are not real)"
	case mask.DateKeep:
		return "year and month are real, the day is shuffled within the month (" + s.Layout + ")"
	case mask.Date:
		return "shifted by a secret number of days (intervals are real, calendar positions are not) (" + s.Layout + ")"
	}
	return string(s.Mode)
}

func inferType(cells []string) string {
	switch sp := mask.Suggest(cells); sp.Mode {
	case mask.DateKeep:
		return "date (" + sp.Layout + ")"
	case mask.Number:
		return "number"
	}
	return "text"
}
