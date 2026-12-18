package blocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"skanu/app/internal/core"
	"skanu/app/internal/imaging"
	"skanu/app/internal/vision"
)

func init() {
	impls["text_erkennen"] = runText
	impls["typ_bestimmen"] = runTyp
	impls["typ_weiche"] = runTypWeiche
	impls["felder_auslesen"] = runFelder
	impls["rueckfrage"] = runRueckfrage
	impls["schema_pruefen"] = runPruefen
	impls["ablegen"] = runAblegen
	impls["export_erzeugen"] = runExport
}

// FallbackType is where unclear documents go.
const FallbackType = "sonstiges"

func readText(v Value) TextData {
	var t TextData
	_ = json.Unmarshal(v.Data, &t)
	return t
}

func readFields(v Value) Fields {
	var f Fields
	_ = json.Unmarshal(loosenFieldValues(v.Data), &f)
	if f.Fields == nil {
		f.Fields = map[string]Field{}
	}
	return f
}

// absent ist wahr, wenn nichts extrahiert wurde.
// "0", "0.00" und "0,00" sind Werte, null und "" nicht.
func absent(v string) bool {
	return strings.TrimSpace(v) == ""
}

// loosenFieldValues macht aus einer JSON-Zahl im Feldwert eine Zeichenkette.
// So bleibt 0 erhalten und wird nicht als leeres Pflichtfeld verworfen.
func loosenFieldValues(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return raw
	}
	fields, ok := root["fields"].(map[string]any)
	if !ok {
		return raw
	}
	changed := false
	for _, item := range fields {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		n, ok := obj["value"].(float64)
		if !ok {
			continue
		}
		obj["value"] = strconv.FormatFloat(n, 'f', -1, 64)
		changed = true
	}
	if !changed {
		return raw
	}
	b, err := json.Marshal(root)
	if err != nil {
		return raw
	}
	return b
}

// text_erkennen: PDF text layer if there is one, else Liquid (default), Grok,
// or automatic selection with fallback. Without a key the text stays empty and
// the question node takes over.
func runText(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	out := func(t TextData) (RunOutput, error) {
		note := t.Note
		if note == "" {
			note = fmt.Sprintf("%d Zeichen über %s.", len([]rune(t.Text)), t.Provider)
		}
		return RunOutput{Outputs: map[string]Value{"text": {Type: TText, Data: JSON(t)}}, Note: note}, nil
	}
	if data, mime, err := e.Deps.Blobs.Get(ctx, in.Meta.FileRef); err == nil && imaging.Kind(data, mime) == "pdf" {
		if txt, err := imaging.PDFText(data); err == nil && len(strings.TrimSpace(txt)) >= 20 {
			return out(TextData{Text: txt, Provider: "pdf"})
		}
	}
	provider := strings.ToLower(strings.TrimSpace(str(in.Params, "provider", "liquid")))
	lang := str(in.Params, "sprache", "de")

	loadJPG := func() ([]byte, error) {
		img, err := e.loadImage(ctx, in.Inputs["bild"].Ref)
		if err != nil {
			return nil, err
		}
		return modelJPEG(img)
	}

	switch provider {
	case "grok":
		g := e.grokOCR()
		if g == nil {
			return out(TextData{Provider: "keiner", Note: "Kein LLM-Schlüssel hinterlegt, kein Text erkannt."})
		}
		jpg, err := loadJPG()
		if err != nil {
			return RunOutput{}, err
		}
		txt, err := g.OCR(ctx, jpg, lang)
		if err != nil {
			return out(TextData{Text: txt, Provider: "grok", Note: "Texterkennung ohne Ergebnis: " + err.Error()})
		}
		return out(TextData{Text: txt, Provider: "grok"})

	case "auto":
		liq := e.liquid()
		grok := e.grokOCR()
		if liq == nil && grok == nil {
			return out(TextData{Provider: "keiner", Note: "Weder Liquid- noch LLM-Schlüssel hinterlegt, kein Text erkannt."})
		}
		jpg, err := loadJPG()
		if err != nil {
			return RunOutput{}, err
		}
		preferGrok := e.Deps.Settings != nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(e.Deps.Settings.Get(core.SettingOCRModel))), "grok-")
		if preferGrok && grok != nil {
			txt, err := grok.OCR(ctx, jpg, lang)
			if err == nil {
				return out(TextData{Text: txt, Provider: "grok"})
			}
			if liq != nil {
				liq.OCRModel = ""
				if ltxt, lerr := liq.OCR(ctx, jpg, lang); lerr == nil {
					return out(TextData{Text: ltxt, Provider: "liquid"})
				}
			}
			return out(TextData{Text: txt, Provider: "grok", Note: "Texterkennung ohne Ergebnis: " + err.Error()})
		}
		if liq != nil {
			txt, err := liq.OCR(ctx, jpg, lang)
			if err == nil {
				return out(TextData{Text: txt, Provider: "liquid"})
			}
			if grok != nil {
				if gtxt, gerr := grok.OCR(ctx, jpg, lang); gerr == nil {
					return out(TextData{Text: gtxt, Provider: "grok"})
				}
			}
			return out(TextData{Text: txt, Provider: "liquid", Note: "Texterkennung ohne Ergebnis: " + err.Error()})
		}
		txt, err := grok.OCR(ctx, jpg, lang)
		if err != nil {
			return out(TextData{Text: txt, Provider: "grok", Note: "Texterkennung ohne Ergebnis: " + err.Error()})
		}
		return out(TextData{Text: txt, Provider: "grok"})

	default: // "liquid"
		c := e.liquid()
		if c == nil {
			return out(TextData{Provider: "keiner", Note: "Kein Liquid-Schlüssel hinterlegt, kein Text erkannt."})
		}
		jpg, err := loadJPG()
		if err != nil {
			return RunOutput{}, err
		}
		txt, err := c.OCR(ctx, jpg, lang)
		if err != nil {
			return out(TextData{Text: txt, Provider: "liquid", Note: "Texterkennung ohne Ergebnis: " + err.Error()})
		}
		return out(TextData{Text: txt, Provider: "liquid"})
	}
}

