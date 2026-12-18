package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

// Lesende Werkzeuge auf der Wissensbasis. Sie gehen ausschließlich über
// deps.KB. Zählen und Summieren rechnet Go, nie das Modell.

// allDocuments pages through the document list of a type ("" = all types).
func (s *Service) allDocuments(ctx context.Context, typeID string) ([]core.KBDocument, error) {
	const page, maxDocs = 200, 5000
	var out []core.KBDocument
	seen := map[string]bool{}
	for offset := 0; len(out) < maxDocs; {
		docs, err := s.deps.KB.ListDocuments(ctx, typeID, page, offset)
		if err != nil {
			return nil, fmt.Errorf("Die Wissensbasis ist nicht erreichbar: %v", err)
		}
		fresh := 0
		for _, d := range docs {
			if !seen[d.ID] {
				seen[d.ID] = true
				out = append(out, d)
				fresh++
			}
		}
		if len(docs) == 0 || fresh == 0 {
			break
		}
		offset += len(docs)
	}
	return out, nil
}

func docType(d core.KBDocument) string {
	if d.Type == nil {
		return ""
	}
	return *d.Type
}

// fieldOf reads a field value. "titel" and "typ" are always available.
func fieldOf(d core.KBDocument, name string) (string, bool) {
	switch name {
	case "titel":
		return d.Title, true
	case "typ":
		return docType(d), true
	}
	if d.Fields == nil {
		return "", false
	}
	v, ok := d.Fields.Data[name]
	return v, ok
}

func (s *Service) toolKBSchema() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "kb_schema",
			Description: "Alle Dokumententypen der Wissensbasis mit ihren Feldern (Schlüssel, Bezeichnung, Datentyp, Pflicht) und der Anzahl abgelegter Dokumente.",
			Parameters:  schema(`{"type":"object","properties":{}}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			types, err := s.deps.KB.ListTypes(ctx)
			if err != nil {
				return nil, "", fmt.Errorf("Die Wissensbasis ist nicht erreichbar: %v", err)
			}
			type feld struct {
				Feld     string `json:"feld"`
				Label    string `json:"label"`
				Datentyp string `json:"datentyp"`
				Pflicht  bool   `json:"pflicht"`
			}
			type typ struct {
				Typ     string `json:"typ"`
				Label   string `json:"label"`
				Anzahl  int    `json:"anzahl"`
				Fassung int    `json:"schema_fassung"`
				Felder  []feld `json:"felder"`
			}
			out := make([]typ, 0, len(types))
			total := 0
			for _, t := range types {
				item := typ{Typ: t.ID, Label: t.Label, Anzahl: t.Count, Fassung: t.CurrentSchema, Felder: []feld{}}
				total += t.Count
				if sc, err := s.deps.KB.GetSchema(ctx, t.ID, 0); err == nil {
					item.Fassung = sc.Version
					for _, f := range sc.Fields {
						item.Felder = append(item.Felder, feld{f.Key, f.Label, f.Datatype, f.Required})
					}
				}
				out = append(out, item)
			}
			return map[string]any{
				"typen": out, "heute": heuteISO(),
				"hinweis": "Zusätzlich gibt es in jedem Typ die Felder titel und typ. heute ist das aktuelle Datum (JJJJ-MM-TT); daraus werden Monat und Quartal als von/bis berechnet.",
			}, fmt.Sprintf("%d Typen, %d Dokumente", len(out), total), nil
		},
	}
}

func (s *Service) toolKBSuchen() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name: "kb_suchen",
			Description: "Volltextsuche über die abgelegten Dokumente. Liefert doc_id, Typ, Titel, Datum und einen Textausschnitt. " +
				"Ohne text werden die Dokumente des Typs aufgelistet. von und bis grenzen nach dem Feld datum ein (JJJJ-MM-TT).",
			Parameters: schema(`{"type":"object","properties":{
				"text":{"type":"string","description":"Suchwörter"},
				"typ":{"type":"string","description":"Dokumententyp, optional"},
				"von":{"type":"string","description":"frühestes Datum JJJJ-MM-TT"},
				"bis":{"type":"string","description":"spätestes Datum JJJJ-MM-TT"},
				"limit":{"type":"integer","description":"höchstens 20, Vorgabe 10"}}}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Text  string `json:"text"`
				Typ   string `json:"typ"`
				Von   string `json:"von"`
				Bis   string `json:"bis"`
				Limit int    `json:"limit"`
			}
			_ = json.Unmarshal(args, &a)
			if a.Limit <= 0 {
				a.Limit = 10
			}
			if a.Limit > 20 {
				a.Limit = 20
			}
			a.Text = strings.TrimSpace(a.Text)
			type hit struct {
				DocID      string `json:"doc_id"`
				Typ        string `json:"typ"`
				Titel      string `json:"titel"`
				Datum      string `json:"datum,omitempty"`
				Ausschnitt string `json:"ausschnitt,omitempty"`
			}
			inRange := func(datum string) bool {
				if a.Von == "" && a.Bis == "" {
					return true
				}
				if datum == "" {
					return false
				}
				return (a.Von == "" || datum >= a.Von) && (a.Bis == "" || datum <= a.Bis+"\uffff")
			}
			hits := []hit{}
			if a.Text == "" {
				docs, err := s.allDocuments(ctx, a.Typ)
				if err != nil {
					return nil, "", err
				}
				for _, d := range docs {
					datum, _ := fieldOf(d, "datum")
					if !inRange(datum) {
						continue
					}
					if len(hits) < a.Limit {
						hits = append(hits, hit{DocID: d.ID, Typ: docType(d), Titel: d.Title, Datum: datum})
						rc.See(d.ID, d.Title, map[string]string{"datum": datum})
					}
				}
			} else {
				// Mehr holen als verlangt, weil der Datumsfilter erst hier greift.
				found, err := s.deps.KB.Search(ctx, a.Text, a.Typ, 20)
				if err != nil {
					return nil, "", fmt.Errorf("Die Suche ist fehlgeschlagen: %v", err)
				}
				for _, f := range found {
					if len(hits) >= a.Limit {
						break
					}
					h := hit{DocID: f.ID, Typ: f.Type, Titel: f.Title, Ausschnitt: clip(f.Snippet, 240)}
					fields := map[string]string{}
					if d, err := s.deps.KB.GetDocument(ctx, f.ID); err == nil {
						if v, ok := fieldOf(d, "datum"); ok {
							h.Datum = v
							fields["datum"] = v
						}
						if h.Titel == "" {
							h.Titel = d.Title
						}
					}
					if !inRange(h.Datum) {
						continue
					}
					hits = append(hits, h)
					rc.See(h.DocID, h.Titel, fields)
				}
			}
			return map[string]any{"anzahl": len(hits), "heute": heuteISO(), "treffer": hits}, fmt.Sprintf("%d Treffer", len(hits)), nil
		},
	}
}

