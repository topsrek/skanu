package blocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"skanu/app/internal/core"
	"skanu/app/internal/imaging"
)

func init() {
	impls["duplikat_pruefen"] = runDuplikatPruefen
	impls["betrag_pruefen"] = runBetragPruefen
	impls["seiten_pruefen"] = runSeitenPruefen
	impls["aenderung_pruefen"] = runAenderungPruefen
	impls["regel_weiche"] = runRegelWeiche
}

const (
	sevWarnung  = "warnung"
	sevKritisch = "kritisch"
)

// DACH tax rates in percent. A rate within ±0.6 points still counts.
var dachRates = []float64{0, 2.5, 2.6, 3.7, 3.8, 5, 7, 7.7, 8.1, 10, 13, 19, 20}

var (
	rePageSeite = regexp.MustCompile(`(?i)seite\s*(\d+)\s*(?:von|v\.?|/)\s*(\d+)`)
	rePagePage  = regexp.MustCompile(`(?i)page\s*(\d+)\s*(?:of|/)\s*(\d+)`)
	rePageBlatt = regexp.MustCompile(`(?i)blatt\s*(\d+)\s*(?:von|/)\s*(\d+)`)
	reContinue  = regexp.MustCompile(`(?i)fortsetzung\s+auf\s+seite|continued\s+on\s+(?:next\s+)?page|übertrag`)
	reUIDAT     = regexp.MustCompile(`(?i)^ATU\d{8}$`)
	reUIDDE     = regexp.MustCompile(`(?i)^DE\d{9}$`)
	reUIDCH     = regexp.MustCompile(`(?i)^CHE-?\d{3}\.?\d{3}\.?\d{3}(?:\s*(?:MWST|TVA|IVA))?$`)
	reUIDLoose  = regexp.MustCompile(`(?i)^[A-Z]{2}[A-Z0-9]{2,12}$`)
)

var euVATCountry = map[string]bool{
	"BE": true, "BG": true, "CY": true, "CZ": true, "DK": true, "EE": true,
	"EL": true, "ES": true, "FI": true, "FR": true, "HR": true, "HU": true,
	"IE": true, "IT": true, "LT": true, "LU": true, "LV": true, "MT": true,
	"NL": true, "PL": true, "PT": true, "RO": true, "SE": true, "SI": true,
	"SK": true, "XI": true,
}

// roundCommercial rounds to cents, half away from zero.
func roundCommercial(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	return math.Copysign(math.Floor(math.Abs(x)*100+0.5)/100, x)
}

func dedupeRunWarnings(in []Warning) []Warning {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []Warning
	for _, w := range in {
		key := w.NodeID + "\x00" + w.Code + "\x00" + w.RefDocID + "\x00" + w.Detail
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, w)
	}
	return out
}

func fileHash(ref string) string {
	return strings.TrimPrefix(strings.TrimSpace(ref), "blob:")
}

func stampWarnings(in RunInput, block string, ws []Warning) []Warning {
	for i := range ws {
		if ws[i].NodeID == "" {
			ws[i].NodeID = in.NodeID
		}
		if ws[i].Block == "" {
			ws[i].Block = block
		}
		if ws[i].Severity == "" {
			ws[i].Severity = sevWarnung
		}
	}
	return ws
}

func mergeUserFields(f Fields, a Answer) Fields {
	if a.DocType != "" {
		f.DocType = a.DocType
	}
	if f.Fields == nil {
		f.Fields = map[string]Field{}
	}
	for k, v := range a.Fields {
		v = strings.TrimSpace(v)
		old := f.Fields[k]
		if old.Value != "" && old.Value != v {
			f.Corrected = append(f.Corrected, k)
		}
		f.Fields[k] = Field{Value: v, Confidence: 1, Source: "user", Box: old.Box}
		if v != "" && f.NotPresent != nil {
			delete(f.NotPresent, k)
		}
	}
	sort.Strings(f.Corrected)
	return f
}

func fieldValue(f Fields, key string) string {
	return strings.TrimSpace(f.Fields[key].Value)
}