func (e *Env) typeList(ctx context.Context) ([]core.KBType, error) {
	if e.Deps.KB == nil {
		return nil, errors.New("Wissensbasis nicht angebunden")
	}
	return e.Deps.KB.ListTypes(ctx)
}

var typeHints = map[string]string{
	"rechnung":  "Rechnung, Invoice, Facture, Fattura, Gutschrift oder Abrechnung eines Lieferanten mit Rechnungsnummer, Netto, Umsatzsteuer/VAT und Bruttobetrag/Total",
	"kassenbon": "Kassenbon, Quittung, Receipt, Ticket de caisse oder Kassenzettel aus einem Geschäft oder Restaurant, oft schmal, mit Artikeln, Uhrzeit und Zahlungsart",
	"brief":     "Brief, Letter, Schreiben, Behördenbrief, Mahnung oder Mitteilung mit Absender, Empfänger, Betreff und Fließtext",
	"sonstiges": "Formular, Tabelle, Angebot, Offer, Quote, Kostenvoranschlag, Vertrag, Contract, Lieferschein, Dienstplan, Ausweis oder sonstiges Dokument",
}

var coreDocTypes = map[string]bool{"rechnung": true, "kassenbon": true, "brief": true, "sonstiges": true}

func givenTypePort(docType string) string {
	dt := strings.ToLower(strings.TrimSpace(docType))
	if coreDocTypes[dt] {
		return dt
	}
	return "sonstiges"
}

// typeCriteria describes every knowledge-base type for the classifier. A type
// the Schema-Kurator created gets its label and field names, and the catch-all
// „sonstiges“ no longer claims that kind of document.
func typeCriteria(ctx context.Context, e *Env, types []core.KBType) map[string]string {
	criteria := map[string]string{}
	var custom []string
	for _, t := range types {
		if h := typeHints[t.ID]; h != "" {
			criteria[t.ID] = h
			continue
		}
		label := strings.TrimSpace(t.Label)
		if label == "" {
			label = t.ID
		}
		custom = append(custom, strings.ToLower(label), strings.ToLower(t.ID))
		h := label + " (eigener Dokumenttyp)"
		if sc, err := e.schema(ctx, t.ID); err == nil && len(sc.Fields) > 0 {
			var names []string
			for _, f := range sc.Fields {
				n := f.Label
				if n == "" {
					n = f.Key
				}
				names = append(names, n)
				if len(names) == 10 {
					break
				}
			}
			h += " mit Angaben wie " + strings.Join(names, ", ")
		}
		criteria[t.ID] = h
	}
	if _, ok := criteria[FallbackType]; ok && len(custom) > 0 {
		var keep []string
		for _, term := range strings.Split(strings.TrimSuffix(typeHints[FallbackType], " oder sonstiges Dokument"), ", ") {
			lt := strings.ToLower(term)
			claimed := false
			for _, c := range custom {
				if strings.Contains(c, lt) || strings.Contains(lt, c) {
					claimed = true
					break
				}
			}
			if !claimed {
				keep = append(keep, term)
			}
		}
		criteria[FallbackType] = strings.Join(append(keep, "sonstiges Dokument"), ", ") +
			"; nur wenn keiner der eigenen Dokumenttypen passt"
	}
	return criteria
}

// classifyDocument asks the model which knowledge-base type the document is.
// Below the threshold DocType stays empty. A missing key does not return an error.
func classifyDocument(ctx context.Context, e *Env, in RunInput) (TypeData, string, error) {
	c := e.liquid()
	if c == nil {
		return TypeData{Provider: "keiner"}, "Kein Liquid-Schlüssel hinterlegt, Typ nicht bestimmt.", nil
	}
	types, err := e.typeList(ctx)
	if err != nil {
		return TypeData{Provider: "liquid"}, "Typen der Wissensbasis nicht lesbar: " + err.Error(), nil
	}
	criteria := typeCriteria(ctx, e, types)
	text := readText(in.Inputs["text"]).Text
	var jpg []byte
	if ref := in.Inputs["bild"].Ref; ref != "" {
		img, err := e.loadImage(ctx, ref)
		if err != nil {
			return TypeData{}, "", err
		}
		jpg, err = modelJPEG(img)
		if err != nil {
			return TypeData{}, "", err
		}
	}
	if text == "" && jpg == nil {
		return TypeData{Provider: "liquid"}, "Weder Text noch Bild, Typ nicht bestimmt.", nil
	}
	typ, conf, probs, err := c.Classify(ctx, text, jpg, criteria)
	if err != nil {
		return TypeData{Provider: "liquid"}, "Typ nicht bestimmt: " + err.Error(), nil
	}
	td := TypeData{Confidence: conf, Probabilities: probs, Provider: "liquid", Guess: typ}
	if conf >= num(in.Params, "schwelle", 0.6) {
		td.DocType = typ
		return td, fmt.Sprintf("Typ %s mit Sicherheit %.2f.", typ, conf), nil
	}
	return td, fmt.Sprintf("Typ unsicher (%s mit %.2f).", typ, conf), nil
}

