package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"skanu/app/internal/llm"
)

// Export-Berater: liest und schlägt Vorlagen vor. Er erzeugt keine Datei.

func (s *Service) toolExportVorlagenLesen() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "export_vorlagen_lesen",
			Description: "Die vorhandenen Exportvorlagen mit Typ, Spalten, Filter, Sortierung und Status (entwurf oder aktiv).",
			Parameters:  schema(`{"type":"object","properties":{}}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			raw, err := s.apiGet(ctx, "/api/export/templates")
			if err != nil {
				return nil, "", fmt.Errorf("Die Exportvorlagen sind nicht verfügbar. %v", err)
			}
			return raw, fmt.Sprintf("%d Vorlagen", len(listItems(raw, "templates"))), nil
		},
	}
}

func (s *Service) toolExportVorlageVorschlagen() Tool {
	return Tool{
		Writes: true,
		Def: llm.ToolDef{
			Name: "export_vorlage_vorschlagen",
			Description: "Legt eine Exportvorlage als Entwurf an und schlägt sie dem Nutzer vor. Sie wird erst aktiv, wenn der Nutzer sie übernimmt. " +
				"spalten: {feld, ueberschrift, format} mit format aus text, betrag, zahl, datum. filter: {feld, op, wert}. sortierung: {feld, richtung auf|ab}.",
			Parameters: schema(`{"type":"object","properties":{
				"name":{"type":"string","description":"Name mit klarem Zweck"},
				"typ":{"type":"string","description":"Dokumententyp"},
				"spalten":{"type":"array","minItems":1,"items":{"type":"object","properties":{
					"feld":{"type":"string"},"ueberschrift":{"type":"string"},"format":{"type":"string","enum":["text","betrag","zahl","datum"]}},
					"required":["feld","ueberschrift"]}},
				"filter":{"type":"array","items":{"type":"object","properties":{
					"feld":{"type":"string"},"op":{"type":"string"},"wert":{"type":["string","number"]}},"required":["feld","op"]}},
				"sortierung":{"type":"object","properties":{"feld":{"type":"string"},"richtung":{"type":"string","enum":["auf","ab"]}}},
				"begruendung":{"type":"string","description":"ein Satz"}},
				"required":["name","typ","spalten","begruendung"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Name    string `json:"name"`
				Typ     string `json:"typ"`
				Spalten []struct {
					Feld         string `json:"feld"`
					Ueberschrift string `json:"ueberschrift"`
					Format       string `json:"format"`
				} `json:"spalten"`
				Filter     []filterArg `json:"filter"`
				Sortierung *struct {
					Feld     string `json:"feld"`
					Richtung string `json:"richtung"`
				} `json:"sortierung"`
				Grund string `json:"begruendung"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, "", fmt.Errorf("Die Argumente passen nicht zum Schema: %v", err)
			}
			a.Name, a.Grund = strings.TrimSpace(a.Name), strings.TrimSpace(a.Grund)
			if a.Name == "" || len(a.Spalten) == 0 {
				return nil, "", fmt.Errorf("Eine Vorlage braucht einen Namen und mindestens eine Spalte.")
			}
			// Spalten gegen das Schema prüfen: eine Vorlage mit erfundenen Feldern wäre leer.
			known := map[string]string{"titel": "text", "_titel": "text"}
			var names []string
			sc, err := s.deps.KB.GetSchema(ctx, a.Typ, 0)
			if err != nil {
				return nil, "", fmt.Errorf("Den Typ „%s“ gibt es nicht oder sein Schema ist nicht lesbar: %v", a.Typ, err)
			}
			for _, f := range sc.Fields {
				known[f.Key] = f.Datatype
				names = append(names, f.Key)
			}
			t := exportTemplate{Name: a.Name, DocType: a.Typ, Status: "entwurf", Author: "agent:" + rc.Agent, Filter: []exportFilter{}}
			for _, c := range a.Spalten {
				dt, ok := known[c.Feld]
				if !ok {
					return nil, "", fmt.Errorf("Das Feld „%s“ gibt es im Typ „%s“ nicht. Vorhandene Felder: %s.", c.Feld, a.Typ, strings.Join(names, ", "))
				}
				format := c.Format
				if format == "" {
					format = dt
				}
				t.Columns = append(t.Columns, exportColumn{Field: c.Feld, Header: c.Ueberschrift, Format: format})
			}
			for _, f := range a.Filter {
				if _, ok := known[f.Feld]; !ok {
					return nil, "", fmt.Errorf("Das Filterfeld „%s“ gibt es im Typ „%s“ nicht.", f.Feld, a.Typ)
				}
				t.Filter = append(t.Filter, exportFilter{Field: f.Feld, Op: f.Op, Value: f.value()})
			}
			if a.Sortierung != nil && a.Sortierung.Feld != "" {
				dir := "asc"
				if r := strings.ToLower(a.Sortierung.Richtung); r == "ab" || r == "desc" || r == "absteigend" {
					dir = "desc"
				}
				t.Sort = &exportSort{Field: a.Sortierung.Feld, Dir: dir}
			}
			id, err := s.saveTemplate(ctx, t)
			if err != nil {
				return nil, "", fmt.Errorf("Die Vorlage ließ sich nicht anlegen. %v", err)
			}
			t.ID = id
			cols := make([]string, 0, len(t.Columns))
			for _, c := range t.Columns {
				cols = append(cols, c.Field)
			}
			p, err := s.propose(ctx, rc, Proposal{
				Kind: "export", Target: id, Reason: a.Grund, Payload: mustJSON(t),
				Diff: mustJSON(map[string]any{"newTemplate": map[string]any{"id": id, "name": t.Name, "docType": t.DocType, "columns": cols}}),
			}, false)
			if err != nil {
				return nil, "", err
			}
			return map[string]any{
					"status": "wartet_auf_bestaetigung", "vorschlag_id": p.ID, "vorlage_id": id,
					"hinweis": "Die Vorlage liegt als Entwurf vor und wird aktiv, wenn der Nutzer sie übernimmt.",
				},
				fmt.Sprintf("Vorlage „%s“ als Entwurf vorgeschlagen", clip(t.Name, 60)), nil
		},
	}
}
