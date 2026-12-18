package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"skanu/app/internal/llm"
)

// Die fünf Werkzeuge des Workflow-Analysten. Alle gehen über HTTP an die
// App-API, nie an Go-Funktionen des Pakets workflow.

func schema(s string) json.RawMessage { return json.RawMessage(s) }

func (s *Service) toolLaeufeStatistik() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "laeufe_statistik",
			Description: "Statistik der letzten Läufe eines Dokumententyps: je Knoten Dauer, Fehlerquote, Rückfragen, niedrige Sicherheiten (Felder unter 0,80) und Korrekturen. Dazu die Kennungen der letzten Läufe im Feld laeufe.",
			Parameters: schema(`{"type":"object","properties":{
				"typ":{"type":"string","description":"Dokumententyp, z. B. rechnung"},
				"letzte_n":{"type":"integer","description":"Anzahl der letzten Läufe, Vorgabe 20"}},
				"required":["typ"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Typ string `json:"typ"`
				N   int    `json:"letzte_n"`
			}
			_ = json.Unmarshal(args, &a)
			if a.N <= 0 || a.N > 200 {
				a.N = 20
			}
			raw, err := s.apiGet(ctx, "/api/runs/stats?docType="+url.QueryEscape(a.Typ)+"&last="+strconv.Itoa(a.N))
			if err != nil {
				return nil, "", fmt.Errorf("Die Laufstatistik ist nicht verfügbar. %v", err)
			}
			var stats map[string]any
			if json.Unmarshal(raw, &stats) != nil {
				return raw, fmt.Sprintf("Statistik für „%s“, letzte %d Läufe", a.Typ, a.N), nil
			}
			if runsRaw, rerr := s.apiGet(ctx, "/api/runs?docType="+url.QueryEscape(a.Typ)+"&limit="+strconv.Itoa(a.N)); rerr == nil {
				laeufe := make([]map[string]string, 0)
				for _, it := range listItems(runsRaw, "runs") {
					var row struct {
						ID     string `json:"id"`
						Status string `json:"status"`
					}
					if json.Unmarshal(it, &row) != nil || row.ID == "" {
						continue
					}
					laeufe = append(laeufe, map[string]string{"id": row.ID, "status": row.Status})
				}
				stats["laeufe"] = laeufe
			}
			return stats, fmt.Sprintf("Statistik für „%s“, letzte %d Läufe", a.Typ, a.N), nil
		},
	}
}

func (s *Service) toolRueckfragenLesen() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "rueckfragen_lesen",
			Description: "Rückfragen an den Nutzer aus den letzten Läufen eines Dokumententyps: Grund (reason), Feldschlüssel, Sicherheiten und Korrekturflags (ohne rohe Dokumentinhalte oder Dateinamen).",
			Parameters: schema(`{"type":"object","properties":{
				"typ":{"type":"string","description":"Dokumententyp, z. B. rechnung"},
				"letzte_n":{"type":"integer","description":"Höchstzahl, Vorgabe 20"},
				"status":{"type":"string","enum":["offen","beantwortet"],"description":"ohne Angabe beide"}},
				"required":["typ"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Typ    string `json:"typ"`
				N      int    `json:"letzte_n"`
				Status string `json:"status"`
			}
			_ = json.Unmarshal(args, &a)
			if a.N <= 0 || a.N > 100 {
				a.N = 20
			}
			path := "/api/questions?docType=" + url.QueryEscape(a.Typ) + "&limit=" + strconv.Itoa(a.N)
			if a.Status == "offen" || a.Status == "beantwortet" {
				path += "&status=" + a.Status
			}
			raw, err := s.apiGet(ctx, path)
			if err != nil {
				return nil, "", fmt.Errorf("Die Rückfragen sind nicht verfügbar. %v", err)
			}
			items := listItems(raw, "questions")
			// Schutz vor Prompt-Injection aus gescannten Dokumenten: weder rohe
			// Feldwerte noch fileName, Bilder oder Freitext-Notizen durchreichen.
			slim := make([]map[string]any, 0, len(items))
			for _, it := range items {
				if q, ok := sanitizeQuestion(it); ok {
					slim = append(slim, q)
				}
			}
			return map[string]any{"anzahl": len(slim), "rueckfragen": slim}, fmt.Sprintf("%d Rückfragen für „%s“", len(slim), a.Typ), nil
		},
	}
}