// typ_bestimmen: ask the model which type of the knowledge base the document
// is. Below the threshold the type stays empty and DocType carries nothing.
func runTyp(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	td, note, err := classifyDocument(ctx, e, in)
	if err != nil {
		return RunOutput{}, err
	}
	return RunOutput{Outputs: map[string]Value{"typ": {Type: TTyp, Data: JSON(td)}}, DocType: td.DocType, Note: note}, nil
}

// typ_weiche fills exactly one type port. A type named at upload skips the model.
func runTypWeiche(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	if dt := strings.TrimSpace(in.Meta.DocType); dt != "" {
		port := givenTypePort(dt)
		docType := port
		if port == FallbackType {
			if types, err := e.typeList(ctx); err == nil {
				for _, t := range types {
					if strings.EqualFold(t.ID, dt) {
						docType = t.ID
					}
				}
			}
		}
		td := TypeData{DocType: docType, Confidence: 1, Provider: "vorgabe"}
		return RunOutput{Outputs: map[string]Value{port: {Type: TTyp, Data: JSON(td)}}, DocType: docType,
			Note: fmt.Sprintf("Typ %s wurde vorgegeben.", docType)}, nil
	}
	td, note, err := classifyDocument(ctx, e, in)
	if err != nil {
		return RunOutput{}, err
	}
	if td.DocType != "" && coreDocTypes[td.DocType] {
		return RunOutput{Outputs: map[string]Value{td.DocType: {Type: TTyp, Data: JSON(td)}}, DocType: td.DocType, Note: note}, nil
	}
	if td.DocType != "" {
		// Ein vom Schema-Kurator angelegter Typ läuft über den Sammelast
		// „sonstiges“, behält aber seinen eigenen Typ und damit sein Schema.
		return RunOutput{Outputs: map[string]Value{"sonstiges": {Type: TTyp, Data: JSON(td)}}, DocType: td.DocType,
			Note: note + " Eigener Typ, Felder über den Sammelast."}, nil
	}
	if note == "" {
		note = "Typ unsicher."
	}
	return RunOutput{Outputs: map[string]Value{"unsicher": {Type: TTyp, Data: JSON(td)}}, Note: note}, nil
}

func (e *Env) schema(ctx context.Context, docType string) (core.KBSchema, error) {
	if e.Deps.KB == nil {
		return core.KBSchema{}, errors.New("Wissensbasis nicht angebunden")
	}
	return e.Deps.KB.GetSchema(ctx, docType, 0)
}

