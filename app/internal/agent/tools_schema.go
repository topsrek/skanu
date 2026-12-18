package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

// Schema-Kurator: Änderungen am Datenschema. Einen neuen Dokumenttyp legt der
// Agent selbst an (nur hinzufügend); Feldänderungen bleiben Vorschläge, die
// erst beim Annehmen geschrieben werden (applySchema). Beides mit Urheber und
// Begründung im Kontext. Löschen und Zusammenlegen gibt es nicht.

type schemaField struct {
	Feld     string `json:"feld"`
	Label    string `json:"label,omitempty"`
	Datentyp string `json:"datentyp,omitempty"`
	Pflicht  bool   `json:"pflicht,omitempty"`
}

type schemaOp struct {
	Art      string        `json:"art"`
	Feld     string        `json:"feld,omitempty"`
	Label    string        `json:"label,omitempty"`
	Datentyp string        `json:"datentyp,omitempty"`
	Pflicht  bool          `json:"pflicht,omitempty"`
	Von      string        `json:"von,omitempty"`
	Nach     string        `json:"nach,omitempty"`
	Typ      string        `json:"typ,omitempty"`
	Neu      []schemaField `json:"neue_felder,omitempty"`
}

// schemaOrder is the payload of a schema proposal.
type schemaOrder struct {
	Typ         string     `json:"typ"`
	Operationen []schemaOp `json:"operationen"`
}

var fieldNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func datatype(s string) (string, error) {
	switch s {
	case "":
		return "text", nil
	case "text", "zahl", "datum", "betrag":
		return s, nil
	}
	return "", fmt.Errorf("Unbekannter Datentyp „%s“. Erlaubt: text, zahl, datum, betrag.", s)
}