func parseMoney(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(normalize("betrag", s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func moneyCents(s string) (int64, bool) {
	v, ok := parseMoney(s)
	if !ok {
		return 0, false
	}
	return int64(math.Copysign(math.Floor(math.Abs(roundCommercial(v))*100+0.5), roundCommercial(v))), true
}

func sameCents(a, b string) bool {
	ca, oka := moneyCents(a)
	cb, okb := moneyCents(b)
	return oka && okb && ca == cb
}

func formatEuro(v float64) string {
	s := fmt.Sprintf("%.2f", roundCommercial(v))
	return strings.ReplaceAll(s, ".", ",") + " €"
}

func signedPct(v float64) string {
	return strings.ReplaceAll(fmt.Sprintf("%+.1f %%", v), ".", ",")
}

func normParty(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	space := true
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == 'ä' || r == 'ö' || r == 'ü' || r == 'ß' {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func partyOf(values func(string) string) string {
	for _, k := range []string{"lieferant", "haendler", "absender"} {
		if v := strings.TrimSpace(values(k)); v != "" {
			return v
		}
	}
	return ""
}

func keySet(params map[string]any) map[string]bool {
	raw := str(params, "schluessel", "rechnungsnummer,lieferant,brutto")
	out := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part != "" {
			out[part] = true
		}
	}
	return out
}

func reviewForm(ctx context.Context, e *Env, f Fields, note string) QuestionForm {
	form := QuestionForm{DocType: f.DocType, Note: note}
	if e != nil {
		form.Types = e.TypeOptions(ctx)
	}
	seen := map[string]bool{}
	if e != nil && f.DocType != "" {
		if sc, err := e.schema(ctx, f.DocType); err == nil {
			for _, sf := range sc.Fields {
				fld := f.Fields[sf.Key]
				form.Fields = append(form.Fields, QuestionField{
					Key: sf.Key, Label: sf.Label, Datatype: sf.Datatype, Required: sf.Required,
					Value: fld.Value, Confidence: fld.Confidence,
				})
				seen[sf.Key] = true
			}
		}
	}
	var rest []string
	for k, fld := range f.Fields {
		if !seen[k] && strings.TrimSpace(fld.Value) != "" {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		form.Fields = append(form.Fields, QuestionField{Key: k, Label: k, Datatype: "text", Value: f.Fields[k].Value, Confidence: f.Fields[k].Confidence})
	}
	return form
}

func finishCheck(ctx context.Context, e *Env, in RunInput, block string, f Fields, warns []Warning, blockNow bool, reason, ask, clean string) (RunOutput, error) {
	warns = stampWarnings(in, block, warns)
	action := ""
	if len(in.Answer) > 0 {
		action = parseAnswer(in.Answer).Action
	}
	if blockNow && action != "weiter" {
		text := ask
		if text == "" && len(warns) > 0 {
			text = warns[0].Title + ". " + warns[0].Detail
		}
		return RunOutput{Wait: &Question{
			Text:   text,
			Image:  in.Inputs["bild"].Ref,
			Fields: JSON(reviewForm(ctx, e, f, text)),
			Reason: reason,
		}, Warnings: warns, Note: "Wartet auf Bestätigung."}, nil
	}
	f.Warnings = warns
	port := "ok"
	note := clean
	if len(warns) > 0 {
		port = "hinweis"
		note = warns[0].Title
		if len(warns) > 1 {
			note = fmt.Sprintf("%s (%d Hinweise)", warns[0].Title, len(warns))
		}
	}
	return RunOutput{
		Outputs:  map[string]Value{port: {Type: TFelder, Data: JSON(f)}},
		Warnings: warns,
		DocType:  f.DocType,
		Note:     note,
	}, nil
}

func prepareCheck(in RunInput, f Fields) (Fields, string, bool) {
	if len(in.Answer) == 0 {
		return f, "", false
	}
	a := parseAnswer(in.Answer)
	if a.Action == "verwerfen" {
		return f, a.Action, true
	}
	return mergeUserFields(f, a), a.Action, false
}

// ---------------------------------------------------------------------------
// Wissensbasis
// ---------------------------------------------------------------------------

func listKB(ctx context.Context, e *Env, typeID string) ([]core.KBDocument, error) {
	if e == nil || e.Deps.KB == nil {
		return nil, errors.New("Die Wissensbasis ist nicht angebunden.")
	}
	const page = 100
	var all []core.KBDocument
	seen := map[string]bool{}
	for offset := 0; offset < 5000; offset += page {
		batch, err := e.Deps.KB.ListDocuments(ctx, typeID, page, offset)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		fresh := 0
		for _, d := range batch {
			if d.ID == "" || seen[d.ID] {
				continue
			}
			seen[d.ID] = true
			full := d
			if got, err := e.Deps.KB.GetDocument(ctx, d.ID); err == nil && got.ID != "" {
				if got.Fields == nil {
					got.Fields = d.Fields
				}
				if got.Type == nil {
					got.Type = d.Type
				}
				full = got
			}
			all = append(all, full)
			fresh++
		}
		if fresh == 0 || len(batch) < page {
			break
		}
	}
	return all, nil
}

func listForChecks(ctx context.Context, e *Env, docType string) ([]core.KBDocument, error) {
	all, err := listKB(ctx, e, "")
	if err != nil {
		return nil, err
	}
	if docType == "" {
		return all, nil
	}
	typed, err := listKB(ctx, e, docType)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, d := range all {
		seen[d.ID] = true
	}
	for _, d := range typed {
		if !seen[d.ID] {
			all = append(all, d)
		}
	}
	return all, nil
}

func docParts(d core.KBDocument) (data map[string]string, details map[string]any, docType string) {
	if d.Type != nil {
		docType = *d.Type
	}
	data = map[string]string{}
	details = map[string]any{}
	if d.Fields == nil {
		return data, details, docType
	}
	if d.Fields.Data != nil {
		data = d.Fields.Data
	}
	if len(d.Fields.Details) > 0 {
		_ = json.Unmarshal(d.Fields.Details, &details)
	}
	return data, details, docType
}

func detailString(details map[string]any, key string) string {
	s, _ := details[key].(string)
	return s
}

// ---------------------------------------------------------------------------
// duplikat_pruefen
// ---------------------------------------------------------------------------

func runDuplikatPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, _, abort := prepareCheck(in, f)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	warns, err := duplikatWarnings(ctx, e, in, f)
	if err != nil {
		return RunOutput{}, err
	}
	block := len(warns) > 0 && flag(in.Params, "blockierend", true)
	ask := "Mögliches Duplikat erkannt. Trotzdem ablegen oder verwerfen?"
	if len(warns) > 0 {
		ask = warns[0].Title + ". " + warns[0].Detail + " Trotzdem ablegen oder verwerfen?"
	}
	return finishCheck(ctx, e, in, "duplikat_pruefen", f, warns, block, "duplikat", ask, "Kein Duplikat gefunden.")
}

func duplikatWarnings(ctx context.Context, e *Env, in RunInput, f Fields) ([]Warning, error) {
	docs, err := listForChecks(ctx, e, docTypeOf(f, in.Meta))
	if err != nil {
		return nil, err
	}
	curType := docTypeOf(f, in.Meta)
	keys := keySet(in.Params)
	var hash string
	if flag(in.Params, "dateihash", true) {
		hash = fileHash(in.Meta.FileRef)
	}
	party := normParty(partyOf(func(k string) string { return fieldValue(f, k) }))
	invoice := fieldValue(f, "rechnungsnummer")
	var warns []Warning
	hashHit, contentHit := false, false
	for _, d := range docs {
		if d.ID == "" || d.ID == in.Meta.DocID {
			continue
		}
		data, details, otherType := docParts(d)
		if !hashHit && hash != "" && fileHash(detailString(details, "_dateihash")) == hash {
			warns = append(warns, Warning{
				Severity: sevKritisch, Code: "duplikat_exakt", Title: "Mögliches Duplikat erkannt",
				Detail:   fmt.Sprintf("Dieselbe Datei ist schon als %s abgelegt.", docLabel(d)),
				RefDocID: d.ID,
			})
			hashHit = true
		}
		if contentHit || !contentDuplicate(curType, otherType, party, invoice, fieldValue(f, "datum"), fieldValue(f, "brutto"), data, keys) {
			continue
		}
		warns = append(warns, Warning{
			Severity: sevKritisch, Code: "duplikat_exakt", Title: "Mögliches Duplikat erkannt",
			Detail:   fmt.Sprintf("Lieferant, Beleg und Betrag stimmen mit %s überein.", docLabel(d)),
			RefDocID: d.ID,
		})
		contentHit = true
	}
	return warns, nil
}

func docTypeOf(f Fields, meta RunMeta) string {
	if f.DocType != "" {
		return f.DocType
	}
	return meta.DocType
}

func contentDuplicate(curType, otherType, party, invoice, datum, brutto string, data map[string]string, keys map[string]bool) bool {
	if curType == "" || otherType == "" || curType != otherType {
		return false
	}
	otherParty := normParty(partyOf(func(k string) string { return data[k] }))
	if keys["lieferant"] || keys["haendler"] || keys["absender"] {
		if party == "" || party != otherParty {
			return false
		}
	}
	number := keys["rechnungsnummer"] && invoice != "" && strings.EqualFold(invoice, strings.TrimSpace(data["rechnungsnummer"]))
	amount := keys["brutto"] && datum != "" && strings.EqualFold(strings.TrimSpace(datum), strings.TrimSpace(data["datum"])) && sameCents(brutto, data["brutto"])
	return number || amount
}

func docLabel(d core.KBDocument) string {
	if d.Title != "" {
		return d.Title
	}
	if d.ID != "" {
		return d.ID
	}
	return "einem vorhandenen Dokument"
}

// ---------------------------------------------------------------------------
// betrag_pruefen
// ---------------------------------------------------------------------------

func runBetragPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, _, abort := prepareCheck(in, f)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	warns := betragWarnings(f, in.Params, invoiceRegion(e), docTypeOf(f, in.Meta))
	block := warnsBlock(warns, in.Params, false)
	ask := "Beträge oder Bankverbindung prüfen. Trotzdem ablegen, korrigieren oder verwerfen?"
	if len(warns) > 0 {
		ask = warns[0].Title + ". " + warns[0].Detail
	}
	return finishCheck(ctx, e, in, "betrag_pruefen", f, warns, block, "betrag_abweichung", ask, "Beträge und Steuer ohne Auffälligkeit.")
}

func warnsBlock(warns []Warning, params map[string]any, duplikat bool) bool {
	param := flag(params, "blockierend", duplikat)
	for _, w := range warns {
		switch w.Code {
		case "betrag_abweichung", "iban_ungueltig", "preis_sprung":
			return true
		case "positionen_abweichung":
			if w.Severity == sevKritisch || param {
				return true
			}
		case "iban_geaendert", "uid_geaendert":
			if flag(params, "stammdaten_blockieren", true) {
				return true
			}
		case "duplikat_exakt":
			if flag(params, "blockierend", true) {
				return true
			}
		default:
			if param {
				return true
			}
		}
	}
	return false
}

func invoiceRegion(e *Env) string {
	if e == nil || e.Deps.Settings == nil {
		return "AT"
	}
	switch strings.ToUpper(strings.TrimSpace(e.Deps.Settings.Get(core.SettingInvoiceRegion))) {
	case "DE":
		return "DE"
	case "CH":
		return "CH"
	case "EU":
		return "EU"
	case "US":
		return "US"
	default:
		return "AT"
	}
}

func ratesFor(region string) []float64 {
	switch region {
	case "DE":
		return []float64{0, 7, 19}
	case "CH":
		return []float64{0, 2.6, 3.8, 8.1}
	default:
		return []float64{0, 10, 13, 20}
	}
}

func betragWarnings(f Fields, params map[string]any, region, docType string) []Warning {
	var warns []Warning
	if w, ok := amountWarning(f, params); ok {
		warns = append(warns, w)
	}
	if flag(params, "ust_pruefen", true) {
		if w, ok := taxWarning(f, region); ok {
			warns = append(warns, w)
		}
	}
	if w, ok := changeWarning(f); ok {
		warns = append(warns, w)
	}
	if w, ok := positionWarning(f, params); ok {
		warns = append(warns, w)
	}
	if w, ok := dutyWarning(f, region, docType); ok {
		warns = append(warns, w)
	}
	if region != "US" && flag(params, "iban_pruefen", true) {
		if iban := fieldValue(f, "iban"); iban != "" && !ibanValid(iban) {
			warns = append(warns, Warning{
				Severity: sevKritisch, Code: "iban_ungueltig", Title: "IBAN ungültig",
				Detail: "Die IBAN besteht die Prüfziffer nicht.",
			})
		}
	}
	if region != "US" {
		if uid := fieldValue(f, "uid"); uid != "" && !uidValidRegion(uid, region) {
			warns = append(warns, Warning{
				Severity: sevWarnung, Code: "uid_ungueltig", Title: "UID unplausibel",
				Detail: "Das Format der UID passt nicht zur Rechnungsregion " + region + ": " + strings.ToUpper(strings.TrimSpace(uid)) + ".",
			})
		}
	}
	return warns
}

func dutyWarning(f Fields, region, docType string) (Warning, bool) {
	if !strings.EqualFold(docType, "rechnung") {
		return Warning{}, false
	}
	brutto, ok := parseMoney(fieldValue(f, "brutto"))
	if !ok {
		return Warning{}, false
	}
	var missing []string
	limit := 0.0
	title := ""
	switch region {
	case "AT":
		limit, title = 400, "AT § 11 UStG: Pflichtangabe fehlt"
		if fieldValue(f, "uid") == "" {
			missing = append(missing, "UID")
		}
		if fieldValue(f, "rechnungsnummer") == "" {
			missing = append(missing, "Rechnungsnummer")
		}
	case "DE":
		limit, title = 250, "DE § 14 UStG: Pflichtangabe fehlt"
		if fieldValue(f, "uid") == "" {
			missing = append(missing, "UID")
		}
		if fieldValue(f, "rechnungsnummer") == "" {
			missing = append(missing, "Rechnungsnummer")
		}
		if fieldValue(f, "leistungszeitraum") == "" {
			missing = append(missing, "Leistungszeitraum")
		}
	default:
		return Warning{}, false
	}
	if brutto <= limit || len(missing) == 0 {
		return Warning{}, false
	}
	return Warning{
		Severity: sevWarnung, Code: "pflichtangabe_fehlt", Title: title,
		Detail: fmt.Sprintf("Bei einem Bruttobetrag über %s fehlen: %s.", formatEuro(limit), strings.Join(missing, ", ")),
	}, true
}

var (
	reMoneyToken = regexp.MustCompile(`(?i)^(-?\d{1,3}(?:\.\d{3})+(?:,\d{2})|-?\d{1,3}(?:,\d{3})+(?:\.\d{2})|-?\d+[.,]\d{2})\s*(?:€|eur)?$`)
	reMoneyEnd   = regexp.MustCompile(`(?i)(-?\d{1,3}(?:\.\d{3})+(?:,\d{2})|-?\d{1,3}(?:,\d{3})+(?:\.\d{2})|-?\d+[.,]\d{2})\s*(?:€|eur)?\s*$`)
)

func lineAmount(line string) (float64, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return 0, false
	}
	src := line
	if i := strings.LastIndex(line, "="); i >= 0 {
		src = strings.TrimSpace(line[i+1:])
	}
	if m := reMoneyToken.FindStringSubmatch(src); m != nil {
		return parseMoney(m[1])
	}
	if strings.Contains(line, "=") {
		return 0, false
	}
	if m := reMoneyEnd.FindStringSubmatch(line); m != nil {
		return parseMoney(m[1])
	}
	return 0, false
}

func positionWarning(f Fields, params map[string]any) (Warning, bool) {
	raw := fieldValue(f, "positionen")
	if raw == "" {
		return Warning{}, false
	}
	var amounts []float64
	for _, line := range strings.Split(raw, "\n") {
		if v, ok := lineAmount(line); ok {
			amounts = append(amounts, roundCommercial(v))
		}
	}
	if len(amounts) < 2 {
		return Warning{}, false
	}
	sum := 0.0
	for _, v := range amounts {
		sum += v
	}
	sum = roundCommercial(sum)
	brutto, hasB := parseMoney(fieldValue(f, "brutto"))
	netto, hasN := parseMoney(fieldValue(f, "netto"))
	if hasB {
		brutto = roundCommercial(brutto)
	}
	if hasN {
		netto = roundCommercial(netto)
	}
	ref, label, ok := closerMoney(sum, brutto, hasB, netto, hasN)
	if !ok {
		return Warning{}, false
	}
	diff := math.Abs(sum - ref)
	pct := 0.0
	if ref == 0 {
		if diff > 0 {
			pct = 100
		}
	} else {
		pct = diff / math.Abs(ref) * 100
	}
	warnCent := num(params, "warn_cent", 1)
	if diff < warnCent/100-1e-9 {
		return Warning{}, false
	}
	detail := fmt.Sprintf("Summe der Positionen %s weicht um %s von %s (%s) ab.", formatEuro(sum), formatEuro(diff), label, formatEuro(ref))
	blockCent := num(params, "block_cent", 5)
	blockPct := num(params, "block_prozent", 0.5)
	if diff > blockCent/100+1e-9 && pct > blockPct {
		return Warning{Severity: sevKritisch, Code: "positionen_abweichung", Title: "Positionen passen nicht", Detail: detail}, true
	}
	return Warning{Severity: sevWarnung, Code: "positionen_abweichung", Title: "Positionen weichen leicht ab", Detail: detail}, true
}

func closerMoney(sum, brutto float64, hasB bool, netto float64, hasN bool) (float64, string, bool) {
	switch {
	case hasB && hasN:
		if math.Abs(sum-brutto) <= math.Abs(sum-netto) {
			return brutto, "Brutto", true
		}
		return netto, "Netto", true
	case hasB:
		return brutto, "Brutto", true
	case hasN:
		return netto, "Netto", true
	default:
		return 0, "", false
	}
}

func amountWarning(f Fields, params map[string]any) (Warning, bool) {
	nettoS, ustS, bruttoS := fieldValue(f, "netto"), fieldValue(f, "ust"), fieldValue(f, "brutto")
	if nettoS == "" || ustS == "" || bruttoS == "" {
		return Warning{}, false
	}
	netto, okN := parseMoney(nettoS)
	ust, okU := parseMoney(ustS)
	brutto, okB := parseMoney(bruttoS)
	if !okN || !okU || !okB {
		return Warning{}, false
	}
	soll := netto + ust
	if flag(params, "kaufmaennisch_runden", true) {
		soll = roundCommercial(soll)
	}
	diff := math.Abs(brutto - soll)
	pct := 0.0
	if brutto == 0 {
		// 0,00 ist ein echter Betrag. Die Abweichung in Prozent braucht keinen Divisor.
		if diff > 0 {
			pct = 100
		}
	} else {
		pct = diff / math.Abs(brutto) * 100
	}
	warnCent := num(params, "warn_cent", 1)
	if diff < warnCent/100-1e-9 {
		return Warning{}, false
	}
	blockCent := num(params, "block_cent", 5)
	blockPct := num(params, "block_prozent", 0.5)
	detail := fmt.Sprintf("Brutto %s weicht um %s von Netto plus Steuer (%s) ab.", formatEuro(brutto), formatEuro(diff), formatEuro(soll))
	if diff > blockCent/100+1e-9 || pct > blockPct {
		return Warning{Severity: sevKritisch, Code: "betrag_abweichung", Title: "Beträge passen nicht", Detail: detail}, true
	}
	return Warning{Severity: sevWarnung, Code: "rundung_abweichung", Title: "Kleine Rundungsabweichung", Detail: detail}, true
}

func taxWarning(f Fields, region string) (Warning, bool) {
	nettoS, ustS := fieldValue(f, "netto"), fieldValue(f, "ust")
	if nettoS == "" || ustS == "" {
		return Warning{}, false
	}
	netto, okN := parseMoney(nettoS)
	ust, okU := parseMoney(ustS)
	// 0,00 und 0 % sind gültige Beträge. Eine leere Zeichenkette ist „nicht gefunden“.
	// netto == 0 darf nicht geteilt werden.
	if !okN || !okU || netto <= 0 || ust <= 0 {
		return Warning{}, false
	}
	rate := ust / netto * 100
	if taxPlausible(rate, region) || mixedRateOK(rate, region, f) {
		return Warning{}, false
	}
	return Warning{
		Severity: sevWarnung, Code: "ust_unplausibel", Title: "Umsatzsteuer unplausibel",
		Detail: fmt.Sprintf("Der Satz aus Umsatzsteuer und Netto liegt bei %s und passt zu keinem üblichen Satz der Region %s.", signedPct(rate), region),
	}, true
}

// mixedRateOK accepts a blended rate between the lowest and highest positive
// rate of the region when net + tax still matches the gross amount
// (AT 10..20, DE 7..19, CH 2.6..8.1).
func mixedRateOK(rate float64, region string, f Fields) bool {
	if region == "US" || region == "EU" {
		return false
	}
	var pos []float64
	for _, r := range ratesFor(region) {
		if r > 0 {
			pos = append(pos, r)
		}
	}
	if len(pos) < 2 {
		return false
	}
	min, max := pos[0], pos[len(pos)-1]
	if rate < min-1e-9 || rate > max+1e-9 {
		return false
	}
	return amountsClose(f)
}

func amountsClose(f Fields) bool {
	netto, okN := parseMoney(fieldValue(f, "netto"))
	ust, okU := parseMoney(fieldValue(f, "ust"))
	brutto, okB := parseMoney(fieldValue(f, "brutto"))
	if !okN || !okU || !okB {
		return false
	}
	return math.Abs(roundCommercial(netto+ust)-roundCommercial(brutto)) <= 0.05+1e-9
}

func changeWarning(f Fields) (Warning, bool) {
	gS, rS, bS := fieldValue(f, "gegeben"), fieldValue(f, "rueckgeld"), fieldValue(f, "brutto")
	if gS == "" || rS == "" || bS == "" {
		return Warning{}, false
	}
	gegeben, okG := parseMoney(gS)
	rueck, okR := parseMoney(rS)
	brutto, okB := parseMoney(bS)
	if !okG || !okR || !okB {
		return Warning{}, false
	}
	soll := roundCommercial(gegeben - brutto)
	if math.Abs(soll-roundCommercial(rueck)) <= 0.05+1e-9 {
		return Warning{}, false
	}
	return Warning{
		Severity: sevWarnung, Code: "wechselgeld_abweichung", Title: "Wechselgeld abweichend",
		Detail: fmt.Sprintf("Gegeben minus Brutto ergibt %s, auf dem Beleg steht %s.", formatEuro(soll), formatEuro(rueck)),
	}, true
}

func taxPlausible(rate float64, region string) bool {
	switch region {
	case "US":
		return rate >= -1e-9 && rate <= 15.6
	case "EU":
		return rate >= -1e-9 && rate <= 27.6
	default:
		for _, r := range ratesFor(region) {
			if math.Abs(rate-r) <= 0.6+1e-9 {
				return true
			}
		}
		return false
	}
}

func uidCompact(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

func uidValidRegion(s, region string) bool {
	compact := uidCompact(s)
	switch region {
	case "AT":
		return reUIDAT.MatchString(compact)
	case "DE":
		return reUIDDE.MatchString(compact)
	case "CH":
		return reUIDCH.MatchString(compact)
	case "US":
		return true
	default:
		if reUIDCH.MatchString(compact) {
			return false
		}
		return uidValid(s)
	}
}

func ibanValid(s string) bool {
	s = normCompact(s)
	if len(s) < 15 || len(s) > 34 {
		return false
	}
	if s[0] < 'A' || s[0] > 'Z' || s[1] < 'A' || s[1] > 'Z' || s[2] < '0' || s[2] > '9' || s[3] < '0' || s[3] > '9' {
		return false
	}
	rearranged := s[4:] + s[:4]
	mod := 0
	for _, c := range rearranged {
		var digits string
		switch {
		case c >= 'A' && c <= 'Z':
			digits = strconv.Itoa(int(c-'A') + 10)
		case c >= '0' && c <= '9':
			digits = string(c)
		default:
			return false
		}
		for _, d := range digits {
			mod = (mod*10 + int(d-'0')) % 97
		}
	}
	return mod == 1
}

func normCompact(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func uidValid(s string) bool {
	raw := strings.TrimSpace(s)
	compact := strings.ToUpper(strings.ReplaceAll(raw, " ", ""))
	if reUIDAT.MatchString(compact) || reUIDDE.MatchString(compact) || reUIDCH.MatchString(compact) {
		return true
	}
	flat := strings.NewReplacer("-", "", ".", "").Replace(compact)
	if len(flat) < 4 {
		return false
	}
	cc := flat[:2]
	if cc == "AT" || cc == "DE" || cc == "CH" {
		return false
	}
	return euVATCountry[cc] && reUIDLoose.MatchString(flat)
}

// ---------------------------------------------------------------------------
// seiten_pruefen
// ---------------------------------------------------------------------------

func runSeitenPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, _, abort := prepareCheck(in, f)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	warns := seitenWarnings(ctx, e, in)
	block := len(warns) > 0 && flag(in.Params, "blockierend", false)
	ask := "Fehlende Seiten erkannt. Trotzdem ablegen oder verwerfen?"
	if len(warns) > 0 {
		ask = warns[0].Title + ". " + warns[0].Detail
	}
	return finishCheck(ctx, e, in, "seiten_pruefen", f, warns, block, "seiten_fehlen", ask, "Seitenangaben passen zur erfassten Datei.")
}

func seitenWarnings(ctx context.Context, e *Env, in RunInput) []Warning {
	text := readText(in.Inputs["text"]).Text
	if strings.TrimSpace(text) == "" {
		return nil
	}
	pages := actualPages(ctx, e, in)
	type hit struct {
		total int
		raw   string
	}
	var best *hit
	for _, re := range []*regexp.Regexp{rePageSeite, rePagePage, rePageBlatt} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if len(m) < 3 {
				continue
			}
			total, err := strconv.Atoi(m[2])
			if err != nil || total < 1 || total > 100 || total <= pages {
				continue
			}
			if best == nil || total > best.total {
				best = &hit{total: total, raw: m[0]}
			}
		}
	}
	if best != nil {
		return []Warning{{
			Severity: sevWarnung, Code: "seiten_fehlen", Title: "Fehlende Seiten erkannt",
			Detail: fmt.Sprintf("Im Text steht „%s“ (%d Seiten), aber nur %d Seite erfasst.", best.raw, best.total, pages),
		}}
	}
	if m := reContinue.FindString(text); m != "" && pages < 2 {
		return []Warning{{
			Severity: sevWarnung, Code: "seiten_fehlen", Title: "Fehlende Seiten erkannt",
			Detail: fmt.Sprintf("Im Text steht „%s“, aber nur %d Seite erfasst.", m, pages),
		}}
	}
	return nil
}

func actualPages(ctx context.Context, e *Env, in RunInput) int {
	if e == nil || e.Deps.Blobs == nil || in.Meta.FileRef == "" {
		return 1
	}
	data, mime, err := e.Deps.Blobs.Get(ctx, in.Meta.FileRef)
	if err != nil || imaging.Kind(data, mime) != "pdf" {
		return 1
	}
	if n, err := imaging.PDFPages(data); err == nil && n > 0 {
		return n
	}
	n := strings.Count(string(data), "/Type /Page") - strings.Count(string(data), "/Type /Pages")
	if n < 1 {
		return 1
	}
	return n
}

// ---------------------------------------------------------------------------
// aenderung_pruefen
// ---------------------------------------------------------------------------

func runAenderungPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, _, abort := prepareCheck(in, f)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	warns, err := aenderungWarnings(ctx, e, in, f)
	if err != nil {
		return RunOutput{}, err
	}
	block := warnsBlock(warns, in.Params, false)
	ask := "Stammdaten oder Betrag weichen vom letzten Beleg ab. Trotzdem ablegen oder verwerfen?"
	if len(warns) > 0 {
		ask = warns[0].Title + ". " + warns[0].Detail
	}
	return finishCheck(ctx, e, in, "aenderung_pruefen", f, warns, block, "daten_aenderung", ask, "Keine auffällige Änderung zum letzten Beleg.")
}