// felder_auslesen: read the schema's fields with the model. All required
// fields above the threshold → output "sicher", else "unsicher".
func runFelder(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	docType := str(in.Params, "schema", "auto")
	if docType == FallbackType {
		// Am Sammelast gilt ein eigener, später angelegter Typ vor „sonstiges“.
		var td TypeData
		if v, ok := in.Inputs["typ"]; ok && json.Unmarshal(v.Data, &td) == nil && td.DocType != "" && !coreDocTypes[td.DocType] {
			docType = td.DocType
		}
	}
	if docType == "auto" {
		docType = ""
		var td TypeData
		if v, ok := in.Inputs["typ"]; ok && json.Unmarshal(v.Data, &td) == nil {
			docType = td.DocType
		}
		if docType == "" {
			docType = in.Meta.DocType
		}
	}
	schwelle := num(in.Params, "schwelle", 0.8)
	f := Fields{DocType: docType, Fields: map[string]Field{}}
	unsicher := func(reason, note string) (RunOutput, error) {
		f.Reason, f.Note = reason, note
		return RunOutput{Outputs: map[string]Value{"unsicher": {Type: TFelder, Data: JSON(f)}}, Note: note}, nil
	}
	if docType == "" {
		return unsicher("typ_unbekannt", "Der Dokumententyp steht nicht fest.")
	}
	sc, err := e.schema(ctx, docType)
	if err != nil && docType != FallbackType {
		docType = FallbackType
		f.DocType = FallbackType
		sc, err = e.schema(ctx, docType)
	}
	if err != nil {
		return unsicher("typ_unbekannt", fmt.Sprintf("Das Schema für %s ist nicht lesbar: %v", docType, err))
	}
	f.SchemaVersion = sc.Version
	var specs []vision.FieldSpec
	for _, sf := range sc.Fields {
		f.Fields[sf.Key] = Field{}
		specs = append(specs, vision.FieldSpec{Key: sf.Key, Label: sf.Label, Datatype: sf.Datatype, Hint: sf.Hint})
	}
	c := e.liquid()
	if c == nil {
		return unsicher("feld_fehlt", "Kein Liquid-Schlüssel hinterlegt, die Felder kommen aus der Rückfrage.")
	}
	text := readText(in.Inputs["text"]).Text
	var jpg []byte
	if img, err := e.loadImage(ctx, in.Inputs["bild"].Ref); err == nil {
		jpg, _ = modelJPEG(img)
	}
	var imgForExtract []byte
	if len([]rune(strings.TrimSpace(text))) < 20 {
		imgForExtract = jpg // ohne ausreichenden Text liest das Modell direkt aus dem Bild
	}
	ans, err := c.Extract(ctx, text, imgForExtract, specs)
	if err != nil {
		return unsicher("feld_fehlt", "Felder nicht ausgelesen: "+err.Error())
	}
	required := map[string]bool{}
	for _, sf := range sc.Fields {
		required[sf.Key] = sf.Required
	}
	for k, a := range ans {
		if _, ok := f.Fields[k]; !ok {
			continue
		}
		val := tidyValue(k, a.Value)
		f.Fields[k] = Field{Value: val, Confidence: a.Confidence, Source: "liquid"}
		noteAbsence(&f, k, required[k], val, a)
	}
	if fld, ok := f.Fields["waehrung"]; ok && fld.Value == "" {
		// Ersatz: Einheit eines Betrags.
		for _, a := range ans {
			if c := currency(a.Unit); c != "" {
				f.Fields["waehrung"] = Field{Value: c, Confidence: a.Confidence, Source: "liquid"}
				delete(f.NotPresent, "waehrung")
				break
			}
		}
	}
	// Text lag vor, das Bild ging nicht mit. Fehlt danach ein Pflichtfeld, liest ein
	// gezielter Nachfass (Seitenleiste, Briefkopf) dieselben Felder noch einmal aus dem Bild.
	if imgForExtract == nil && jpg != nil {
		var missing []vision.FieldSpec
		for _, s := range specs {
			req := false
			for _, sf := range sc.Fields {
				if sf.Key == s.Key && sf.Required {
					req = true
					break
				}
			}
			if !req {
				continue
			}
			fld := f.Fields[s.Key]
			if absent(fld.Value) {
				missing = append(missing, s)
			}
		}
		if len(missing) > 0 {
			if ans2, err2 := c.Extract(ctx, text, jpg, missing); err2 == nil {
				for k, a := range ans2 {
					old, ok := f.Fields[k]
					if !ok {
						continue
					}
					val := tidyValue(k, a.Value)
					if !absent(val) && (absent(old.Value) || a.Confidence > old.Confidence) {
						f.Fields[k] = Field{Value: val, Confidence: a.Confidence, Source: "liquid", Box: old.Box}
						delete(f.NotPresent, k)
					} else if absent(val) {
						noteAbsence(&f, k, required[k], val, a)
					}
				}
			}
		}
	}
	if jpg != nil {
		var found []vision.FieldSpec
		for _, s := range specs {
			if !absent(f.Fields[s.Key].Value) {
				found = append(found, s)
			}
		}
		if len(found) > 0 {
			if boxes, err := c.FieldBoxes(ctx, jpg, found); err == nil {
				for k, b := range boxes {
					if b.Box == nil {
						continue
					}
					fld := f.Fields[k]
					fld.Box = &FracBox{Top: b.Box.Top, Bottom: b.Box.Bottom, Left: b.Box.Left, Right: b.Box.Right}
					f.Fields[k] = fld
				}
			}
		}
	}
	// Sicherheit: Minimum über die Pflichtfelder. Ohne Pflichtfelder nur der Schnitt
	// der gefundenen Felder (Wert vorhanden und Sicherheit mindestens 0,5).
	conf := 1.0
	reason := ""
	var low []string
	hasRequired := false
	foundN, foundSum := 0, 0.0
	for _, sf := range sc.Fields {
		fld := f.Fields[sf.Key]
		if sf.Required {
			hasRequired = true
			if fld.Confidence < conf {
				conf = fld.Confidence
			}
			// Leer, null oder nicht extrahiert: fehlt. "0" und "0.00" sind vorhanden.
			if absent(fld.Value) {
				reason = "feld_fehlt"
				f.Missing = append(f.Missing, sf.Key)
			} else if fld.Confidence < schwelle {
				low = append(low, sf.Key)
				if reason == "" {
					reason = "feld_unsicher"
				}
			}
			continue
		}
		if !absent(fld.Value) && fld.Confidence >= 0.5 {
			foundSum += fld.Confidence
			foundN++
		}
	}
	if !hasRequired && len(sc.Fields) > 0 {
		if foundN == 0 {
			conf = 0
			reason = "feld_unsicher"
		} else {
			conf = foundSum / float64(foundN)
			if conf < schwelle {
				reason = "feld_unsicher"
			}
		}
	}
	f.Confidence = conf
	if reason != "" {
		note := "Pflichtfelder fehlen: " + strings.Join(f.Missing, ", ") + "."
		if reason == "feld_unsicher" {
			note = fmt.Sprintf("Unter der Schwelle %.2f: %s.", schwelle, strings.Join(low, ", "))
			if len(low) == 0 {
				note = fmt.Sprintf("Mittlere Sicherheit %.2f unter der Schwelle %.2f.", conf, schwelle)
			}
		}
		return unsicher(reason, note)
	}
	note := fmt.Sprintf("Alle Pflichtfelder über der Schwelle %.2f, Sicherheit %.2f.", schwelle, conf)
	f.Note = note
	return RunOutput{Outputs: map[string]Value{"sicher": {Type: TFelder, Data: JSON(f)}}, Note: note}, nil
}

var (
	reCurrency = regexp.MustCompile(`(?:^|[^A-Z])(EUR|USD|CHF|GBP|CZK|PLN|HUF|SEK|DKK|NOK|JPY|CAD|AUD)(?:[^A-Z]|$)`)
	reEuroWord = regexp.MustCompile(`(?:^|[^A-Z])EURO(?:[^A-Z]|$)`)
	reCHFWord  = regexp.MustCompile(`(?:^|[^A-Z])(?:SFR|FRANKEN)(?:[^A-Z]|$)`)
	reISO3     = regexp.MustCompile(`^[A-Z]{3}$`)
)

// currency finds an ISO code or a symbol in s.
func currency(s string) string {
	u := strings.ToUpper(strings.TrimSpace(s))
	if reISO3.MatchString(u) {
		return u
	}
	if m := reCurrency.FindStringSubmatch(u); len(m) > 1 {
		return m[1]
	}
	switch {
	case strings.Contains(s, "€"), reEuroWord.MatchString(u):
		return "EUR"
	case reCHFWord.MatchString(u):
		return "CHF"
	case strings.Contains(s, "$"):
		return "USD"
	case strings.Contains(s, "£"):
		return "GBP"
	}
	return ""
}

