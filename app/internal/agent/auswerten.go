package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

const (
	maxAuswertenBelege     = 50
	maxAuswertenGruppenIDs = 20
)

// heuteISO is the business date in Vienna, so „dieses Quartal“ does not
// flip at 01:00 Central European Time.
func heuteISO() string {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		loc = time.Local
	}
	return time.Now().In(loc).Format("2006-01-02")
}

// jaNein accepts true/false and the short forms a model tends to send.
type jaNein bool

func (b *jaNein) UnmarshalJSON(data []byte) error {
	switch strings.Trim(strings.ToLower(string(bytes.TrimSpace(data))), `"`) {
	case "true", "1", "ja", "yes", "wahr":
		*b = true
	default:
		*b = false
	}
	return nil
}

func (s *Service) toolKBAuswerten() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name: "kb_auswerten",
			Description: "Zählt oder rechnet centgenau. typ ist optional (leer: Rechnung und Kassenbon bzw. jeder Typ mit dem Betragsfeld). " +
				"von und bis (JJJJ-MM-TT, einschließlich) grenzen datum ein. stichwort oder suche: ein Wort, mehrere mit | oder als Liste (Oder), " +
				"groß/klein egal, in Titel, Feldwerten und erkanntem Text. mitarbeiter und abteilung grenzen zusätzlich ein (Und) " +
				"und lesen details._mitarbeiter bzw. details._abteilung, sonst Felder und den Volltext. " +
				"nur_mit_warnungen lässt nur Belege mit Prüfhinweisen. min_betrag und max_betrag grenzen betrag_feld ein. " +
				"feld_fehlt verlangt ein leeres Feld, zum Beispiel uid. filter bleibt {feld, op, wert}. " +
				"aggregat: anzahl, summe, min, max, mittel. betrag_feld ist brutto (Vorgabe), netto, ust oder trinkgeld; feld gilt ebenso. " +
				"gruppieren_nach: monat (JJJJ-MM), kategorie, lieferant (inkl. Händler), haendler, zahlungsart, typ, waehrung, abteilung, mitarbeiter oder ein Feld, auch datum:monat und datum:jahr. " +
				"Gruppen stehen nach dem Wert absteigend. Mehrere Währungen werden nicht zu einer Summe vermischt. " +
				"Das Ergebnis nennt heute (JJJJ-MM-TT) und die Dokumente mit doc_id (höchstens 50).",
			Parameters: schema(`{"type":"object","properties":{
				"typ":{"type":"string","description":"Dokumententyp. Leer: Rechnungen und Kassenbons bzw. alle Typen mit dem Betragsfeld"},
				"von":{"type":"string","description":"frühestes Datum JJJJ-MM-TT, einschließlich"},
				"bis":{"type":"string","description":"spätestes Datum JJJJ-MM-TT, einschließlich"},
				"stichwort":{"description":"Suchwort, mehrere mit | oder als Liste (Oder)"},
				"suche":{"description":"wie stichwort"},
				"mitarbeiter":{"type":"string","description":"Name oder Kürzel, muss zusätzlich vorkommen (details._mitarbeiter, sonst Feld oder Volltext)"},
				"abteilung":{"type":"string","description":"Abteilung, muss zusätzlich vorkommen (details._abteilung, sonst Feld oder Volltext)"},
				"nur_mit_warnungen":{"type":"boolean","description":"nur Belege mit Prüfhinweisen"},
				"min_betrag":{"description":"Betrag mindestens, bezogen auf betrag_feld"},
				"max_betrag":{"description":"Betrag höchstens"},
				"feld_fehlt":{"description":"Feld muss leer sein, Name oder Liste"},
				"filter":{"type":"array","items":{"type":"object","properties":{
					"feld":{"type":"string"},"op":{"type":"string"},"wert":{"type":["string","number"]}},"required":["feld","op"]}},
				"aggregat":{"type":"string","enum":["anzahl","summe","min","max","mittel"]},
				"feld":{"type":"string","description":"Feld der Rechnung, alternativ zu betrag_feld"},
				"betrag_feld":{"type":"string","description":"brutto, netto, ust, trinkgeld oder betrag. Vorgabe brutto"},
				"gruppieren_nach":{"type":"string","description":"monat, kategorie, lieferant, haendler, zahlungsart, typ, waehrung, abteilung, mitarbeiter oder ein Feld"}},
				"required":["aggregat"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			return s.runKBAuswerten(ctx, rc, args)
		},
	}
}

type auswertenArgs struct {
	Typ         string          `json:"typ"`
	Filter      []filterArg     `json:"filter"`
	Aggregat    string          `json:"aggregat"`
	Feld        string          `json:"feld"`
	BetragFeld  string          `json:"betrag_feld"`
	Gruppe      string          `json:"gruppieren_nach"`
	Von         string          `json:"von"`
	Bis         string          `json:"bis"`
	Stichwort   json.RawMessage `json:"stichwort"`
	Suche       json.RawMessage `json:"suche"`
	Mitarbeiter string          `json:"mitarbeiter"`
	Abteilung   string          `json:"abteilung"`
	NurWarnung  jaNein          `json:"nur_mit_warnungen"`
	MinBetrag   json.RawMessage `json:"min_betrag"`
	MaxBetrag   json.RawMessage `json:"max_betrag"`
	FeldFehlt   json.RawMessage `json:"feld_fehlt"`
}

func (s *Service) runKBAuswerten(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
	if s.deps.KB == nil {
		return nil, "", fmt.Errorf("Die Wissensbasis ist nicht angebunden.")
	}
	var a auswertenArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, "", fmt.Errorf("Die Argumente passen nicht zum Schema: %v", err)
	}
	a.Aggregat = strings.ToLower(strings.TrimSpace(a.Aggregat))
	a.Typ = strings.TrimSpace(a.Typ)
	a.Mitarbeiter = strings.TrimSpace(a.Mitarbeiter)
	a.Abteilung = strings.TrimSpace(a.Abteilung)
	switch a.Aggregat {
	case "anzahl", "summe", "min", "max", "mittel":
	default:
		return nil, "", fmt.Errorf("Unbekanntes Aggregat „%s“. Erlaubt: anzahl, summe, min, max, mittel.", a.Aggregat)
	}
	von, err := isoDate(a.Von)
	if err != nil {
		return nil, "", err
	}
	bis, err := isoDate(a.Bis)
	if err != nil {
		return nil, "", err
	}
	if von != "" && bis != "" && von > bis {
		return nil, "", fmt.Errorf("von (%s) liegt nach bis (%s).", von, bis)
	}
	terms, err := parseTerms(a.Stichwort)
	if err != nil {
		return nil, "", err
	}
	more, err := parseTerms(a.Suche)
	if err != nil {
		return nil, "", err
	}
	terms = dedupeTerms(append(terms, more...))
	fehlt, err := parseFeldFehlt(a.FeldFehlt)
	if err != nil {
		return nil, "", err
	}
	minR, minSet, err := ratFromRaw(a.MinBetrag)
	if err != nil {
		return nil, "", err
	}
	maxR, maxSet, err := ratFromRaw(a.MaxBetrag)
	if err != nil {
		return nil, "", err
	}
	if minSet && maxSet && minR.Cmp(maxR) > 0 {
		return nil, "", fmt.Errorf("min_betrag liegt über max_betrag.")
	}

	amountField := strings.TrimSpace(a.Feld)
	if bf := strings.TrimSpace(a.BetragFeld); bf != "" {
		amountField = bf
	}
	if amountField == "" && a.Aggregat != "anzahl" {
		amountField = "brutto"
	}
	thresholdField := amountField
	if (minSet || maxSet) && thresholdField == "" {
		thresholdField = "brutto"
	}
	groupField, groupMode, groupLabel := normalizeGroup(a.Gruppe)

	if known, names := s.knownFields(ctx, a.Typ); known != nil {
		check := []string{}
		if amountField != "" {
			check = append(check, amountField)
		}
		if thresholdField != "" && thresholdField != amountField {
			check = append(check, thresholdField)
		}
		for _, f := range a.Filter {
			check = append(check, f.Feld)
		}
		check = append(check, fehlt...)
		if groupField != "" && !virtualGroup(groupField) {
			check = append(check, groupField)
		}
		if err := requireKnownFields(known, names, a.Typ, check); err != nil {
			return nil, "", err
		}
	}

	docs, err := s.allDocuments(ctx, a.Typ)
	if err != nil {
		return nil, "", err
	}
	restrict := a.Typ == "" && (amountField != "" || minSet || maxSet)
	scopeField := amountField
	if scopeField == "" {
		scopeField = thresholdField
	}

	type kept struct {
		d    core.KBDocument
		raw  string
		val  *big.Rat
		ok   bool
		text string
		bits []string
	}
	var rows []kept
	for _, d := range docs {
		if !inAmountScope(d, a.Typ, scopeField, restrict) {
			continue
		}
		datum, _ := fieldOf(d, "datum")
		if !datumInRange(datum, von, bis) {
			continue
		}
		text, bits := docSearchText(d)
		if len(terms) > 0 && !matchesAnyTerm(text, terms) {
			continue
		}
		if a.Mitarbeiter != "" && !matchesMeta(d, "_mitarbeiter", "mitarbeiter", a.Mitarbeiter, text) {
			continue
		}
		if a.Abteilung != "" && !matchesMeta(d, "_abteilung", "abteilung", a.Abteilung, text) {
			continue
		}
		if a.NurWarnung && len(warningTexts(d)) == 0 {
			continue
		}
		if !fieldsMissing(d, fehlt) {
			continue
		}
		okFilter := true
		for _, f := range a.Filter {
			m, err := f.matches(d)
			if err != nil {
				return nil, "", err
			}
			if !m {
				okFilter = false
				break
			}
		}
		if !okFilter {
			continue
		}
		raw, val, okAmt := readAmount(d, thresholdField)
		if amountField != "" && amountField != thresholdField {
			raw, val, okAmt = readAmount(d, amountField)
		}
		if !withinAmount(val, okAmt, minR, maxR) {
			continue
		}
		rows = append(rows, kept{d: d, raw: raw, val: val, ok: okAmt, text: text, bits: bits})
	}

	currencies := map[string]struct{}{}
	for _, row := range rows {
		if !row.ok {
			continue
		}
		if c := currencyOf(row.d); c != "" {
			currencies[c] = struct{}{}
		}
	}
	autoSplit := false
	if groupField == "" && a.Aggregat != "anzahl" && len(currencies) > 1 {
		groupField, groupMode, groupLabel = "waehrung", "", "waehrung"
		autoSplit = true
	}

	type beleg struct {
		DocID      string   `json:"doc_id"`
		Titel      string   `json:"titel"`
		Wert       string   `json:"wert,omitempty"`
		Datum      string   `json:"datum,omitempty"`
		Waehrung   string   `json:"waehrung,omitempty"`
		Ausschnitt string   `json:"ausschnitt,omitempty"`
		Hinweise   []string `json:"hinweise,omitempty"`
	}
	type group struct {
		n        int
		nValue   int
		sum      *big.Rat
		min, max *big.Rat
		docIDs   []string
		curs     map[string]struct{}
	}
	groups := map[string]*group{}
	belege := []beleg{}
	ohneWert := 0
	for _, row := range rows {
		d := row.d
		key := ""
		if groupField != "" {
			key = groupKey(d, groupField, groupMode)
		}
		g := groups[key]
		if g == nil {
			g = &group{sum: new(big.Rat), curs: map[string]struct{}{}}
			groups[key] = g
		}
		g.n++
		if c := currencyOf(d); c != "" {
			g.curs[c] = struct{}{}
		}
		inGroup := false
		if len(g.docIDs) < maxAuswertenGruppenIDs {
			g.docIDs = append(g.docIDs, d.ID)
			inGroup = true
		}
		if a.Aggregat != "anzahl" {
			if !row.ok {
				ohneWert++
			} else {
				g.nValue++
				g.sum.Add(g.sum, row.val)
				if g.min == nil || row.val.Cmp(g.min) < 0 {
					g.min = new(big.Rat).Set(row.val)
				}
				if g.max == nil || row.val.Cmp(g.max) > 0 {
					g.max = new(big.Rat).Set(row.val)
				}
			}
		}
		inList := false
		if len(belege) < maxAuswertenBelege {
			datum, _ := fieldOf(d, "datum")
			snip := append([]string{}, terms...)
			if a.Mitarbeiter != "" {
				snip = append(snip, a.Mitarbeiter)
			}
			if a.Abteilung != "" {
				snip = append(snip, a.Abteilung)
			}
			item := beleg{
				DocID: d.ID, Titel: clip(d.Title, 80), Wert: row.raw,
				Datum: strings.TrimSpace(datum), Waehrung: currencyOf(d),
				Ausschnitt: snippetFor(row.bits, snip), Hinweise: warningTexts(d),
			}
			belege = append(belege, item)
			inList = true
		}
		if rc != nil && (inList || (groupField != "" && inGroup)) {
			rc.See(d.ID, d.Title, citeFields(d, amountField))
		}
	}

	value := func(g *group) (machine, human string) {
		if g == nil {
			g = &group{sum: new(big.Rat)}
		}
		switch a.Aggregat {
		case "anzahl":
			return fmt.Sprint(g.n), fmt.Sprint(g.n)
		case "summe":
			return decimalString(g.sum), decimalDE(g.sum)
		case "min":
			if g.min == nil {
				return "", "–"
			}
			return decimalString(g.min), decimalDE(g.min)
		case "max":
			if g.max == nil {
				return "", "–"
			}
			return decimalString(g.max), decimalDE(g.max)
		default:
			if g.nValue == 0 {
				return "", "–"
			}
			m := new(big.Rat).Quo(new(big.Rat).Set(g.sum), new(big.Rat).SetInt64(int64(g.nValue)))
			return decimalString(m), decimalDE(m)
		}
	}
	rank := func(g *group) *big.Rat {
		switch a.Aggregat {
		case "anzahl":
			return new(big.Rat).SetInt64(int64(g.n))
		case "min":
			if g.min == nil {
				return new(big.Rat)
			}
			return g.min
		case "max":
			if g.max == nil {
				return new(big.Rat)
			}
			return g.max
		case "mittel":
			if g.nValue == 0 {
				return new(big.Rat)
			}
			return new(big.Rat).Quo(new(big.Rat).Set(g.sum), new(big.Rat).SetInt64(int64(g.nValue)))
		default:
			if g.sum == nil {
				return new(big.Rat)
			}
			return g.sum
		}
	}

	matched := len(rows)
	out := map[string]any{
		"typ": a.Typ, "aggregat": a.Aggregat, "heute": heuteISO(),
		"anzahl_dokumente": matched, "dokumente": belege, "abfrage": abfrageMap(a, amountField, von, bis, terms, groupLabel),
	}
	if amountField != "" {
		out["feld"] = amountField
		out["betrag_feld"] = amountField
	}
	if len(currencies) > 0 {
		out["waehrungen"] = mapKeys(currencies)
	}
	var notes []string
	if autoSplit {
		notes = append(notes, "Mehrere Währungen: Summen je Währung, nicht vermischt.")
	}
	if matched > len(belege) {
		notes = append(notes, fmt.Sprintf("Es sind nur die ersten %d von %d Dokumenten aufgeführt.", len(belege), matched))
	}
	if len(notes) > 0 {
		out["hinweis"] = strings.Join(notes, " ")
	}
	if a.Aggregat != "anzahl" && ohneWert > 0 {
		out["ohne_lesbaren_wert"] = ohneWert
	}
	label := map[string]string{"anzahl": "Anzahl", "summe": "Summe", "min": "Kleinster Wert", "max": "Größter Wert", "mittel": "Mittelwert"}[a.Aggregat]
	if groupField == "" {
		g := groups[""]
		machine, human := value(g)
		out["wert"] = machine
		out["anzeige"] = human
		return out, fmt.Sprintf("%s %s aus %d Dokumenten", label, human, matched), nil
	}
	order := make([]string, 0, len(groups))
	for k := range groups {
		order = append(order, k)
	}
	sort.Slice(order, func(i, j int) bool {
		if c := rank(groups[order[i]]).Cmp(rank(groups[order[j]])); c != 0 {
			return c > 0
		}
		return order[i] < order[j]
	})
	list := make([]map[string]any, 0, len(order))
	for _, k := range order {
		g := groups[k]
		machine, human := value(g)
		item := map[string]any{
			"gruppe": k, "wert": machine, "anzeige": human, "anzahl_dokumente": g.n, "doc_ids": g.docIDs,
		}
		switch len(g.curs) {
		case 1:
			for c := range g.curs {
				item["waehrung"] = c
			}
		default:
			if len(g.curs) > 1 {
				item["waehrungen"] = mapKeys(g.curs)
			}
		}
		list = append(list, item)
	}
	out["gruppiert_nach"] = groupLabel
	out["gruppen"] = list
	summary := fmt.Sprintf("%s in %d Gruppen aus %d Dokumenten", label, len(list), matched)
	if autoSplit {
		summary = fmt.Sprintf("%s je Währung in %d Gruppen aus %d Dokumenten", label, len(list), matched)
	} else if len(list) > 0 {
		summary = fmt.Sprintf("%s in %d Gruppen aus %d Dokumenten, vorn %s: %s", label, len(list), matched, list[0]["gruppe"], list[0]["anzeige"])
	}
	return out, summary, nil
}

func abfrageMap(a auswertenArgs, amount, von, bis string, terms []string, group string) map[string]any {
	m := map[string]any{"aggregat": a.Aggregat}
	if a.Typ != "" {
		m["typ"] = a.Typ
	}
	if amount != "" {
		m["betrag_feld"] = amount
	}
	if von != "" {
		m["von"] = von
	}
	if bis != "" {
		m["bis"] = bis
	}
	if len(terms) > 0 {
		m["stichwort"] = terms
	}
	if a.Mitarbeiter != "" {
		m["mitarbeiter"] = a.Mitarbeiter
	}
	if a.Abteilung != "" {
		m["abteilung"] = a.Abteilung
	}
	if a.NurWarnung {
		m["nur_mit_warnungen"] = true
	}
	if group != "" {
		m["gruppieren_nach"] = group
	}
	return m
}

func (s *Service) knownFields(ctx context.Context, typ string) (map[string]bool, []string) {
	known := map[string]bool{"titel": true, "typ": true}
	var names []string
	collect := func(typeID string) bool {
		sc, err := s.deps.KB.GetSchema(ctx, typeID, 0)
		if err != nil || len(sc.Fields) == 0 {
			return false
		}
		for _, f := range sc.Fields {
			if !known[f.Key] {
				names = append(names, f.Key)
			}
			known[f.Key] = true
		}
		return true
	}
	if typ != "" {
		if !collect(typ) {
			return nil, nil
		}
		return known, names
	}
	types, err := s.deps.KB.ListTypes(ctx)
	if err != nil || len(types) == 0 {
		return nil, nil
	}
	found := false
	for _, t := range types {
		if collect(t.ID) {
			found = true
		}
	}
	if !found {
		return nil, nil
	}
	return known, names
}

func requireKnownFields(known map[string]bool, names []string, typ string, fields []string) error {
	if known == nil {
		return nil
	}
	listed := append([]string{}, names...)
	sort.Strings(listed)
	for _, u := range fields {
		u = strings.TrimSpace(u)
		if u == "" || known[u] {
			continue
		}
		if typ == "" {
			return fmt.Errorf("Das Feld „%s“ gibt es in keinem Dokumententyp. Vorhandene Felder: %s, titel.", u, strings.Join(listed, ", "))
		}
		return fmt.Errorf("Das Feld „%s“ gibt es im Typ „%s“ nicht. Vorhandene Felder: %s, titel.", u, typ, strings.Join(listed, ", "))
	}
	return nil
}

func virtualGroup(field string) bool {
	switch field {
	case "lieferant", "haendler", "kategorie", "zahlungsart", "typ", "waehrung", "titel", "abteilung", "mitarbeiter":
		return true
	default:
		return false
	}
}

func normalizeGroup(g string) (field, mode, label string) {
	g = strings.TrimSpace(g)
	if g == "" {
		return "", "", ""
	}
	low := strings.ToLower(g)
	switch low {
	case "monat":
		return "datum", "monat", "monat"
	case "jahr":
		return "datum", "jahr", "jahr"
	case "lieferant", "haendler", "kategorie", "zahlungsart", "typ", "waehrung", "abteilung", "mitarbeiter":
		return low, "", low
	}
	field, mode, _ = strings.Cut(g, ":")
	field = strings.TrimSpace(field)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if strings.EqualFold(field, "datum") && (mode == "monat" || mode == "jahr") {
		return "datum", mode, "datum:" + mode
	}
	return field, mode, g
}

func groupKey(d core.KBDocument, field, mode string) string {
	var key string
	switch field {
	case "lieferant":
		key = firstValue(d, "lieferant", "haendler", "aussteller", "absender")
	case "haendler":
		key = firstValue(d, "haendler", "lieferant", "aussteller")
	case "typ":
		key = docType(d)
	case "waehrung":
		key = currencyOf(d)
	case "abteilung":
		key = metaOrText(d, "_abteilung", "abteilung", knownAbteilungen)
	case "mitarbeiter":
		key = metaOrText(d, "_mitarbeiter", "mitarbeiter", knownStaff)
	default:
		key, _ = fieldOf(d, field)
		if mode == "monat" && len(key) >= 7 {
			key = key[:7]
		}
		if mode == "jahr" && len(key) >= 4 {
			key = key[:4]
		}
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "(leer)"
	}
	return key
}

func firstValue(d core.KBDocument, keys ...string) string {
	for _, k := range keys {
		if v, ok := fieldOf(d, k); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func currencyOf(d core.KBDocument) string {
	v, _ := fieldOf(d, "waehrung")
	return strings.ToUpper(strings.TrimSpace(v))
}

func typesForAmount(field string) map[string]bool {
	switch field {
	case "brutto", "netto", "ust", "steuersatz", "waehrung", "zahlungsart", "kategorie", "positionen", "uid":
		return map[string]bool{"rechnung": true, "kassenbon": true}
	case "trinkgeld", "haendler", "bon_nummer", "filiale_adresse", "uhrzeit":
		return map[string]bool{"kassenbon": true}
	case "lieferant", "rechnungsnummer", "faellig_am", "lieferant_adresse", "iban", "bic":
		return map[string]bool{"rechnung": true}
	case "frist", "betreff", "absender", "aktenzeichen":
		return map[string]bool{"brief": true}
	case "betrag":
		return map[string]bool{"sonstiges": true}
	default:
		return nil
	}
}

func inAmountScope(d core.KBDocument, typ, field string, restrict bool) bool {
	if typ != "" && docType(d) != typ {
		return false
	}
	if !restrict || field == "" {
		return true
	}
	if typesForAmount(field)[docType(d)] {
		return true
	}
	if v, ok := fieldOf(d, field); ok && strings.TrimSpace(v) != "" {
		return true
	}
	if typesForAmount(field) == nil {
		_, ok := fieldOf(d, field)
		return ok
	}
	return false
}

func isoDate(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", fmt.Errorf("Datum „%s“ muss JJJJ-MM-TT sein.", s)
	}
	return s, nil
}

func datumInRange(datum, von, bis string) bool {
	if von == "" && bis == "" {
		return true
	}
	datum = strings.TrimSpace(datum)
	if len(datum) >= 10 && datum[4] == '-' {
		datum = datum[:10]
	}
	if len(datum) < 10 {
		return false
	}
	if von != "" && datum < von {
		return false
	}
	if bis != "" && datum > bis {
		return false
	}
	return true
}

func ratFromRaw(raw json.RawMessage) (*big.Rat, bool, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false, nil
	}
	s := string(raw)
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, false, fmt.Errorf("Der Betrag ist ungültig.")
		}
	}
	r, ok := parseDecimal(s)
	if !ok {
		return nil, false, fmt.Errorf("Der Betrag „%s“ ist keine Zahl.", s)
	}
	return r, true, nil
}

func readAmount(d core.KBDocument, field string) (string, *big.Rat, bool) {
	if field == "" {
		return "", nil, false
	}
	raw, _ := fieldOf(d, field)
	raw = strings.TrimSpace(raw)
	v, ok := parseDecimal(raw)
	return raw, v, ok
}

func withinAmount(v *big.Rat, ok bool, minR, maxR *big.Rat) bool {
	if minR == nil && maxR == nil {
		return true
	}
	if !ok || v == nil {
		return false
	}
	if minR != nil && v.Cmp(minR) < 0 {
		return false
	}
	if maxR != nil && v.Cmp(maxR) > 0 {
		return false
	}
	return true
}

func parseTerms(raw json.RawMessage) ([]string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] == '[' {
		var many []string
		if err := json.Unmarshal(raw, &many); err != nil {
			return nil, fmt.Errorf("stichwort muss ein Text oder eine Liste von Texten sein.")
		}
		var out []string
		for _, s := range many {
			out = append(out, splitTerms(s)...)
		}
		return dedupeTerms(out), nil
	}
	if raw[0] == '"' {
		var one string
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, fmt.Errorf("stichwort muss ein Text oder eine Liste von Texten sein.")
		}
		return dedupeTerms(splitTerms(one)), nil
	}
	return nil, fmt.Errorf("stichwort muss ein Text oder eine Liste von Texten sein.")
}

func splitTerms(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == '|' || r == '\n' }) {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseFeldFehlt(raw json.RawMessage) ([]string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []string
	switch raw[0] {
	case '[':
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("feld_fehlt muss ein Feldname oder eine Liste von Feldnamen sein.")
		}
	case '"':
		var one string
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, fmt.Errorf("feld_fehlt muss ein Feldname oder eine Liste von Feldnamen sein.")
		}
		items = []string{one}
	default:
		return nil, fmt.Errorf("feld_fehlt muss ein Feldname oder eine Liste von Feldnamen sein.")
	}
	var out []string
	for _, item := range items {
		for _, part := range strings.FieldsFunc(item, func(r rune) bool { return r == '|' || r == ',' }) {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return dedupeTerms(out), nil
}

func dedupeTerms(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range in {
		t = strings.TrimSpace(t)
		k := strings.ToLower(t)
		if t == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	return out
}

func matchesAnyTerm(hay string, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	for _, t := range terms {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && strings.Contains(hay, t) {
			return true
		}
	}
	return false
}

func docSearchText(d core.KBDocument) (string, []string) {
	parts := []string{d.Title}
	if d.Fields != nil {
		keys := make([]string, 0, len(d.Fields.Data))
		for k := range d.Fields.Data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, d.Fields.Data[k])
		}
		if d.Fields.OCRText != "" {
			parts = append(parts, d.Fields.OCRText)
		}
		for _, key := range []string{"_abteilung", "_mitarbeiter", "_slug"} {
			if v := detailString(d, key); v != "" {
				parts = append(parts, v)
			}
		}
		unknown := make([]string, 0)
		for _, v := range unknownFields(d) {
			unknown = append(unknown, v)
		}
		sort.Strings(unknown)
		parts = append(parts, unknown...)
	}
	return strings.ToLower(strings.Join(parts, "\n")), parts
}

func snippetFor(parts, terms []string) string {
	if len(terms) == 0 {
		return ""
	}
	var lows []string
	for _, t := range terms {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" {
			lows = append(lows, t)
		}
	}
	for _, part := range parts {
		low := strings.ToLower(part)
		for _, term := range lows {
			i := strings.Index(low, term)
			if i < 0 {
				continue
			}
			start := 0
			if j := strings.LastIndex(part[:i], "\n"); j >= 0 {
				start = j + 1
			}
			line := part[start:]
			if j := strings.Index(part[i:], "\n"); j >= 0 {
				line = part[start : i+j]
			}
			return clip(strings.TrimSpace(line), 160)
		}
	}
	return ""
}

func fieldsMissing(d core.KBDocument, names []string) bool {
	for _, name := range names {
		v, _ := fieldOf(d, name)
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

var knownAbteilungen = []string{
	"Geschäftsführung", "Buchhaltung", "Werkstatt", "Vertrieb", "Personal", "Lager", "IT",
}

var knownStaff = []string{
	"Peter Müller (PM)",
	"Anna Klein (AK)",
	"Markus Koch (MK)",
	"Sabine Lindner (SL)",
}

func detailString(d core.KBDocument, key string) string {
	raw := detailsRaw(d, key)
	if len(bytes.TrimSpace(raw)) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

func matchesMeta(d core.KBDocument, detailKey, fieldKey, want, text string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return true
	}
	if v := detailString(d, detailKey); v != "" && containsTerm(v, want) {
		return true
	}
	if v, ok := fieldOf(d, fieldKey); ok && containsTerm(v, want) {
		return true
	}
	return matchesAnyTerm(text, []string{want})
}

func metaOrText(d core.KBDocument, detailKey, fieldKey string, known []string) string {
	if v := detailString(d, detailKey); v != "" {
		return v
	}
	if v, ok := fieldOf(d, fieldKey); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	_, parts := docSearchText(d)
	blob := strings.Join(parts, "\n")
	for _, k := range known {
		if containsTerm(blob, k) {
			return k
		}
		if code := staffCode(k); code != "" && code != k && containsTerm(blob, code) {
			return k
		}
	}
	return ""
}

func staffCode(name string) string {
	i := strings.LastIndex(name, "(")
	j := strings.LastIndex(name, ")")
	if i >= 0 && j > i+1 {
		return name[i+1 : j]
	}
	return ""
}

func containsTerm(hay, term string) bool {
	hay = strings.ToLower(hay)
	term = strings.ToLower(strings.TrimSpace(term))
	if term == "" {
		return false
	}
	if len([]rune(term)) <= 3 {
		return containsWord(hay, term)
	}
	return strings.Contains(hay, term)
}

func containsWord(hay, word string) bool {
	for _, part := range strings.FieldsFunc(hay, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == 'ä' || r == 'ö' || r == 'ü' || r == 'ß')
	}) {
		if part == word {
			return true
		}
	}
	return false
}

func detailsRaw(d core.KBDocument, key string) json.RawMessage {
	if d.Fields == nil || len(d.Fields.Details) == 0 {
		return nil
	}
	var det map[string]json.RawMessage
	if json.Unmarshal(d.Fields.Details, &det) != nil {
		return nil
	}
	return det[key]
}

func warningTexts(d core.KBDocument) []string {
	raw := detailsRaw(d, "_warnungen")
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var texts []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(texts) >= 3 {
			return
		}
		texts = append(texts, clip(s, 120))
	}
	var asStrings []string
	if json.Unmarshal(raw, &asStrings) == nil && len(asStrings) > 0 {
		for _, s := range asStrings {
			add(s)
		}
		return texts
	}
	var asObjs []map[string]any
	if json.Unmarshal(raw, &asObjs) == nil && len(asObjs) > 0 {
		for _, o := range asObjs {
			switch {
			case textOf(o["title"]) != "":
				add(textOf(o["title"]))
			case textOf(o["text"]) != "":
				add(textOf(o["text"]))
			case textOf(o["detail"]) != "":
				add(textOf(o["detail"]))
			default:
				add(string(mustJSON(o)))
			}
		}
		if len(texts) > 0 {
			return texts
		}
	}
	s := strings.TrimSpace(string(raw))
	if s != "" && s != "null" && s != "[]" && s != "{}" {
		add(s)
	}
	return texts
}

func textOf(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func citeFields(d core.KBDocument, amount string) map[string]string {
	out := map[string]string{}
	keys := []string{amount, "datum", "waehrung", "lieferant", "haendler", "kategorie", "zahlungsart", "brutto", "netto", "ust", "trinkgeld", "frist", "uid"}
	seen := map[string]bool{}
	for _, k := range keys {
		if k == "" || seen[k] || k == "titel" || k == "typ" {
			continue
		}
		seen[k] = true
		if v, ok := fieldOf(d, k); ok && strings.TrimSpace(v) != "" {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

func mapKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