func aenderungWarnings(ctx context.Context, e *Env, in RunInput, f Fields) ([]Warning, error) {
	party := normParty(partyOf(func(k string) string { return fieldValue(f, k) }))
	if party == "" {
		return nil, nil
	}
	docs, err := listForChecks(ctx, e, docTypeOf(f, in.Meta))
	if err != nil {
		return nil, err
	}
	var prevPrice, prevIBAN, prevUID *core.KBDocument
	var priceData, ibanData, uidData map[string]string
	for i := range docs {
		d := docs[i]
		if d.ID == "" || d.ID == in.Meta.DocID {
			continue
		}
		data, _, _ := docParts(d)
		if normParty(partyOf(func(k string) string { return data[k] })) != party {
			continue
		}
		if strings.TrimSpace(data["iban"]) != "" && (prevIBAN == nil || newerDoc(d, *prevIBAN)) {
			cp := d
			prevIBAN = &cp
			ibanData = data
		}
		if strings.TrimSpace(data["uid"]) != "" && (prevUID == nil || newerDoc(d, *prevUID)) {
			cp := d
			prevUID = &cp
			uidData = data
		}
		if brutto, ok := parseMoney(data["brutto"]); ok && brutto > 0 && sameCurrency(fieldValue(f, "waehrung"), data["waehrung"]) && (prevPrice == nil || newerDoc(d, *prevPrice)) {
			cp := d
			prevPrice = &cp
			priceData = data
		}
	}
	var warns []Warning
	if prevIBAN != nil && fieldValue(f, "iban") != "" && normCompact(fieldValue(f, "iban")) != normCompact(ibanData["iban"]) {
		warns = append(warns, Warning{
			Severity: sevKritisch, Code: "iban_geaendert", Title: "IBAN geändert",
			Detail:   fmt.Sprintf("Früher %s, jetzt %s (Beleg %s).", ibanData["iban"], fieldValue(f, "iban"), docLabel(*prevIBAN)),
			RefDocID: prevIBAN.ID,
		})
	}
	if prevUID != nil && fieldValue(f, "uid") != "" && normCompact(fieldValue(f, "uid")) != normCompact(uidData["uid"]) {
		warns = append(warns, Warning{
			Severity: sevKritisch, Code: "uid_geaendert", Title: "UID geändert",
			Detail:   fmt.Sprintf("Früher %s, jetzt %s (Beleg %s).", uidData["uid"], fieldValue(f, "uid"), docLabel(*prevUID)),
			RefDocID: prevUID.ID,
		})
	}
	if prevPrice != nil {
		cur, okC := parseMoney(fieldValue(f, "brutto"))
		prev, okP := parseMoney(priceData["brutto"])
		if okC && okP && cur > 0 && prev > 0 {
			pct := (cur - prev) / prev * 100
			blockPct := num(in.Params, "block_prozent", 25)
			warnPct := num(in.Params, "warn_prozent", 3)
			if pct >= blockPct {
				warns = append(warns, Warning{
					Severity: sevKritisch, Code: "preis_sprung",
					Title:    "Starker Preissprung (" + signedPct(pct) + ")",
					Detail:   fmt.Sprintf("Brutto %s nach zuletzt %s bei %s.", formatEuro(cur), formatEuro(prev), docLabel(*prevPrice)),
					RefDocID: prevPrice.ID,
				})
			} else if pct >= warnPct {
				warns = append(warns, Warning{
					Severity: sevWarnung, Code: "preiserhoehung",
					Title:    "Mögliche Preiserhöhung / Indizierung (" + signedPct(pct) + ")",
					Detail:   fmt.Sprintf("Brutto %s nach zuletzt %s bei %s.", formatEuro(cur), formatEuro(prev), docLabel(*prevPrice)),
					RefDocID: prevPrice.ID,
				})
			}
		}
		if curRate, okCur := impliedRate(fieldValue(f, "netto"), fieldValue(f, "ust")); okCur {
			if prevRate, okPrev := impliedRate(priceData["netto"], priceData["ust"]); okPrev && math.Abs(curRate-prevRate) > 1.5 {
				warns = append(warns, Warning{
					Severity: sevWarnung, Code: "steuersatz_geaendert", Title: "Steuersatz geändert",
					Detail:   fmt.Sprintf("Früher %s, jetzt %s (Beleg %s).", signedPct(prevRate), signedPct(curRate), docLabel(*prevPrice)),
					RefDocID: prevPrice.ID,
				})
			}
		}
	}
	return warns, nil
}