func (s *Service) toolKBDokumentLesen() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "kb_dokument_lesen",
			Description: "Ein Dokument mit allen Feldern, den Einzelheiten je Feld (Sicherheit) und dem erkannten Text (gekürzt).",
			Parameters:  schema(`{"type":"object","properties":{"doc_id":{"type":"string"}},"required":["doc_id"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				DocID string `json:"doc_id"`
			}
			_ = json.Unmarshal(args, &a)
			d, err := s.deps.KB.GetDocument(ctx, a.DocID)
			if err != nil {
				return nil, "", fmt.Errorf("Das Dokument %s ließ sich nicht lesen: %v", a.DocID, err)
			}
			out := map[string]any{
				"doc_id": d.ID, "typ": docType(d), "titel": d.Title, "datei": d.SourceName, "abgelegt_am": d.CreatedAt,
			}
			fields := map[string]string{}
			if d.Fields != nil {
				for k, v := range d.Fields.Data {
					fields[k] = v
				}
				out["felder"] = d.Fields.Data
				out["feld_fassung"] = d.Fields.Version
				if len(d.Fields.Details) > 0 && len(d.Fields.Details) < 2500 {
					out["einzelheiten"] = d.Fields.Details
				}
				if d.Fields.OCRText != "" {
					out["text"] = clip(d.Fields.OCRText, 2000)
				}
			}
			out["heute"] = heuteISO()
			rc.See(d.ID, d.Title, fields)
			return out, fmt.Sprintf("„%s“ mit %d Feldern", clip(d.Title, 60), len(fields)), nil
		},
	}
}

type filterArg struct {
	Feld string `json:"feld"`
	Op   string `json:"op"`
	Wert any    `json:"wert"`
}

func (f filterArg) value() string {
	switch v := f.Wert.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.6f", v), "0"), ".")
	default:
		return fmt.Sprint(v)
	}
}

// matches applies one filter. Numbers are compared exactly, everything else
// as text (ISO dates sort correctly as text).
func (f filterArg) matches(d core.KBDocument) (bool, error) {
	have, _ := fieldOf(d, f.Feld)
	have = strings.TrimSpace(have)
	want := f.value()
	op := strings.ToLower(strings.TrimSpace(f.Op))
	switch op {
	case "gefuellt", "gefüllt", "vorhanden":
		return have != "", nil
	case "leer":
		return have == "", nil
	case "enthaelt", "enthält", "contains":
		return strings.Contains(strings.ToLower(have), strings.ToLower(want)), nil
	case "beginnt_mit", "startswith":
		return strings.HasPrefix(strings.ToLower(have), strings.ToLower(want)), nil
	}
	cmp := 0
	hr, hok := parseDecimal(have)
	wr, wok := parseDecimal(want)
	numeric := hok && wok && !looksLikeDate(have) && !looksLikeDate(want)
	if numeric {
		cmp = hr.Cmp(wr)
	} else {
		cmp = strings.Compare(strings.ToLower(have), strings.ToLower(want))
	}
	switch op {
	case "=", "==", "eq", "gleich", "":
		return cmp == 0, nil
	case "!=", "<>", "ne", "ungleich":
		return cmp != 0, nil
	}
	if have == "" {
		return false, nil
	}
	switch op {
	case ">", "gt":
		return cmp > 0, nil
	case ">=", "gte":
		return cmp >= 0, nil
	case "<", "lt":
		return cmp < 0, nil
	case "<=", "lte":
		return cmp <= 0, nil
	}
	return false, fmt.Errorf("Unbekannter Vergleich „%s“. Erlaubt: =, !=, >, >=, <, <=, enthaelt, beginnt_mit, gefuellt, leer.", f.Op)
}

func looksLikeDate(s string) bool {
	return len(s) >= 7 && s[4] == '-' && strings.Count(s, "-") >= 1 && s[0] >= '0' && s[0] <= '9'
}

// unknownFields reads details._unbekannt of a document.
func unknownFields(d core.KBDocument) map[string]string {
	if d.Fields == nil || len(d.Fields.Details) == 0 {
		return nil
	}
	var det map[string]json.RawMessage
	if json.Unmarshal(d.Fields.Details, &det) != nil {
		return nil
	}
	raw, ok := det["_unbekannt"]
	if !ok {
		return nil
	}
	var vals map[string]json.RawMessage
	if json.Unmarshal(raw, &vals) != nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range vals {
		var str string
		if json.Unmarshal(v, &str) == nil {
			out[k] = str
			continue
		}
		var obj struct {
			Value any `json:"value"`
		}
		if json.Unmarshal(v, &obj) == nil && obj.Value != nil {
			out[k] = fmt.Sprint(obj.Value)
			continue
		}
		out[k] = strings.Trim(string(v), `"`)
	}
	return out
}