// noteAbsence merkt ein optionales Feld, das das Modell mit hoher Sicherheit
// nicht auf dem Beleg findet. Pflichtfelder bleiben in Missing.
func noteAbsence(f *Fields, key string, required bool, value string, a vision.FieldAnswer) {
	if f == nil {
		return
	}
	copyA := a
	copyA.Value = value
	if required || !copyA.SureAbsent() {
		if f.NotPresent != nil {
			delete(f.NotPresent, key)
		}
		return
	}
	if f.NotPresent == nil {
		f.NotPresent = map[string]bool{}
	}
	f.NotPresent[key] = true
}

func truncateRunes(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}

// tidyValue keeps short fields short: the model sometimes returns the whole
// block after the label. Long text fields keep their text within safe bounds.
func tidyValue(key, v string) string {
	v = strings.TrimSpace(v)
	switch key {
	case "waehrung":
		return currency(v)
	case "betreff":
		return truncateRunes(v, 200)
	case "zusammenfassung":
		return truncateRunes(v, 500)
	}
	if i := strings.IndexAny(v, "\r\n"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return truncateRunes(v, 120)
}

// QuestionField is one line of the form shown with a question.
type QuestionField struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Datatype   string  `json:"datatype"`
	Required   bool    `json:"required"`
	Value      string  `json:"value"`
	Confidence float64 `json:"confidence"`
}

// QuestionForm is the content of Question.Fields.
type QuestionForm struct {
	DocType string          `json:"docType"`
	Fields  []QuestionField `json:"fields"`
	Types   []QuestionType  `json:"types,omitempty"`
	Guess   string          `json:"guess,omitempty"`
	Note    string          `json:"note,omitempty"`
}

type QuestionType struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// TypeOptions lists the document types for a question.
func (e *Env) TypeOptions(ctx context.Context) []QuestionType {
	var out []QuestionType
	if types, err := e.typeList(ctx); err == nil {
		for _, t := range types {
			out = append(out, QuestionType{ID: t.ID, Label: t.Label})
		}
	}
	return out
}

// rueckfrage: first call pauses the run with a form; the second call merges
// the answer into the fields.
func runRueckfrage(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	if f.DocType == "" {
		f.DocType = in.Meta.DocType
	}
	if len(in.Answer) == 0 {
		form := QuestionForm{DocType: f.DocType, Types: e.TypeOptions(ctx), Note: f.Note, Fields: []QuestionField{}}
		seen := map[string]bool{}
		if f.DocType != "" {
			if sc, err := e.schema(ctx, f.DocType); err == nil {
				for _, sf := range sc.Fields {
					fld := f.Fields[sf.Key]
					form.Fields = append(form.Fields, QuestionField{Key: sf.Key, Label: sf.Label, Datatype: sf.Datatype, Required: sf.Required, Value: fld.Value, Confidence: fld.Confidence})
					seen[sf.Key] = true
				}
			}
		}
		var rest []string
		for k := range f.Fields {
			if !seen[k] {
				rest = append(rest, k)
			}
		}
		sort.Strings(rest)
		for _, k := range rest {
			form.Fields = append(form.Fields, QuestionField{Key: k, Label: k, Datatype: "text", Value: f.Fields[k].Value, Confidence: f.Fields[k].Confidence})
		}
		reason := f.Reason
		if reason == "" {
			reason = "feld_unsicher"
		}
		return RunOutput{Wait: &Question{Text: str(in.Params, "frage", "Bitte Typ und Felder prüfen."), Image: in.Inputs["bild"].Ref,
			Fields: JSON(form), Reason: reason}, Note: "Wartet auf Antwort."}, nil
	}
	a := parseAnswer(in.Answer)
	if a.Action == "verwerfen" {
		return RunOutput{Abort: true, Note: "Vom Nutzer verworfen."}, nil
	}
	if a.DocType != "" && a.DocType != f.DocType {
		f.DocType = a.DocType
		f.SchemaVersion = 0
	}
	if f.DocType == "" {
		f.DocType = FallbackType
	}
	f.Corrected = nil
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
	conf := 1.0
	for _, fld := range f.Fields {
		if fld.Value != "" && fld.Confidence < conf {
			conf = fld.Confidence
		}
	}
	f.Confidence, f.Reason, f.Missing = conf, "", nil
	f.Note = "Vom Nutzer geprüft."
	if a.Note != "" {
		f.Note += " Anmerkung: " + a.Note
	}
	return RunOutput{Outputs: map[string]Value{"felder": {Type: TFelder, Data: JSON(f)}}, DocType: f.DocType,
		Note: fmt.Sprintf("Antwort übernommen, %d Felder vom Nutzer.", len(a.Fields))}, nil
}

var (
	reDateDE  = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})$`)
	reDateDE2 = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{2})$`)
	reAmount  = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
)