func newerDoc(a, b core.KBDocument) bool {
	if a.CreatedAt != b.CreatedAt {
		return a.CreatedAt > b.CreatedAt
	}
	return a.ID > b.ID
}

func sameCurrency(a, b string) bool {
	a, b = strings.ToUpper(strings.TrimSpace(a)), strings.ToUpper(strings.TrimSpace(b))
	return a == "" || b == "" || a == b
}

// ---------------------------------------------------------------------------
// regel_weiche
// ---------------------------------------------------------------------------

func runRegelWeiche(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, _, abort := prepareCheck(in, f)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	var warns []Warning
	if detail, ok := regelHit(f, in.Params); ok {
		sev := sevWarnung
		if flag(in.Params, "blockierend", true) {
			sev = sevKritisch
		}
		title := str(in.Params, "hinweis", "Vier-Augen-Freigabe erforderlich.")
		warns = append(warns, Warning{Severity: sev, Code: "regel_treffer", Title: title, Detail: detail})
	}
	block := len(warns) > 0 && flag(in.Params, "blockierend", true)
	ask := "Die Regel trifft zu. Trotzdem weiter oder verwerfen?"
	if len(warns) > 0 {
		ask = warns[0].Title + " Trotzdem weiter oder verwerfen?"
	}
	return finishCheck(ctx, e, in, "regel_weiche", f, warns, block, "regel_pruefung", ask, "Regel nicht erfüllt.")
}

