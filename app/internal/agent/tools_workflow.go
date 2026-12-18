package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"skanu/app/internal/llm"
)

// Die fünf Werkzeuge des Workflow-Analysten. Alle gehen über HTTP an die
// App-API, nie an Go-Funktionen des Pakets workflow.

func schema(s string) json.RawMessage { return json.RawMessage(s) }

func (s *Service) toolLaeufeStatistik() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "laeufe_statistik",
			Description: "Statistik der letzten Läufe eines Dokumententyps: je Knoten Dauer, Fehlerquote, Rückfragen, niedrige Sicherheiten und Korrekturen.",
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
			return raw, fmt.Sprintf("Statistik für „%s“, letzte %d Läufe", a.Typ, a.N), nil
		},
	}
}

func (s *Service) toolRueckfragenLesen() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "rueckfragen_lesen",
			Description: "Rückfragen an den Nutzer aus den letzten Läufen eines Dokumententyps: Frage, Grund, betroffene Felder und die Antwort.",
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
			// Bilder sind für das Modell nutzlos und kosten nur Platz.
			slim := make([]map[string]json.RawMessage, 0, len(items))
			for _, it := range items {
				var m map[string]json.RawMessage
				if json.Unmarshal(it, &m) == nil {
					delete(m, "image")
					slim = append(slim, m)
				}
			}
			return map[string]any{"anzahl": len(slim), "rueckfragen": slim}, fmt.Sprintf("%d Rückfragen für „%s“", len(slim), a.Typ), nil
		},
	}
}

func (s *Service) toolWorkflowLesen() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "workflow_lesen",
			Description: "Die aktuelle Fassung des Workflows eines Dokumententyps als Graph (nodes, edges, version).",
			Parameters:  schema(`{"type":"object","properties":{"typ":{"type":"string","description":"Dokumententyp, z. B. rechnung"}},"required":["typ"]}`),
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
