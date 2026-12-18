package blocks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"skanu/app/internal/core"
)

func init() {
	impls["betrag_pruefen"] = runBetragPruefen
	impls["duplikat_pruefen"] = runDuplikatPruefen
	impls["preis_pruefen"] = runPreisPruefen
	impls["regel_weiche"] = runRegelWeiche
}

const (
	sevHinweis  = "hinweis"
	sevWarnung  = "warnung"
	sevKritisch = "kritisch"
)

var (
	reUID = regexp.MustCompile(`^(ATU\d{8}|DE\d{9}|CHE\d{9}(MWST|TVA|IVA)?)$`)
	// DACH-Steuersätze in Prozent. ±0,6 Prozentpunkte gelten noch als passend.
	dachRates = []float64{0, 2.6, 3.8, 7, 8.1, 10, 13, 19, 20}
)

// MergeHinweise joins felder values from parallel check branches. The first
// value keeps its fields; warnings from every value are kept once.
func MergeHinweise(vals []Value) Value {
	var base Fields
	var warns []FieldWarning
	got := false
	for _, v := range vals {
		var f Fields
		if len(v.Data) == 0 || json.Unmarshal(v.Data, &f) != nil {
			continue
		}
		if !got {
			base = f
			got = true
		}
		warns = append(warns, f.Warnings...)
	}
	if base.Fields == nil {
		base.Fields = map[string]Field{}
	}
	base.Warnings = dedupeWarnings(warns)
	return Value{Type: TFelder, Data: JSON(base)}
}

func collectHinweise(f Fields, hinweise Value) []FieldWarning {
	warns := append([]FieldWarning{}, f.Warnings...)
	if len(hinweise.Data) > 0 {
		warns = append(warns, readFields(hinweise).Warnings...)
	}
	return dedupeWarnings(warns)
}

func dedupeWarnings(in []FieldWarning) []FieldWarning {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []FieldWarning
	for _, w := range in {
		key := w.Kind + "\x00" + w.Severity + "\x00" + w.Field + "\x00" + w.Text + "\x00" + w.RefDocID
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, w)
	}
	return out
}

// cents rounds to euro cents with math.Round (half away from zero).
func cents(v float64) int64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return -int64(math.Round(-v * 100))
	}
	return int64(math.Round(v * 100))
}