// normalize turns what a user or a model typed into the machine form of the
// contract: dates as 2026-12-11, amounts as 148.80.
func normalize(datatype, v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return v
	}
	switch datatype {
	case "datum":
		if m := reDateDE.FindStringSubmatch(v); m != nil {
			return fmt.Sprintf("%s-%02s-%02s", m[3], m[2], m[1])
		}
		if m := reDateDE2.FindStringSubmatch(v); m != nil {
			return fmt.Sprintf("20%s-%02s-%02s", m[3], m[2], m[1])
		}
	case "betrag", "zahl":
		s := strings.NewReplacer("€", "", "EUR", "", "USD", "", "CHF", "", "GBP", "", "$", "", "£", "", " ", "", "\u00a0", "", "'", "").Replace(v)
		lastComma := strings.LastIndex(s, ",")
		lastDot := strings.LastIndex(s, ".")
		switch {
		case lastComma >= 0 && lastDot >= 0:
			if lastComma > lastDot {
				// 1.234,56 -> 1234.56
				s = strings.ReplaceAll(s, ".", "")
				s = strings.ReplaceAll(s, ",", ".")
			} else {
				// 1,234.56 -> 1234.56
				s = strings.ReplaceAll(s, ",", "")
			}
		case lastComma >= 0:
			if strings.Count(s, ",") > 1 {
				// 1,234,567 -> 1234567
				s = strings.ReplaceAll(s, ",", "")
			} else {
				// 148,80 -> 148.80
				s = strings.Replace(s, ",", ".", 1)
			}
		case strings.Count(s, ".") > 1:
			// 1.234.567 -> 1234567
			s = strings.ReplaceAll(s, ".", "")
		}
		if reAmount.MatchString(s) {
			if f, err := strconv.ParseFloat(s, 64); err == nil && f == 0 {
				if datatype == "zahl" {
					return "0"
				}
				return "0.00"
			}
			return s
		}
	}
	return v
}

// schema_pruefen: fields outside the schema go to Unknown (later stored under
// details._unbekannt), values are normalized, missing required fields noted.
func runPruefen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	f := readFields(in.Inputs["felder"])
	docType := str(in.Params, "schema", "auto")
	if f.DocType != "" && f.DocType != docType {
		docType = f.DocType // die Antwort des Nutzers geht vor
	}
	if docType == "auto" || docType == "" {
		docType = in.Meta.DocType
	}
	if docType == "" {
		docType = FallbackType
	}
	note := ""
	sc, err := e.schema(ctx, docType)
	if err != nil && docType != FallbackType {
		note = fmt.Sprintf("Den Typ %s kennt die Wissensbasis nicht, abgelegt wird unter %s. ", docType, FallbackType)
		docType = FallbackType
		sc, err = e.schema(ctx, docType)
	}
	if err != nil {
		return RunOutput{}, fmt.Errorf("Das Schema für %s ist nicht lesbar: %w", docType, err)
	}
	out := Fields{Confidence: f.Confidence, DocType: docType, Fields: map[string]Field{}, SchemaVersion: sc.Version,
		Corrected: f.Corrected, Note: f.Note, Warnings: f.Warnings}
	known := map[string]bool{}
	required := map[string]bool{}
	for _, sf := range sc.Fields {
		known[sf.Key] = true
		required[sf.Key] = sf.Required
		fld, ok := f.Fields[sf.Key]
		if ok {
			if sf.Key == "waehrung" && fld.Value != "" {
				if c := currency(fld.Value); c != "" {
					fld.Value = c
				}
			}
			fld.Value = normalize(sf.Datatype, fld.Value)
			out.Fields[sf.Key] = fld
		}
		if sf.Required && absent(fld.Value) {
			out.Missing = append(out.Missing, sf.Key)
		}
	}
	for k, fld := range f.Fields {
		if known[k] || fld.Value == "" {
			continue
		}
		if out.Unknown == nil {
			out.Unknown = map[string]string{}
		}
		out.Unknown[k] = fld.Value
	}
	for k, v := range f.Unknown {
		if out.Unknown == nil {
			out.Unknown = map[string]string{}
		}
		out.Unknown[k] = v
	}
	for k, on := range f.NotPresent {
		if !on || !known[k] || required[k] || !absent(out.Fields[k].Value) {
			continue
		}
		if out.NotPresent == nil {
			out.NotPresent = map[string]bool{}
		}
		out.NotPresent[k] = true
	}
	note += fmt.Sprintf("Schema %s Fassung %d", docType, sc.Version)
	if len(out.Unknown) > 0 {
		note += fmt.Sprintf(", %d Felder außerhalb des Schemas", len(out.Unknown))
	}
	if len(out.Missing) > 0 {
		note += ", Pflichtfelder fehlen: " + strings.Join(out.Missing, ", ")
	}
	return RunOutput{Outputs: map[string]Value{"felder": {Type: TFelder, Data: JSON(out)}}, DocType: docType, Note: note + "."}, nil
}

func fieldVal(f Fields, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(f.Fields[k].Value); v != "" {
			return oneLine(v)
		}
	}
	return ""
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\r\n", " ")), " ")
	if r := []rune(s); len(r) > 180 {
		return string(r[:179]) + "…"
	}
	return s
}

func germanDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[8:10] + "." + s[5:7] + "." + s[0:4]
	}
	return oneLine(s)
}

func prettyInvoice(nr string) string {
	nr = oneLine(nr)
	if nr == "" {
		return ""
	}
	for _, r := range nr {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			return nr
		}
	}
	return "RE-" + nr
}

func currencySymbol(c string) string {
	switch strings.ToUpper(strings.TrimSpace(c)) {
	case "EUR":
		return "€"
	case "CHF":
		return "CHF"
	case "USD":
		return "$"
	case "GBP":
		return "£"
	case "":
		return ""
	default:
		return strings.ToUpper(strings.TrimSpace(c))
	}
}

func formatAmountDE(raw, currency string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	neg := strings.HasPrefix(raw, "-")
	raw = strings.TrimPrefix(raw, "-")
	raw = strings.TrimPrefix(raw, "+")
	intPart, frac, ok := strings.Cut(raw, ".")
	if !ok {
		frac = "00"
	}
	if intPart == "" {
		intPart = "0"
	}
	for _, r := range intPart + frac {
		if r < '0' || r > '9' {
			return ""
		}
	}
	if len(frac) == 1 {
		frac += "0"
	}
	if len(frac) > 2 {
		frac = frac[:2]
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteByte(intPart[i])
	}
	b.WriteByte(',')
	b.WriteString(frac)
	if sym := currencySymbol(currency); sym != "" {
		b.WriteByte(' ')
		b.WriteString(sym)
	}
	return b.String()
}