func regelHit(f Fields, params map[string]any) (string, bool) {
	feld := str(params, "feld", "brutto")
	op := str(params, "operator", ">")
	wert := str(params, "wert", "500")
	got := fieldValue(f, feld)
	switch op {
	case "fehlt":
		if strings.TrimSpace(got) == "" {
			return fmt.Sprintf("Feld %s fehlt.", feld), true
		}
		return "", false
	case "enthaelt":
		if wert != "" && strings.Contains(strings.ToLower(got), strings.ToLower(wert)) {
			return fmt.Sprintf("Feld %s enthält „%s“.", feld, wert), true
		}
		return "", false
	case ">", ">=", "<":
		left, okL := parseMoney(got)
		right, okR := parseMoney(wert)
		if !okL || !okR {
			return "", false
		}
		hit := false
		word := ""
		switch op {
		case ">":
			hit, word = left > right, "größer als"
		case ">=":
			hit, word = left >= right, "mindestens"
		case "<":
			hit, word = left < right, "kleiner als"
		}
		if !hit {
			return "", false
		}
		return fmt.Sprintf("Feld %s ist %s und damit %s %s.", feld, got, word, wert), true
	default:
		return "", false
	}
}

func impliedRate(nettoS, ustS string) (float64, bool) {
	netto, okN := parseMoney(nettoS)
	ust, okU := parseMoney(ustS)
	if !okN || !okU || netto <= 0 || ust < 0 {
		return 0, false
	}
	rate := ust / netto * 100
	best, diff := 0.0, math.MaxFloat64
	for _, r := range dachRates {
		d := math.Abs(rate - r)
		if d < diff {
			diff, best = d, r
		}
	}
	if diff <= 0.6+1e-9 {
		return best, true
	}
	return 0, false
}