func round2(v float64) float64 {
	return float64(cents(v)) / 100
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

func formatEuro(v float64) string {
	return strings.ReplaceAll(fmt.Sprintf("%.2f", round2(v)), ".", ",") + " €"
}

func formatPct(v float64) string {
	s := strconv.FormatFloat(math.Round(v*10)/10, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	return strings.ReplaceAll(s, ".", ",")
}

func fieldValue(f Fields, key string) string {
	return strings.TrimSpace(f.Fields[key].Value)
}

func partyName(f Fields) string {
	if v := fieldValue(f, "lieferant"); v != "" {
		return v
	}
	return fieldValue(f, "haendler")
}

func partyOfMap(data map[string]string) string {
	if v := strings.TrimSpace(data["lieferant"]); v != "" {
		return v
	}
	return strings.TrimSpace(data["haendler"])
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

func docTypeOf(f Fields, meta RunMeta) string {
	if f.DocType != "" {
		return f.DocType
	}
	return meta.DocType
}

func shouldPause(mode string, warns []FieldWarning) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "nie":
		return false
	case "immer":
		return len(warns) > 0
	default: // gross: nur warnung und kritisch, Hinweise laufen durch
		for _, w := range warns {
			if w.Severity == sevWarnung || w.Severity == sevKritisch {
				return true
			}
		}
		return false
	}
}

func serious(w FieldWarning) bool {
	return w.Severity == sevWarnung || w.Severity == sevKritisch
}

func warnTexts(warns []FieldWarning) string {
	parts := make([]string, 0, len(warns))
	for _, w := range warns {
		if w.Text != "" {
			parts = append(parts, w.Text)
		}
	}
	return strings.Join(parts, " ")
}

func warnNote(warns []FieldWarning, clean string) string {
	if len(warns) == 0 {
		return clean
	}
	if len(warns) == 1 {
		return warns[0].Text
	}
	return fmt.Sprintf("%s (+%d weitere)", warns[0].Text, len(warns)-1)
}

func overlayAnswer(f Fields, a Answer) Fields {
	if a.DocType != "" {
		f.DocType = a.DocType
	}
	if f.Fields == nil {
		f.Fields = map[string]Field{}
	}
	for k, v := range a.Fields {
		old := f.Fields[k]
		f.Fields[k] = Field{Value: strings.TrimSpace(v), Confidence: 1, Source: "user", Box: old.Box}
	}
	return f
}

// consumeAnswer applies a user reply. abort is true when the user discards
// the document. answered is true on every reply, so the check does not pause again.
func consumeAnswer(f Fields, raw json.RawMessage) (Fields, bool, bool) {
	if len(raw) == 0 {
		return f, false, false
	}
	a := parseAnswer(raw)
	if a.Action == "verwerfen" {
		return f, true, true
	}
	return overlayAnswer(f, a), true, false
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

func finishCheck(ctx context.Context, e *Env, in RunInput, f Fields, warns []FieldWarning, answered bool, clean string) (RunOutput, error) {
	warns = dedupeWarnings(warns)
	mode := str(in.Params, "blockieren", "gross")
	if !answered && shouldPause(mode, warns) {
		text := warnTexts(warns)
		q := &Question{
			Text:   text,
			Image:  in.Inputs["bild"].Ref,
			Fields: JSON(reviewForm(ctx, e, f, text)),
			Reason: "feld_unsicher",
		}
		return RunOutput{Wait: q, Note: "Wartet auf Bestätigung: " + text}, nil
	}
	f.Warnings = warns
	v := Value{Type: TFelder, Data: JSON(f)}
	outs := map[string]Value{"ok": v}
	if !answered {
		for _, w := range warns {
			if serious(w) {
				outs["warnung"] = v
				break
			}
		}
	}
	return RunOutput{Outputs: outs, Note: warnNote(warns, clean)}, nil
}

func runBetragPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, answered, abort := consumeAnswer(f, in.Answer)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	return finishCheck(ctx, e, in, f, betragWarnings(f, in.Params), answered, "Betrag und Bankverbindung ohne Auffälligkeit.")
}

func betragWarnings(f Fields, params map[string]any) []FieldWarning {
	var warns []FieldWarning
	if w, ok := amountWarning(f, params); ok {
		warns = append(warns, w)
	}
	if flag(params, "ust_pruefen", true) {
		if w, ok := taxWarning(f); ok {
			warns = append(warns, w)
		}
	}
	if flag(params, "iban_pruefen", true) {
		if iban := fieldValue(f, "iban"); iban != "" && !ibanValid(iban) {
			warns = append(warns, FieldWarning{Kind: "iban", Severity: sevKritisch, Field: "iban", Text: "IBAN-Prüfziffer ungültig"})
		}
	}
	if uid := fieldValue(f, "uid"); uid != "" && !uidValid(uid) {
		warns = append(warns, FieldWarning{Kind: "uid", Severity: sevWarnung, Field: "uid", Text: "UID-Format ungültig: " + normCompact(uid)})
	}
	return warns
}

func amountWarning(f Fields, params map[string]any) (FieldWarning, bool) {
	nettoS, ustS, bruttoS := fieldValue(f, "netto"), fieldValue(f, "ust"), fieldValue(f, "brutto")
	if nettoS == "" || ustS == "" || bruttoS == "" {
		return FieldWarning{}, false
	}
	netto, okN := parseMoney(nettoS)
	ust, okU := parseMoney(ustS)
	brutto, okB := parseMoney(bruttoS)
	if !okN || !okU || !okB {
		return FieldWarning{}, false
	}
	sumC := cents(netto + ust)
	brC := cents(brutto)
	diffC := sumC - brC
	if diffC < 0 {
		diffC = -diffC
	}
	if diffC == 0 {
		return FieldWarning{}, false
	}
	diff := float64(diffC) / 100
	brAbs := math.Abs(float64(brC)) / 100
	pct := math.Inf(1)
	if brAbs > 0 {
		pct = diff / brAbs * 100
	}
	tolCent := num(params, "toleranz_cent", 5) / 100
	tolPct := num(params, "toleranz_prozent", 0.5)
	large := diff > tolCent && pct > tolPct
	if large {
		text := fmt.Sprintf("Rechenabweichung: Netto + USt weicht um %s (%s %%) von Brutto ab", formatEuro(diff), formatPct(pct))
		if math.IsInf(pct, 0) {
			text = fmt.Sprintf("Rechenabweichung: Netto + USt ist %s, Brutto ist 0 €", formatEuro(float64(sumC)/100))
		}
		return FieldWarning{Kind: "rundung", Severity: sevKritisch, Field: "brutto", Text: text}, true
	}
	return FieldWarning{
		Kind: "rundung", Severity: sevHinweis, Field: "brutto",
		Text: fmt.Sprintf("Rundungsabweichung %s zwischen Netto+USt und Brutto", formatEuro(diff)),
	}, true
}

func taxWarning(f Fields) (FieldWarning, bool) {
	nettoS, ustS := fieldValue(f, "netto"), fieldValue(f, "ust")
	if nettoS == "" || ustS == "" {
		return FieldWarning{}, false
	}
	netto, okN := parseMoney(nettoS)
	ust, okU := parseMoney(ustS)
	if !okN || !okU || netto <= 0 || ust < 0 {
		return FieldWarning{}, false
	}
	rate := ust / netto * 100
	for _, r := range dachRates {
		if math.Abs(rate-r) <= 0.6+1e-9 {
			return FieldWarning{}, false
		}
	}
	return FieldWarning{
		Kind: "steuer", Severity: sevHinweis, Field: "ust",
		Text: fmt.Sprintf("Ungewöhnlicher Steuersatz %s %%", formatPct(rate)),
	}, true
}

// ibanValid checks the ISO 7064 Mod-97 checksum.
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

func uidValid(s string) bool {
	return reUID.MatchString(normCompact(s))
}

func runDuplikatPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, answered, abort := consumeAnswer(f, in.Answer)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	warns, err := duplikatWarnings(ctx, e, in, f)
	if err != nil {
		return RunOutput{}, err
	}
	return finishCheck(ctx, e, in, f, warns, answered, "Kein Duplikat gefunden.")
}