// title builds one readable line, for example
// "Wienfluss Spedition OG · RE-2026-0412 (7.931,82 €)".
func title(f Fields, fallback string) string {
	who := fieldVal(f, "lieferant", "haendler", "absender", "aussteller")
	if who == "" {
		who = fieldVal(f, "titel")
	}
	var mid string
	switch {
	case fieldVal(f, "rechnungsnummer") != "":
		mid = prettyInvoice(fieldVal(f, "rechnungsnummer"))
	case fieldVal(f, "betreff") != "":
		mid = fieldVal(f, "betreff")
	case fieldVal(f, "datum") != "" && (f.DocType == "kassenbon" || fieldVal(f, "haendler") != ""):
		mid = germanDate(fieldVal(f, "datum"))
	case fieldVal(f, "dokumentart") != "":
		mid = fieldVal(f, "dokumentart")
	case fieldVal(f, "datum") != "":
		mid = germanDate(fieldVal(f, "datum"))
	}
	head := who
	if mid != "" {
		if head != "" {
			head += " · "
		}
		head += mid
	}
	if head == "" {
		return oneLine(fallback)
	}
	if fieldVal(f, "betreff") == "" {
		if amt := fieldVal(f, "brutto", "betrag"); amt != "" {
			if disp := formatAmountDE(amt, fieldVal(f, "waehrung")); disp != "" {
				head += " (" + disp + ")"
			}
		}
	}
	return oneLine(head)
}

// makeSlug builds a short file name: date, party, reference.
// Umlauts fold to ae/oe/ue/ss. Only [a-z0-9_-], at most 64 characters.
func makeSlug(date, name, ref string) string {
	var parts []string
	if d := isoDay(date); d != "" {
		parts = append(parts, d)
	}
	if s := slugPiece(name); s != "" {
		parts = append(parts, s)
	}
	if s := slugPiece(ref); s != "" {
		parts = append(parts, s)
	}
	out := strings.Join(parts, "_")
	if len(out) > 64 {
		out = strings.Trim(out[:64], "_-")
	}
	return out
}

func isoDay(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' && digits(s[0:4]) && digits(s[5:7]) && digits(s[8:10]) {
		return s[:10]
	}
	if len(s) >= 10 && s[2] == '.' && s[5] == '.' && digits(s[0:2]) && digits(s[3:5]) && digits(s[6:10]) {
		return s[6:10] + "-" + s[3:5] + "-" + s[0:2]
	}
	return ""
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func slugPiece(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(s)
	words := strings.Fields(s)
	if len(words) > 0 {
		switch words[len(words)-1] {
		case "og", "gmbh", "kg", "ag", "llc", "corp", "inc", "co", "se", "sas", "sa", "bv", "nv", "e.u.", "eu":
			words = words[:len(words)-1]
		}
		s = strings.Join(words, " ")
	}
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == '_' || r == '-':
			if !prevDash && b.Len() > 0 {
				b.WriteRune(r)
				prevDash = true
			}
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-_")
}