func safeKey(k string) bool {
	if k == "" {
		return false
	}
	n := 0
	for _, r := range k {
		n++
		if n > 64 {
			return false
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func sanitizeQuestion(raw json.RawMessage) (map[string]any, bool) {
	var q struct {
		RunID      string          `json:"runId"`
		NodeID     string          `json:"nodeId"`
		DocType    string          `json:"docType"`
		Reason     string          `json:"reason"`
		Status     string          `json:"status"`
		CreatedAt  string          `json:"createdAt"`
		AnsweredAt *string         `json:"answeredAt"`
		Fields     json.RawMessage `json:"fields"`
		Answer     json.RawMessage `json:"answer"`
	}
	if json.Unmarshal(raw, &q) != nil {
		return nil, false
	}
	var form struct {
		Fields []struct {
			Key        string  `json:"key"`
			Required   bool    `json:"required"`
			Value      string  `json:"value"`
			Confidence float64 `json:"confidence"`
		} `json:"fields"`
		Umriss *struct {
			Found      bool    `json:"found"`
			Method     string  `json:"method"`
			Confidence float64 `json:"confidence"`
		} `json:"umriss"`
	}
	_ = json.Unmarshal(q.Fields, &form)

	var ans struct {
		Fields  map[string]string `json:"fields"`
		DocType string            `json:"docType"`
		Action  string            `json:"action"`
	}
	_ = json.Unmarshal(q.Answer, &ans)

	type safeField struct {
		Key        string  `json:"key"`
		Required   bool    `json:"required,omitempty"`
		Confidence float64 `json:"confidence"`
		Present    bool    `json:"present"`
		Corrected  bool    `json:"corrected,omitempty"`
	}

	seen := map[string]bool{}
	fields := make([]safeField, 0, len(form.Fields))
	var correctedFields []string
	for _, f := range form.Fields {
		if !safeKey(f.Key) {
			continue
		}
		seen[f.Key] = true
		orig := strings.TrimSpace(f.Value)
		corrected := false
		if av, ok := ans.Fields[f.Key]; ok && strings.TrimSpace(av) != orig {
			corrected = true
			correctedFields = append(correctedFields, f.Key)
		}
		fields = append(fields, safeField{
			Key:        f.Key,
			Required:   f.Required,
			Confidence: f.Confidence,
			Present:    orig != "",
			Corrected:  corrected,
		})
	}
	var extra []string
	for k := range ans.Fields {
		if !seen[k] && safeKey(k) && strings.TrimSpace(ans.Fields[k]) != "" {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		fields = append(fields, safeField{Key: k, Corrected: true})
		correctedFields = append(correctedFields, k)
	}
	sort.Strings(correctedFields)

	out := map[string]any{
		"runId":     q.RunID,
		"nodeId":    q.NodeID,
		"docType":   q.DocType,
		"reason":    q.Reason,
		"status":    q.Status,
		"createdAt": q.CreatedAt,
	}
	if q.AnsweredAt != nil {
		out["answeredAt"] = *q.AnsweredAt
	}
	if len(fields) > 0 {
		out["fields"] = fields
	}
	if form.Umriss != nil {
		u := map[string]any{
			"found":      form.Umriss.Found,
			"confidence": form.Umriss.Confidence,
		}
		if safeKey(form.Umriss.Method) {
			u["method"] = form.Umriss.Method
		}
		out["umriss"] = u
	}
	if q.Status == "beantwortet" || len(correctedFields) > 0 || ans.Action != "" || ans.DocType != "" {
		aOut := map[string]any{}
		if ans.Action == "weiter" || ans.Action == "verwerfen" {
			aOut["action"] = ans.Action
		}
		if ans.DocType != "" && ans.DocType != q.DocType {
			aOut["docTypeChanged"] = true
		}
		if len(correctedFields) > 0 {
			aOut["correctedFields"] = correctedFields
		}
		if len(aOut) > 0 {
			out["answer"] = aOut
		}
	}
	return out, true
}

func (s *Service) toolWorkflowLesen() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "workflow_lesen",
			Description: "Die aktuelle Fassung des Workflows eines Dokumententyps als Graph (nodes, edges, version). Gibt es für den Typ keinen eigenen Workflow, kommt der zentrale Workflow „standard“.",
			Parameters:  schema(`{"type":"object","properties":{"typ":{"type":"string","description":"Dokumententyp, z. B. rechnung, oder standard"}},"required":["typ"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Typ string `json:"typ"`
			}
			_ = json.Unmarshal(args, &a)
			id, graph, err := s.workflowFor(ctx, a.Typ)
			if err != nil {
				return nil, "", err
			}
			return graph, fmt.Sprintf("Workflow „%s“, Fassung %d", id, workflowVersion(graph)), nil
		},
	}
}

func (s *Service) toolBausteineAuflisten() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "bausteine_auflisten",
			Description: "Das Verzeichnis der erlaubten Bausteine mit Eingängen, Ausgängen und Parametern. Nur diese dürfen in einem Workflow vorkommen.",
			Parameters:  schema(`{"type":"object","properties":{}}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			raw, err := s.apiGet(ctx, "/api/blocks")
			if err != nil {
				return nil, "", err
			}
			return raw, fmt.Sprintf("%d Bausteine", len(listItems(raw, "blocks"))), nil
		},
	}
}

func (s *Service) toolWorkflowAenderung() Tool {
	return Tool{
		Writes: true,
		Def: llm.ToolDef{
			Name: "workflow_aenderung_beantragen",
			Description: "Stellt einen Änderungsauftrag für den Workflow eines Dokumententyps. Die Workflow-API prüft den ganzen Graphen und bestimmt das Risiko: " +
				"niedriges Risiko gilt sofort als neue Fassung, hohes Risiko wartet als Vorschlag auf die Bestätigung des Nutzers. " +
				"Befehle (op): add_node {node}, remove_node {id}, set_params {id, params}, connect {from, to}, disconnect {from, to}, " +
				"insert_between {from, to, node, in, out}. Kanten als \"knoten.port\". node = {id, type, params}.",
			Parameters: schema(`{"type":"object","properties":{
				"typ":{"type":"string","description":"Dokumententyp, z. B. rechnung"},
				"basis_fassung":{"type":"integer","description":"version aus workflow_lesen"},
				"operationen":{"type":"array","minItems":1,"items":{"type":"object","properties":{
					"op":{"type":"string","enum":["add_node","remove_node","set_params","connect","disconnect","insert_between"]},
					"node":{"type":"object","properties":{"id":{"type":"string"},"type":{"type":"string"},"params":{"type":"object"}}},
					"id":{"type":"string"},"params":{"type":"object"},
					"from":{"type":"string"},"to":{"type":"string"},"in":{"type":"string"},"out":{"type":"string"}},
					"required":["op"]}},
				"begruendung":{"type":"string","description":"Begründung mit Zahlen, mindestens ein Satz"},
				"belege":{"type":"array","items":{"type":"string"},"description":"Kennungen der betroffenen Läufe oder Rückfragen"}},
				"required":["typ","basis_fassung","operationen","begruendung"]}`),
		},
		Run: func(ctx context.Context, rc *RunCtx, args json.RawMessage) (any, string, error) {
			var a struct {
				Typ    string            `json:"typ"`
				Basis  int               `json:"basis_fassung"`
				Ops    []json.RawMessage `json:"operationen"`
				Grund  string            `json:"begruendung"`
				Belege json.RawMessage   `json:"belege"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, "", fmt.Errorf("Die Argumente passen nicht zum Schema: %v", err)
			}
			if len(a.Ops) == 0 {
				return nil, "", fmt.Errorf("Der Auftrag enthält keine Operationen.")
			}
			if len([]rune(strings.TrimSpace(a.Grund))) < 10 {
				return nil, "", fmt.Errorf("Die Begründung ist zu kurz (mindestens 10 Zeichen).")
			}
			wfID, _, err := s.workflowFor(ctx, a.Typ)
			if err != nil {
				return nil, "", err
			}
			if open := s.openProposal("workflow", wfID); open != "" {
				return nil, "", fmt.Errorf("Für den Workflow „%s“ wartet schon der Vorschlag %s auf eine Entscheidung. Solange ist kein weiterer Auftrag möglich.", wfID, open)
			}
			order := changeOrder{WorkflowID: wfID, BaseVersion: a.Basis, Author: "agent:" + rc.Agent, Reason: strings.TrimSpace(a.Grund), Ops: a.Ops}
			res, err := s.submitChange(ctx, order, "")
			if err != nil {
				return nil, "", err
			}
			if !res.Applied && !res.NeedsConfirmation {
				return nil, "", fmt.Errorf("%s", res.ErrText)
			}
			p, err := s.propose(ctx, rc, Proposal{
				Kind: "workflow", Target: wfID, Reason: order.Reason,
				Evidence: a.Belege, Payload: mustJSON(order), Diff: res.Diff,
			}, res.Applied)
			if err != nil {
				return nil, "", err
			}
			if res.Applied {
				return map[string]any{
						"status": "angewendet", "neue_fassung": res.Version, "risiko": res.Risk, "vorschlag_id": p.ID, "diff": res.Diff,
					},
					fmt.Sprintf("Änderung angewendet, „%s“ ist jetzt Fassung %d", wfID, res.Version), nil
			}
			return map[string]any{
					"status": "wartet_auf_bestaetigung", "risiko": res.Risk, "vorschlag_id": p.ID, "diff": res.Diff,
					"hinweis": "Die Änderung hat hohes Risiko und gilt erst, wenn der Nutzer sie bestätigt. Stelle keinen weiteren Auftrag.",
				},
				fmt.Sprintf("Vorschlag %s wartet auf Bestätigung", p.ID), nil
		},
	}
}