func duplikatWarnings(ctx context.Context, e *Env, in RunInput, f Fields) ([]FieldWarning, error) {
	docType := docTypeOf(f, in.Meta)
	if docType == "" || e == nil || e.Deps.KB == nil {
		if e == nil || e.Deps.KB == nil {
			return nil, errors.New("Die Wissensbasis ist nicht angebunden.")
		}
		return nil, nil
	}
	docs, err := documentsOfType(ctx, e, docType)
	if err != nil {
		return nil, err
	}
	var hash string
	if flag(in.Params, "dateihash", true) {
		ref := in.Inputs["bild"].Ref
		if ref == "" {
			ref = in.Meta.FileRef
		}
		hash = blobSHA(ctx, e, ref)
	}
	party := partyName(f)
	invoice := fieldValue(f, "rechnungsnummer")
	datum := fieldValue(f, "datum")
	brutto := fieldValue(f, "brutto")
	var warns []FieldWarning
	hashHit, invoiceHit, contentHit := false, false, false
	for _, d := range docs {
		if d.ID == "" || d.ID == in.Meta.DocID {
			continue
		}
		if d.Type != nil && *d.Type != docType {
			continue
		}
		data := docFieldMap(d)
		if !hashHit && hash != "" && renditionHasSHA(d, hash) {
			warns = append(warns, FieldWarning{
				Kind: "dateihash", Severity: sevKritisch, Text: "Exaktes Duplikat: Datei bereits abgelegt als " + docLabel(d), RefDocID: d.ID,
			})
			hashHit = true
		}
		if !invoiceHit && invoice != "" && party != "" && strings.EqualFold(strings.TrimSpace(data["rechnungsnummer"]), invoice) && strings.EqualFold(partyOfMap(data), party) {
			warns = append(warns, FieldWarning{
				Kind: "rechnungsnummer", Severity: sevKritisch, Field: "rechnungsnummer",
				Text:     fmt.Sprintf("Exaktes Duplikat: Rechnungsnummer %s bereits abgelegt als %s", invoice, docLabel(d)),
				RefDocID: d.ID,
			})
			invoiceHit = true
			continue
		}
		if !contentHit && party != "" && sameDate(datum, data["datum"]) && sameMoney(brutto, data["brutto"]) && strings.EqualFold(partyOfMap(data), party) {
			warns = append(warns, FieldWarning{
				Kind: "inhalt", Severity: sevWarnung, Text: "Mögliches Duplikat zu " + docLabel(d), RefDocID: d.ID,
			})
			contentHit = true
		}
	}
	return warns, nil
}

func runPreisPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, answered, abort := consumeAnswer(f, in.Answer)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	warns, err := preisWarnings(ctx, e, in, f)
	if err != nil {
		return RunOutput{}, err
	}
	return finishCheck(ctx, e, in, f, warns, answered, "Preis und Stammdaten ohne Auffälligkeit.")
}

func preisWarnings(ctx context.Context, e *Env, in RunInput, f Fields) ([]FieldWarning, error) {
	docType := docTypeOf(f, in.Meta)
	if e == nil || e.Deps.KB == nil {
		return nil, errors.New("Die Wissensbasis ist nicht angebunden.")
	}
	if docType == "" {
		return nil, nil
	}
	party := partyName(f)
	if party == "" {
		return nil, nil
	}
	docs, err := documentsOfType(ctx, e, docType)
	if err != nil {
		return nil, err
	}
	curIBAN := normCompact(fieldValue(f, "iban"))
	curUID := normCompact(fieldValue(f, "uid"))
	curBrutto, hasBrutto := parseMoney(fieldValue(f, "brutto"))
	var warns []FieldWarning
	var sum float64
	var n int
	var priceRef string
	ibanHit, uidHit := false, false
	for _, d := range docs {
		if d.ID == "" || d.ID == in.Meta.DocID {
			continue
		}
		if d.Type != nil && *d.Type != docType {
			continue
		}
		data := docFieldMap(d)
		if !strings.EqualFold(partyOfMap(data), party) {
			continue
		}
		if !ibanHit && curIBAN != "" {
			if prev := normCompact(data["iban"]); prev != "" && prev != curIBAN {
				warns = append(warns, FieldWarning{
					Kind: "iban", Severity: sevKritisch, Field: "iban",
					Text: "Achtung: IBAN hat sich gegenüber früherem Beleg geändert!", RefDocID: d.ID,
				})
				ibanHit = true
			}
		}
		if !uidHit && curUID != "" {
			if prev := normCompact(data["uid"]); prev != "" && prev != curUID {
				warns = append(warns, FieldWarning{
					Kind: "uid", Severity: sevKritisch, Field: "uid",
					Text: "Achtung: UID hat sich gegenüber früherem Beleg geändert!", RefDocID: d.ID,
				})
				uidHit = true
			}
		}
		if prev, ok := parseMoney(data["brutto"]); ok && prev > 0 {
			sum += prev
			n++
			if priceRef == "" {
				priceRef = d.ID
			}
		}
	}
	if hasBrutto && curBrutto > 0 && n > 0 {
		mean := sum / float64(n)
		pct := (curBrutto - mean) / mean * 100
		blockPct := num(in.Params, "block_prozent", 25)
		warnPct := num(in.Params, "warn_prozent", 5)
		switch {
		case pct >= blockPct-1e-9:
			warns = append(warns, FieldWarning{
				Kind: "preis", Severity: sevWarnung, Field: "brutto", RefDocID: priceRef,
				Text: fmt.Sprintf("Starker Preisanstieg: +%s %% gegenüber Durchschnitt %s desselben Lieferanten", formatPct(pct), formatEuro(mean)),
			})
		case pct >= warnPct-1e-9:
			warns = append(warns, FieldWarning{
				Kind: "preis", Severity: sevHinweis, Field: "brutto", RefDocID: priceRef,
				Text: fmt.Sprintf("Preiserhöhung erkannt: +%s %% gegenüber früherem Schnitt %s", formatPct(pct), formatEuro(mean)),
			})
		}
	}
	return warns, nil
}

