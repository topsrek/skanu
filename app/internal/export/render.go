package export

import (
	"bytes"
	"encoding/csv"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// parseNumber liest einen maschinenlesbaren Zahlwert ("148.80", "-3", "1200").
func parseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' && r != '-' && r != '+' {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// parseDay liest "2026-12-11" oder einen Zeitstempel, der so beginnt.
func parseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) > 10 && (s[10] == 'T' || s[10] == ' ') {
		s = s[:10]
	}
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil
}

// germanCell formatiert einen Wert für die CSV-Datei. Nicht lesbare Werte
// bleiben, wie sie sind.
func germanCell(val, format string) string {
	switch format {
	case "betrag":
		if f, ok := parseNumber(val); ok {
			return strings.Replace(strconv.FormatFloat(f, 'f', 2, 64), ".", ",", 1)
		}
	case "zahl":
		if _, ok := parseNumber(val); ok {
			return strings.Replace(strings.TrimSpace(val), ".", ",", 1)
		}
	case "datum":
		if t, ok := parseDay(val); ok {
			return t.Format("02.01.2006")
		}
	}
	return val
}

func isGermanNumber(s string) bool {
	_, ok := parseNumber(strings.Replace(s, ",", ".", 1))
	return ok
}

// defuse entschärft Zellen, die eine Tabellenkalkulation als Formel lesen würde.
func defuse(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		if !isGermanNumber(s) {
			return "'" + s
		}
	}
	return s
}

func renderCSV(cols []Column, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	w.UseCRLF = true
	rec := make([]string, len(cols))
	for i, c := range cols {
		rec[i] = defuse(c.Header)
	}
	if err := w.Write(rec); err != nil {
		return nil, err
	}
	for _, row := range rows {
		for i, c := range cols {
			rec[i] = defuse(germanCell(row[i], c.Format))
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func sheetName(label string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return ' '
		}
		return r
	}, label)
	name = strings.Trim(strings.TrimSpace(name), "'")
	if r := []rune(name); len(r) > 31 {
		name = string(r[:31])
	}
	if name == "" {
		return "Export"
	}
	return name
}

func renderXLSX(label string, cols []Column, rows [][]string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := sheetName(label)
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}

	moneyFmt, dateFmt := "#,##0.00", "dd.mm.yyyy"
	bold, err := f.NewStyle(&excelize.Style{
		Font:   &excelize.Font{Bold: true},
		Border: []excelize.Border{{Type: "bottom", Color: "000000", Style: 1}},
	})
	if err != nil {
		return nil, err
	}
	money, err := f.NewStyle(&excelize.Style{CustomNumFmt: &moneyFmt})
	if err != nil {
		return nil, err
	}
	date, err := f.NewStyle(&excelize.Style{CustomNumFmt: &dateFmt, Alignment: &excelize.Alignment{Horizontal: "left"}})
	if err != nil {
		return nil, err
	}
	sum, err := f.NewStyle(&excelize.Style{
		Font:         &excelize.Font{Bold: true},
		CustomNumFmt: &moneyFmt,
		Border:       []excelize.Border{{Type: "top", Color: "000000", Style: 1}},
	})
	if err != nil {
		return nil, err
	}

	widths := make([]int, len(cols))
	note := func(i int, s string) {
		if n := utf8.RuneCountInString(s); n > widths[i] {
			widths[i] = n
		}
	}
	cell := func(col, row int) string {
		name, _ := excelize.CoordinatesToCellName(col+1, row)
		return name
	}

	for i, c := range cols {
		if err := f.SetCellStr(sheet, cell(i, 1), c.Header); err != nil {
			return nil, err
		}
		note(i, c.Header)
	}
	_ = f.SetCellStyle(sheet, cell(0, 1), cell(len(cols)-1, 1), bold)

	for r, row := range rows {
		line := r + 2
		for i, c := range cols {
			val, ref := row[i], cell(i, line)
			if val == "" {
				continue
			}
			var err error
			switch c.Format {
			case "betrag", "zahl":
				if n, ok := parseNumber(val); ok {
					err = f.SetCellFloat(sheet, ref, n, -1, 64)
					if c.Format == "betrag" {
						_ = f.SetCellStyle(sheet, ref, ref, money)
						note(i, strconv.FormatFloat(n, 'f', 2, 64)+"  ")
					} else {
						note(i, val)
					}
					break
				}
				err = f.SetCellStr(sheet, ref, val)
				note(i, val)
			case "datum":
				if t, ok := parseDay(val); ok {
					err = f.SetCellValue(sheet, ref, t)
					_ = f.SetCellStyle(sheet, ref, ref, date)
					note(i, "00.00.0000")
					break
				}
				err = f.SetCellStr(sheet, ref, val)
				note(i, val)
			default:
				err = f.SetCellStr(sheet, ref, val)
				note(i, val)
			}
			if err != nil {
				return nil, err
			}
		}
	}

	// Summenzeile für Betragsspalten.
	if len(rows) > 0 {
		line := len(rows) + 2
		first := -1
		for i, c := range cols {
			if c.Format != "betrag" {
				continue
			}
			if first < 0 {
				first = i
			}
			ref := cell(i, line)
			if err := f.SetCellFormula(sheet, ref, "SUM("+cell(i, 2)+":"+cell(i, line-1)+")"); err != nil {
				return nil, err
			}
			note(i, "0.000.000,00")
		}
		if first >= 0 {
			if first > 0 {
				_ = f.SetCellStr(sheet, cell(first-1, line), "Summe")
				note(first-1, "Summe")
			}
			_ = f.SetCellStyle(sheet, cell(0, line), cell(len(cols)-1, line), sum)
		}
	}

	for i, n := range widths {
		w := float64(n) + 2.5
		w = math.Max(8, math.Min(w, 60))
		name, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, name, name, w)
	}
	if err := f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
		Selection: []excelize.Selection{{SQRef: "A2", ActiveCell: "A2", Pane: "bottomLeft"}},
	}); err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		_ = f.AutoFilter(sheet, "A1:"+cell(len(cols)-1, len(rows)+1), nil)
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