func labelFor(key, label string) string {
	if strings.TrimSpace(label) != "" {
		return strings.TrimSpace(label)
	}
	words := strings.Split(key, "_")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// schemaPlan is what an order does to the knowledge base.
type schemaPlan struct {
	NewType   *newType
	Change    *core.KBSchemaChange
	Diff      map[string]any
	OnlyAdds  bool // nur optionale Felder hinzugefügt
	AddedKeys []string
}

type newType struct {
	ID, Label string
	Fields    []core.KBSchemaField
}

// planSchema checks an order against the current schema and works out the
// new field list and the migration steps (R4: add, rename, remove).
func (s *Service) planSchema(ctx context.Context, o schemaOrder) (schemaPlan, error) {
	plan := schemaPlan{Diff: map[string]any{}, OnlyAdds: true}
	if len(o.Operationen) == 0 {
		return plan, fmt.Errorf("Der Vorschlag enthält keine Operationen.")
	}
	if o.Operationen[0].Art == "typ_anlegen" {
		if len(o.Operationen) > 1 {
			return plan, fmt.Errorf("typ_anlegen muss die einzige Operation eines Vorschlags sein.")
		}
		op := o.Operationen[0]
		id := op.Typ
		if id == "" {
			id = o.Typ
		}
		if !fieldNameRe.MatchString(id) {
			return plan, fmt.Errorf("Der Typname „%s“ muss klein geschrieben sein und darf nur Buchstaben, Ziffern und Unterstriche enthalten.", id)
		}
		if types, err := s.deps.KB.ListTypes(ctx); err == nil {
			for _, t := range types {
				if t.ID == id {
					return plan, fmt.Errorf("Den Typ „%s“ gibt es schon.", id)
				}
			}
		}
		nt := &newType{ID: id, Label: labelFor(id, op.Label)}
		var keys []string
		for _, f := range op.Neu {
			if !fieldNameRe.MatchString(f.Feld) {
				return plan, fmt.Errorf("Der Feldname „%s“ muss deutsch, klein und mit Unterstrich geschrieben sein.", f.Feld)
			}
			dt, err := datatype(f.Datentyp)
			if err != nil {
				return plan, err
			}
			nt.Fields = append(nt.Fields, core.KBSchemaField{Key: f.Feld, Label: labelFor(f.Feld, f.Label), Datatype: dt, Required: f.Pflicht})
			keys = append(keys, f.Feld)
		}
		if len(nt.Fields) == 0 {
			return plan, fmt.Errorf("Ein neuer Typ braucht mindestens ein Feld (neue_felder).")
		}
		plan.NewType, plan.OnlyAdds = nt, false
		plan.Diff["newType"] = map[string]any{"id": nt.ID, "label": nt.Label, "fields": keys}
		return plan, nil
	}

	cur, err := s.deps.KB.GetSchema(ctx, o.Typ, 0)
	if err != nil {
		return plan, fmt.Errorf("Das Schema des Typs „%s“ ließ sich nicht lesen: %v", o.Typ, err)
	}
	fields := append([]core.KBSchemaField(nil), cur.Fields...)
	index := func(key string) int {
		for i, f := range fields {
			if f.Key == key {
				return i
			}
		}
		return -1
	}
	var migration []json.RawMessage
	var added []string
	var renamed []map[string]string
	for _, op := range o.Operationen {
		switch op.Art {
		case "feld_hinzufuegen":
			if !fieldNameRe.MatchString(op.Feld) {
				return plan, fmt.Errorf("Der Feldname „%s“ muss deutsch, klein und mit Unterstrich geschrieben sein.", op.Feld)
			}
			if index(op.Feld) >= 0 {
				return plan, fmt.Errorf("Das Feld „%s“ gibt es im Typ „%s“ schon.", op.Feld, o.Typ)
			}
			dt, err := datatype(op.Datentyp)
			if err != nil {
				return plan, err
			}
			if op.Pflicht {
				plan.OnlyAdds = false
			}
			fields = append(fields, core.KBSchemaField{Key: op.Feld, Label: labelFor(op.Feld, op.Label), Datatype: dt, Required: op.Pflicht})
			migration = append(migration, mustJSON(map[string]string{"op": "add", "key": op.Feld}))
			added = append(added, op.Feld)
		case "feld_umbenennen":
			plan.OnlyAdds = false
			i := index(op.Von)
			if i < 0 {
				return plan, fmt.Errorf("Das Feld „%s“ gibt es im Typ „%s“ nicht.", op.Von, o.Typ)
			}
			if !fieldNameRe.MatchString(op.Nach) {
				return plan, fmt.Errorf("Der Feldname „%s“ muss deutsch, klein und mit Unterstrich geschrieben sein.", op.Nach)
			}
			if index(op.Nach) >= 0 {
				return plan, fmt.Errorf("Das Feld „%s“ gibt es schon. Nutze felder_zusammenlegen.", op.Nach)
			}
			fields[i].Key = op.Nach
			fields[i].Label = labelFor(op.Nach, op.Label)
			migration = append(migration, mustJSON(map[string]string{"op": "rename", "from": op.Von, "to": op.Nach}))
			renamed = append(renamed, map[string]string{"from": op.Von, "to": op.Nach})
		case "typ_anlegen":
			return plan, fmt.Errorf("typ_anlegen muss die einzige Operation eines Vorschlags sein.")
		default:
			return plan, fmt.Errorf("Unbekannte Operation „%s“. Erlaubt: feld_hinzufuegen, feld_umbenennen, typ_anlegen.", op.Art)
		}
	}
	plan.Change = &core.KBSchemaChange{Fields: fields, Migration: migration}
	plan.AddedKeys = added
	plan.Diff["type"] = o.Typ
	plan.Diff["baseVersion"] = cur.Version
	if len(added) > 0 {
		plan.Diff["addedFields"] = added
	}
	if len(renamed) > 0 {
		plan.Diff["renamedFields"] = renamed
	}
	return plan, nil
}

// applySchema writes a planned change through the knowledge-base client.
func (s *Service) applySchema(ctx context.Context, o schemaOrder, actor, reason string) error {
	plan, err := s.planSchema(ctx, o)
	if err != nil {
		return err
	}
	ctx = core.WithReason(core.WithActor(ctx, actor), reason)
	if plan.NewType != nil {
		if err := s.deps.KB.CreateType(ctx, plan.NewType.ID, plan.NewType.Label, plan.NewType.Fields, reason); err != nil {
			return fmt.Errorf("Die Wissensbasis hat den neuen Typ abgelehnt: %v", err)
		}
		return nil
	}
	plan.Change.Reason = reason
	if _, err := s.deps.KB.PutSchema(ctx, o.Typ, *plan.Change); err != nil {
		return fmt.Errorf("Die Wissensbasis hat die Schemaänderung abgelehnt: %v", err)
	}
	return nil
}

func (s *Service) acceptSchema(ctx context.Context, p Proposal) error {
	var o schemaOrder
	if err := json.Unmarshal(p.Payload, &o); err != nil {
		return fmt.Errorf("Der gespeicherte Schemavorschlag ist nicht lesbar.")
	}
	actor := p.Author
	if actor == "" {
		actor = "agent:" + agentKurator
	}
	return s.applySchema(ctx, o, actor, p.Reason+" (bestätigt von "+core.UserActor+")")
}

func (s *Service) toolSchemaAenderung() Tool {
	return Tool{
		Writes: true,
		Def: llm.ToolDef{
			Name: "schema_aenderung_vorschlagen",
			Description: "Schlägt eine Änderung am Schema eines Dokumententyps vor. Operationen (art): " +
				"feld_hinzufuegen {feld, label, datentyp, pflicht}, feld_umbenennen {von, nach}, " +
				"typ_anlegen {typ, label, neue_felder[]} (allein in einem Vorschlag). Datentypen: text, zahl, datum, betrag. " +
				"typ_anlegen wird sofort angewendet und protokolliert; Feldänderungen gelten erst, wenn der Nutzer sie bestätigt. " +
				"Felder löschen ist nicht möglich.",
			Parameters: schema(`{"type":"object","properties":{
				"typ":{"type":"string","description":"Dokumententyp, z. B. rechnung"},
				"operationen":{"type":"array","minItems":1,"items":{"type":"object","properties":{
					"art":{"type":"string","enum":["feld_hinzufuegen","feld_umbenennen","typ_anlegen"]},
					"feld":{"type":"string"},"label":{"type":"string"},
					"datentyp":{"type":"string","enum":["text","zahl","datum","betrag"]},"pflicht":{"type":"boolean"},
					"von":{"type":"string"},"nach":{"type":"string"},
					"typ":{"type":"string"},
					"neue_felder":{"type":"array","items":{"type":"object","properties":{
						"feld":{"type":"string"},"label":{"type":"string"},"datentyp":{"type":"string"},"pflicht":{"type":"boolean"}},"required":["feld"]}}},
					"required":["art"]}},
				"begruendung":{"type":"string"},
				"belege":{"type":"array","items":{"type":"string"},"description":"doc_ids und Beispielwerte"}},
				"required":["typ","operationen","begruendung"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Typ    string          `json:"typ"`
				Ops    []schemaOp      `json:"operationen"`
				Grund  string          `json:"begruendung"`
				Belege json.RawMessage `json:"belege"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, "", fmt.Errorf("Die Argumente passen nicht zum Schema: %v", err)
			}
			a.Grund = strings.TrimSpace(a.Grund)
			if len([]rune(a.Grund)) < 10 {
				return nil, "", fmt.Errorf("Die Begründung ist zu kurz (mindestens 10 Zeichen).")
			}
			order := schemaOrder{Typ: a.Typ, Operationen: a.Ops}
			plan, err := s.planSchema(ctx, order)
			if err != nil {
				return nil, "", err
			}
			target := a.Typ
			if plan.NewType != nil {
				target = plan.NewType.ID
			}
			if open := s.openProposal("schema", target); open != "" {
				return nil, "", fmt.Errorf("Für den Typ „%s“ wartet schon der Vorschlag %s auf eine Entscheidung.", target, open)
			}

			if plan.NewType != nil {
				// Einen neuen Typ legt der Kurator selbst an: Das fügt nur hinzu,
				// löscht und ändert nichts Bestehendes. Urheber, Begründung und
				// Belege stehen im Protokoll, der Vorschlag wird als angenommen geführt.
				if err := s.applySchema(ctx, order, "agent:"+rc.Agent, a.Grund); err != nil {
					return nil, "", err
				}
				p, err := s.propose(ctx, rc, Proposal{
					Kind: "schema", Target: target, Reason: a.Grund, Evidence: a.Belege,
					Payload: mustJSON(order), Diff: mustJSON(plan.Diff),
				}, true)
				if err != nil {
					return nil, "", err
				}
				return map[string]any{
						"status": "angelegt", "vorschlag_id": p.ID, "typ": target, "aenderung": plan.Diff,
						"hinweis": "Der Typ ist angelegt. Neue Dokumente dieser Art werden ab jetzt so erkannt.",
					},
					fmt.Sprintf("Typ %s angelegt", target), nil
			}
			p, err := s.propose(ctx, rc, Proposal{
				Kind: "schema", Target: target, Reason: a.Grund, Evidence: a.Belege,
				Payload: mustJSON(order), Diff: mustJSON(plan.Diff),
			}, false)
			if err != nil {
				return nil, "", err
			}
			return map[string]any{
					"status": "wartet_auf_bestaetigung", "vorschlag_id": p.ID, "aenderung": plan.Diff,
					"hinweis": "Der Vorschlag gilt erst, wenn der Nutzer ihn bestätigt.",
				},
				fmt.Sprintf("Vorschlag %s wartet auf Bestätigung", p.ID), nil
		},
	}
}
