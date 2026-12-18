package export

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"skanu/app/internal/core"
)

type moneySum struct {
	brutto, netto, ust int64
	n                  int
}

type namedSum struct {
	name string
	sum  moneySum
}

type reportWarning struct {
	docID, titel, severity, title, detail string
}

func buildReport(docs []core.KBDocument, label, from, to string, now time.Time) string {
	byCur := map[string]*moneySum{}
	byType := map[string]map[string]*moneySum{}
	byCat := map[string]map[string]*moneySum{}
	byDept := map[string]map[string]*moneySum{}
	byStaff := map[string]map[string]*moneySum{}
	bySupplier := map[string]map[string]*moneySum{}
	var warnings []reportWarning

	add := func(bucket map[string]*moneySum, key string, brutto, netto, ust int64, hasNet, hasUst bool) {
		if key == "" {
			key = "(ohne Angabe)"
		}
		g := bucket[key]
		if g == nil {
			g = &moneySum{}
			bucket[key] = g
		}
		g.n++
		g.brutto += brutto
		if hasNet {
			g.netto += netto
		}
		if hasUst {
			g.ust += ust
		}
	}
	ensure := func(m map[string]map[string]*moneySum, cur string) map[string]*moneySum {
		if m[cur] == nil {
			m[cur] = map[string]*moneySum{}
		}
		return m[cur]
	}

	for _, d := range docs {
		cur := strings.ToUpper(strings.TrimSpace(firstDocField(d, "waehrung")))
		if cur == "" {
			cur = "(ohne Währung)"
		}
		brutto, hasB := amountCents(firstDocField(d, "brutto", "betrag"))
		if !hasB {
			brutto = 0
		}
		netto, hasN := amountCents(firstDocField(d, "netto"))
		ust, hasU := amountCents(firstDocField(d, "ust"))
		add(byCur, cur, brutto, netto, ust, hasN, hasU)
		add(ensure(byType, cur), docTypeLabel(d), brutto, netto, ust, hasN, hasU)
		add(ensure(byCat, cur), orEmpty(firstDocField(d, "kategorie"), "(ohne Kategorie)"), brutto, netto, ust, hasN, hasU)
		add(ensure(byDept, cur), orEmpty(detailString(d, "_abteilung"), "(ohne Abteilung)"), brutto, netto, ust, hasN, hasU)
		add(ensure(byStaff, cur), orEmpty(detailString(d, "_mitarbeiter"), "(ohne Mitarbeiter)"), brutto, netto, ust, hasN, hasU)
		add(ensure(bySupplier, cur), orEmpty(firstDocField(d, "lieferant", "haendler", "aussteller", "absender"), d.Title), brutto, netto, ust, hasN, hasU)
		for _, w := range reportWarnings(d) {
			w.docID = d.ID
			if w.titel == "" {
				w.titel = d.Title
			}
			warnings = append(warnings, w)
		}
	}
	sort.Slice(warnings, func(i, j int) bool {
		if warnings[i].docID != warnings[j].docID {
			return warnings[i].docID < warnings[j].docID
		}
		return warnings[i].title < warnings[j].title
	})

	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"de\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<title>Ausgaben- und Prüfbericht</title>\n<style>\n")
	b.WriteString(reportCSS)
	b.WriteString("</style>\n</head>\n<body>\n<header>\n")
	b.WriteString("<div class=\"marke\">skanu</div>\n<h1>Ausgaben- und Prüfbericht</h1>\n")
	b.WriteString("<p class=\"meta\">")
	b.WriteString(html.EscapeString(label))
	b.WriteString(" · ")
	b.WriteString(strconv.Itoa(len(docs)))
	b.WriteString(" Belege · ")
	b.WriteString(html.EscapeString(germanStamp(now)))
	if from != "" || to != "" {
		b.WriteString(" · Zeitraum ")
		if from != "" {
			b.WriteString(html.EscapeString(germanISO(from)))
		}
		b.WriteString("–")
		if to != "" {
			b.WriteString(html.EscapeString(germanISO(to)))
		}
	}
	b.WriteString("</p>\n<button class=\"no-print\" type=\"button\" onclick=\"window.print()\">Drucken</button>\n</header>\n<main>\n")

	b.WriteString("<h2>Summen je Währung</h2>\n")
	writeMoneyTable(&b, rankSums(byCur), true)
	writeGrouped(&b, "Nach Dokumenttyp", byType)
	writeGrouped(&b, "Nach Kategorie", byCat)
	writeGrouped(&b, "Nach Abteilung", byDept)
	writeGrouped(&b, "Nach Mitarbeiter", byStaff)
	writeGroupedTop(&b, "Top-10-Lieferanten", bySupplier, 10)

	b.WriteString("<h2>Prüfhinweise</h2>\n")
	if len(warnings) == 0 {
		b.WriteString("<p>Keine Prüfhinweise.</p>\n")
	} else {
		for _, w := range warnings {
			cls := "hinweis"
			if strings.EqualFold(w.severity, "kritisch") {
				cls = "hinweis kritisch"
			}
			b.WriteString("<div class=\"")
			b.WriteString(cls)
			b.WriteString("\"><strong>")
			b.WriteString(html.EscapeString(orEmpty(w.title, "Hinweis")))
			b.WriteString("</strong>")
			if w.detail != "" {
				b.WriteString(" — ")
				b.WriteString(html.EscapeString(w.detail))
			}
			b.WriteString("<div class=\"quelle\">")
			b.WriteString(html.EscapeString(orEmpty(w.titel, w.docID)))
			if w.docID != "" {
				b.WriteString(" · ")
				b.WriteString(html.EscapeString(w.docID))
			}
			b.WriteString("</div></div>\n")
		}
	}
	b.WriteString("</main>\n</body>\n</html>\n")
	return b.String()
}