func (s *Service) toolKBUnbekannteFelder() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "kb_unbekannte_felder",
			Description: "Felder, die beim Auslesen gefunden wurden, aber im Schema fehlen: je Typ und Feldname die Häufigkeit, Beispielwerte und doc_ids.",
			Parameters:  schema(`{"type":"object","properties":{"typ":{"type":"string","description":"Dokumententyp, ohne Angabe alle"}}}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Typ string `json:"typ"`
			}
			_ = json.Unmarshal(args, &a)
			docs, err := s.allDocuments(ctx, a.Typ)
			if err != nil {
				return nil, "", err
			}
			type entry struct {
				Typ         string   `json:"typ"`
				Feld        string   `json:"feld"`
				Haeufigkeit int      `json:"haeufigkeit"`
				Beispiele   []string `json:"beispielwerte"`
				DocIDs      []string `json:"doc_ids"`
			}
			byKey := map[string]*entry{}
			var keys []string
			for _, d := range docs {
				for name, val := range unknownFields(d) {
					k := docType(d) + "\x00" + name
					e := byKey[k]
					if e == nil {
						e = &entry{Typ: docType(d), Feld: name, Beispiele: []string{}, DocIDs: []string{}}
						byKey[k] = e
						keys = append(keys, k)
					}
					e.Haeufigkeit++
					if len(e.Beispiele) < 3 && val != "" {
						e.Beispiele = append(e.Beispiele, clip(val, 60))
					}
					if len(e.DocIDs) < 10 {
						e.DocIDs = append(e.DocIDs, d.ID)
					}
					rc.See(d.ID, d.Title, nil)
				}
			}
			sort.Slice(keys, func(i, j int) bool {
				if byKey[keys[i]].Haeufigkeit != byKey[keys[j]].Haeufigkeit {
					return byKey[keys[i]].Haeufigkeit > byKey[keys[j]].Haeufigkeit
				}
				return keys[i] < keys[j]
			})
			list := make([]*entry, 0, len(keys))
			for _, k := range keys {
				list = append(list, byKey[k])
			}
			return map[string]any{"geprueft": len(docs), "unbekannte_felder": list},
				fmt.Sprintf("%d unbekannte Felder in %d Dokumenten", len(list), len(docs)), nil
		},
	}
}