// ablegen: the only block that writes to the knowledge base. Everything it
// writes carries the workflow version as author.
func runAblegen(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	if e.Deps.KB == nil {
		return RunOutput{}, errors.New("Die Wissensbasis ist nicht angebunden.")
	}
	f := readFields(in.Inputs["felder"])
	docType := f.DocType
	if docType == "" {
		docType = FallbackType
	}
	ctx = core.WithActor(ctx, in.Meta.Actor())
	ctx = core.WithReason(ctx, fmt.Sprintf("Lauf %s: Dokument %s abgelegt.", in.Meta.RunID, in.Meta.FileName))
	docID := in.Meta.DocID
	existingRenditions := map[string]bool{}
	if docID == "" {
		doc, err := e.Deps.KB.CreateDocument(ctx, &docType, title(f, in.Meta.FileName), in.Meta.FileName)
		if err != nil {
			return RunOutput{}, fmt.Errorf("Dokument ließ sich nicht anlegen: %w", err)
		}
		docID = doc.ID
		if in.Meta.SaveDocID != nil {
			if err := in.Meta.SaveDocID(ctx, docID); err != nil {
				return RunOutput{}, fmt.Errorf("Dokument-ID ließ sich im Lauf nicht sichern: %w", err)
			}
		}
	} else if existing, err := e.Deps.KB.GetDocument(ctx, docID); err == nil {
		if existing.Type == nil || *existing.Type != docType {
			// Neu-Erfassung mit anderem Typ: Typ und Titel des Dokuments nachziehen.
			t := title(f, in.Meta.FileName)
			if err := e.Deps.KB.PatchDocument(ctx, docID, &t, &docType); err != nil {
				return RunOutput{}, fmt.Errorf("Typ des Dokuments ließ sich nicht ändern: %w", err)
			}
		}
		for k, list := range existing.Renditions {
			if len(list) > 0 {
				existingRenditions[k] = true
			}
		}
	}
	meta := map[string]any{"runId": in.Meta.RunID, "nodeId": in.NodeID, "workflow": in.Meta.WorkflowID, "version": in.Meta.Version}
	stored := StoredData{DocID: docID, DocType: docType}
	for _, r := range []struct{ port, kind string }{{"original", "original"}, {"bereinigt", "cleaned"}, {"markiert", "annotated"}} {
		v, ok := in.Inputs[r.port]
		if !ok || v.Ref == "" {
			continue
		}
		if existingRenditions[r.kind] {
			stored.Renditions = append(stored.Renditions, r.kind)
			continue
		}
		data, mime, err := e.Deps.Blobs.Get(ctx, v.Ref)
		if err != nil {
			return RunOutput{}, fmt.Errorf("Bild %s fehlt in der Zwischenablage: %w", r.port, err)
		}
		if _, err := e.Deps.KB.PutRendition(ctx, docID, r.kind, data, mime, meta); err != nil {
			return RunOutput{}, fmt.Errorf("Bildfassung %s ließ sich nicht ablegen: %w", r.kind, err)
		}
		stored.Renditions = append(stored.Renditions, r.kind)
	}
	data := map[string]string{}
	conf := map[string]float64{}
	boxes := map[string]*FracBox{}
	for k, fld := range f.Fields {
		if fld.Value == "" {
			continue
		}
		data[k] = fld.Value
		conf[k] = fld.Confidence
		if fld.Box != nil {
			boxes[k] = fld.Box
		}
	}
	details := map[string]any{"_sicherheit": conf, "_lauf": in.Meta.RunID, "_dokument_sicherheit": f.Confidence}
	ref := fieldVal(f, "rechnungsnummer")
	if ref != "" {
		ref = prettyInvoice(ref)
	} else {
		ref = fieldVal(f, "bon_nummer", "referenznummer", "aktenzeichen", "dokumentart")
	}
	who := fieldVal(f, "lieferant", "haendler", "absender", "aussteller", "titel")
	if slug := makeSlug(fieldVal(f, "datum"), who, ref); slug != "" {
		details["_slug"] = slug
	}
	if strings.TrimSpace(in.Meta.Abteilung) != "" {
		details["_abteilung"] = strings.TrimSpace(in.Meta.Abteilung)
	}
	if strings.TrimSpace(in.Meta.Mitarbeiter) != "" {
		details["_mitarbeiter"] = strings.TrimSpace(in.Meta.Mitarbeiter)
	}
	if len(f.Unknown) > 0 {
		details["_unbekannt"] = f.Unknown
	}
	if hash := fileHash(in.Meta.FileRef); hash != "" {
		details["_dateihash"] = hash
	}
	warns := dedupeRunWarnings(append(append([]Warning{}, in.Meta.Warnings...), f.Warnings...))
	if len(warns) > 0 {
		details["_warnungen"] = warns
	}
	if len(boxes) > 0 {
		details["_rahmen"] = boxes
	}
	if len(f.Missing) > 0 {
		details["_fehlt"] = f.Missing
	}
	if len(f.NotPresent) > 0 {
		details["_nicht_vorhanden"] = f.NotPresent
	}
	details["_quelle"] = quelleDetails(ctx, e, in)
	details["_app_version"] = core.AppVersion()
	details["_workflow"] = fmt.Sprintf("%s@%d", in.Meta.WorkflowID, in.Meta.Version)
	ver, err := e.Deps.KB.PutFields(ctx, docID, core.KBFieldsWrite{SchemaVersion: f.SchemaVersion, Data: data, Details: JSON(details),
		OCRText: readText(in.Inputs["text"]).Text})
	if err != nil {
		return RunOutput{}, fmt.Errorf("Felder ließen sich nicht ablegen: %w", err)
	}
	stored.FieldsVersion = ver
	note := fmt.Sprintf("Dokument %s unter %s abgelegt, %d Bildfassungen, %d Felder.", docID, docType, len(stored.Renditions), len(data))
	if len(warns) > 0 {
		note += fmt.Sprintf(" %d Hinweise.", len(warns))
	}
	return RunOutput{Outputs: map[string]Value{"ablage": {Type: TAblage, Data: JSON(stored)}}, DocID: docID, DocType: docType, Note: note}, nil
}

func quelleDetails(ctx context.Context, e *Env, in RunInput) map[string]any {
	eingang := strings.TrimSpace(in.Meta.Quelle)
	if eingang == "" {
		eingang = "upload"
	}
	var ex imaging.EXIF
	var w, h int
	var size int
	mime := strings.TrimSpace(in.Meta.FileMime)
	if e != nil && e.Deps.Blobs != nil && in.Meta.FileRef != "" {
		if data, blobMime, err := e.Deps.Blobs.Get(ctx, in.Meta.FileRef); err == nil {
			if blobMime != "" {
				mime = blobMime
			}
			size = len(data)
			ex = imaging.ReadEXIF(data)
			w, h = imaging.Dimensions(data)
		}
	}
	geraet := ex.Device()
	osName := strings.TrimSpace(ex.Software)
	if osName == "" {
		osName = strings.TrimSpace(in.Meta.GeraetOS)
	}
	abmessungen := ""
	if w > 0 && h > 0 {
		abmessungen = fmt.Sprintf("%d×%d", w, h)
	}
	return map[string]any{
		"eingang":        eingang,
		"originalPfad":   strings.TrimSpace(in.Meta.OriginalPfad),
		"geraet":         geraet,
		"os":             osName,
		"aufgenommenAm":  ex.CapturedISO(),
		"dateiGeaendert": strings.TrimSpace(in.Meta.DateiGeaendert),
		"mime":           mime,
		"abmessungen":    abmessungen,
		"dateigroesse":   size,
	}
}

func runExport(ctx context.Context, e *Env, in RunInput) (RunOutput, error) {
	var s StoredData
	_ = json.Unmarshal(in.Inputs["ablage"].Data, &s)
	return RunOutput{Outputs: map[string]Value{"export": {Type: TExport, Data: JSON(map[string]any{
		"docId": s.DocID, "docType": s.DocType, "format": str(in.Params, "format", "xlsx"), "endpoint": "/api/export/run"})}},
		Note: "Für den Export vorgemerkt."}, nil
}