func runRegelWeiche(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	f, answered, abort := consumeAnswer(f, in.Answer)
	if abort {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	// Default für diesen Baustein ist „immer“, falls die Engine die Spec-Defaults nicht einsetzt.
	if _, ok := in.Params["blockieren"]; !ok {
		if in.Params == nil {
			in.Params = map[string]any{}
		}
		in.Params["blockieren"] = "immer"
	}
	var warns []FieldWarning
	if regelTrifft(f, in.Params) {
		feld := str(in.Params, "feld", "brutto")
		text := str(in.Params, "hinweis", "Betrag über Prüfgrenze")
		warns = append(warns, FieldWarning{Kind: "regel", Severity: sevKritisch, Field: feld, Text: text})
	}
	return finishCheck(ctx, e, in, f, warns, answered, "Regel trifft nicht zu.")
}

func regelTrifft(f Fields, params map[string]any) bool {
	feld := str(params, "feld", "brutto")
	op := str(params, "operator", ">")
	wert := str(params, "wert", "500")
	ist := fieldValue(f, feld)
	if ist == "" || wert == "" {
		return false
	}
	if op == "enthaelt" {
		return strings.Contains(strings.ToLower(ist), strings.ToLower(wert))
	}
	left, okL := parseMoney(ist)
	right, okR := parseMoney(wert)
	if op == "=" && (!okL || !okR) {
		return strings.EqualFold(ist, strings.TrimSpace(wert))
	}
	if !okL || !okR {
		return false
	}
	switch op {
	case ">":
		return left > right
	case ">=":
		return left >= right
	case "<":
		return left < right
	case "<=":
		return left <= right
	case "=":
		return cents(left) == cents(right)
	default:
		return false
	}
}

func documentsOfType(ctx context.Context, e *Env, docType string) ([]core.KBDocument, error) {
	if e == nil || e.Deps.KB == nil {
		return nil, errors.New("Die Wissensbasis ist nicht angebunden.")
	}
	const page = 200
	var all []core.KBDocument
	for offset := 0; offset <= 5000; offset += page {
		batch, err := e.Deps.KB.ListDocuments(ctx, docType, page, offset)
		if err != nil {
			return nil, fmt.Errorf("Belege ließen sich nicht lesen: %w", err)
		}
		all = append(all, batch...)
		if len(batch) < page {
			return all, nil
		}
	}
	return all, nil
}

func docFieldMap(d core.KBDocument) map[string]string {
	if d.Fields == nil || d.Fields.Data == nil {
		return map[string]string{}
	}
	return d.Fields.Data
}

func docLabel(d core.KBDocument) string {
	if t := strings.TrimSpace(d.Title); t != "" {
		return t
	}
	return d.ID
}

func renditionHasSHA(d core.KBDocument, hash string) bool {
	hash = strings.ToLower(hash)
	for _, r := range d.Renditions["original"] {
		if strings.EqualFold(r.SHA256, hash) {
			return true
		}
	}
	return false
}

func blobSHA(ctx context.Context, e *Env, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if e != nil && e.Deps.Blobs != nil {
		if data, _, err := e.Deps.Blobs.Get(ctx, ref); err == nil {
			sum := sha256.Sum256(data)
			return hex.EncodeToString(sum[:])
		}
	}
	s := strings.TrimPrefix(ref, "blob:")
	if s == "" || strings.ContainsAny(s, ":/ ") {
		return ""
	}
	return strings.ToLower(s)
}

func sameDate(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	return normalize("datum", a) == normalize("datum", b)
}

func sameMoney(a, b string) bool {
	fa, oka := parseMoney(a)
	fb, okb := parseMoney(b)
	if !oka || !okb {
		return false
	}
	return cents(fa) == cents(fb)
}