func writeGrouped(b *strings.Builder, heading string, groups map[string]map[string]*moneySum) {
	b.WriteString("<h2>")
	b.WriteString(html.EscapeString(heading))
	b.WriteString("</h2>\n")
	if len(groups) == 0 {
		b.WriteString("<p>Keine Beträge.</p>\n")
		return
	}
	curs := mapKeys(groups)
	for _, cur := range curs {
		b.WriteString("<h3>")
		b.WriteString(html.EscapeString(cur))
		b.WriteString("</h3>\n")
		writeMoneyTable(b, rankSums(groups[cur]), false)
	}
}

func writeGroupedTop(b *strings.Builder, heading string, groups map[string]map[string]*moneySum, limit int) {
	b.WriteString("<h2>")
	b.WriteString(html.EscapeString(heading))
	b.WriteString("</h2>\n")
	curs := mapKeys(groups)
	if len(curs) == 0 {
		b.WriteString("<p>Keine Lieferanten.</p>\n")
		return
	}
	for _, cur := range curs {
		rows := rankSums(groups[cur])
		if len(rows) > limit {
			rows = rows[:limit]
		}
		b.WriteString("<h3>")
		b.WriteString(html.EscapeString(cur))
		b.WriteString("</h3>\n")
		writeMoneyTable(b, rows, false)
	}
}

func writeMoneyTable(b *strings.Builder, rows []namedSum, withCount bool) {
	b.WriteString("<table><thead><tr><th>Name</th>")
	if withCount {
		b.WriteString("<th class=\"zahl\">Belege</th>")
	}
	b.WriteString("<th class=\"zahl\">Netto</th><th class=\"zahl\">USt</th><th class=\"zahl\">Brutto</th></tr></thead><tbody>\n")
	if len(rows) == 0 {
		b.WriteString("<tr><td colspan=\"5\">Keine Beträge.</td></tr>\n")
	}
	for _, row := range rows {
		b.WriteString("<tr><td>")
		b.WriteString(html.EscapeString(row.name))
		b.WriteString("</td>")
		if withCount {
			b.WriteString("<td class=\"zahl\">")
			b.WriteString(strconv.Itoa(row.sum.n))
			b.WriteString("</td>")
		}
		b.WriteString("<td class=\"zahl\">")
		b.WriteString(formatCents(row.sum.netto))
		b.WriteString("</td><td class=\"zahl\">")
		b.WriteString(formatCents(row.sum.ust))
		b.WriteString("</td><td class=\"zahl\">")
		b.WriteString(formatCents(row.sum.brutto))
		b.WriteString("</td></tr>\n")
	}
	b.WriteString("</tbody></table>\n")
}

func rankSums(m map[string]*moneySum) []namedSum {
	out := make([]namedSum, 0, len(m))
	for name, sum := range m {
		out = append(out, namedSum{name: name, sum: *sum})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].sum.brutto != out[j].sum.brutto {
			return out[i].sum.brutto > out[j].sum.brutto
		}
		return out[i].name < out[j].name
	})
	return out
}

func mapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func amountCents(s string) (int64, bool) {
	f, ok := parseNumber(s)
	if !ok {
		return 0, false
	}
	return int64(math.Round(f * 100)), true
}

func formatCents(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	whole := strconv.FormatInt(c/100, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteByte(whole[i])
	}
	fmt.Fprintf(&b, ",%02d", c%100)
	return b.String()
}

func germanStamp(t time.Time) string {
	return t.Format("02.01.2006")
}

func germanISO(s string) string {
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[8:10] + "." + s[5:7] + "." + s[0:4]
	}
	return s
}

func firstDocField(d core.KBDocument, keys ...string) string {
	if d.Fields == nil {
		if len(keys) == 1 && keys[0] == "titel" {
			return d.Title
		}
		return ""
	}
	for _, k := range keys {
		if v := strings.TrimSpace(d.Fields.Data[k]); v != "" {
			return v
		}
	}
	return ""
}

func docTypeLabel(d core.KBDocument) string {
	if d.Type == nil || strings.TrimSpace(*d.Type) == "" {
		return "(ohne Typ)"
	}
	return *d.Type
}

func orEmpty(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	return s
}

func detailString(d core.KBDocument, key string) string {
	if d.Fields == nil || len(d.Fields.Details) == 0 {
		return ""
	}
	var det map[string]any
	if err := json.Unmarshal(d.Fields.Details, &det); err != nil || det == nil {
		return ""
	}
	switch v := det[key].(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return ""
	}
}

func reportWarnings(d core.KBDocument) []reportWarning {
	if d.Fields == nil || len(d.Fields.Details) == 0 {
		return nil
	}
	var det map[string]any
	if json.Unmarshal(d.Fields.Details, &det) != nil || det == nil {
		return nil
	}
	raw, ok := det["_warnungen"]
	if !ok || raw == nil {
		return nil
	}
	var out []reportWarning
	switch list := raw.(type) {
	case []any:
		for _, item := range list {
			switch v := item.(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					out = append(out, reportWarning{titel: d.Title, title: strings.TrimSpace(v)})
				}
			case map[string]any:
				w := reportWarning{titel: d.Title, severity: textOf(v["severity"]), title: textOf(v["title"]), detail: textOf(v["detail"])}
				if w.title == "" {
					w.title = textOf(v["text"])
				}
				if w.title == "" && w.detail == "" {
					continue
				}
				out = append(out, w)
			}
		}
	}
	return out
}

func textOf(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

const reportCSS = `
:root { color-scheme: light; --papier:#faf8f3; --karte:#ffffff; --text:#1a1915; --muted:#5e5a52; --linie:#ddd9d0; --zinnober:#e8421c; --aktion:#bf300a; --warn:#fcefd6; --kritisch:#fde8eb; }
* { box-sizing: border-box; }
body { margin:0; background:var(--papier); color:var(--text); font:16px/1.45 "Segoe UI", "Helvetica Neue", sans-serif; }
header { padding:32px 40px 20px; border-bottom:4px solid var(--zinnober); background:var(--karte); }
.marke { color:var(--aktion); letter-spacing:.12em; font-size:12px; text-transform:uppercase; font-weight:700; }
h1 { margin:6px 0 8px; font-size:28px; font-weight:650; }
.meta { margin:0 0 16px; color:var(--muted); }
button { background:var(--aktion); color:#fff; border:0; border-radius:999px; padding:8px 18px; font:inherit; cursor:pointer; }
main { padding:8px 40px 64px; max-width:980px; }
h2 { font-size:18px; margin:28px 0 8px; }
h3 { font-size:14px; margin:14px 0 6px; color:var(--muted); font-weight:600; }
table { width:100%; border-collapse:collapse; background:var(--karte); margin:0 0 8px; }
th, td { text-align:left; padding:8px 10px; border-bottom:1px solid var(--linie); vertical-align:top; }
th { font-size:13px; color:var(--muted); font-weight:600; }
td.zahl, th.zahl { text-align:right; font-variant-numeric:tabular-nums; }
.hinweis { background:var(--warn); padding:10px 12px; border-left:4px solid #7a5604; margin:8px 0; }
.kritisch { background:var(--kritisch); border-left-color:#a71f43; }
.quelle { color:var(--muted); font-size:13px; margin-top:4px; }
@media print {
  .no-print { display:none !important; }
  body { background:#fff; }
  header, table { background:#fff; }
  header { border-bottom-color:#e8421c; }
}
`
