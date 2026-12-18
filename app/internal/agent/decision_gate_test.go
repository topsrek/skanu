package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

func TestDecisionGate(t *testing.T) {
	if !strings.Contains(promptKurator, "ocr_text") || !strings.Contains(promptKurator, "_unbekannt") {
		t.Fatal("Kurator soll wiederkehrende Angaben aus dem erkannten Text vorschlagen")
	}
	e := newEnv(t)
	var state string
	var types []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &req)
		state, _ = req["state"].(string)
		qs, _ := req["questions"].(map[string]any)
		types = nil
		for _, raw := range qs {
			q, _ := raw.(map[string]any)
			types = append(types, q["type"].(string))
		}
		io.WriteString(w, `{"answers":{"workflow_analyst":{"type":"binary","probability":0.80},"schema_kurator":{"type":"binary","probability":0.40}}}`)
	}))
	defer srv.Close()
	e.set[core.SettingLiquidAPIKey] = "liquid_test"
	e.set[core.SettingLiquidBaseURL] = srv.URL
	conf := 0.42
	in := gateInput{
		RunID: "run_1", DocType: "kassenbon", Confidence: &conf,
		Warnings: []string{"ust_unplausibel"}, Missing: []string{"uid"}, Unknown: []string{"tisch"},
		OCR: "Espresso 2,40\nCola 3,20", Ordinal: 3,
	}
	d := e.s.evaluateDecisionGate(context.Background(), in)
	if d.Fallback || d.Model != "d1.3-ultra" || !d.Triggered["workflow_analyst"] || d.Triggered["schema_kurator"] {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(state, "kassenbon") || !strings.Contains(state, "Espresso") || !strings.Contains(strings.Join(types, " "), "noul") {
		t.Fatalf("Anfrage state=%q typen=%v", state, types)
	}
	logs := e.log.find("agent.decision_gate")
	if len(logs) != 1 || logs[0].Actor != "agent:decision-gate" || logs[0].EntityID != "run_1" {
		t.Fatalf("Protokoll: %+v", logs)
	}
	var data map[string]any
	if err := json.Unmarshal(logs[0].Data, &data); err != nil {
		t.Fatal(err)
	}
	if data["model"] != "d1.3-ultra" || data["fallback"] != false {
		t.Fatalf("Daten: %s", logs[0].Data)
	}
	scores := data["scores"].(map[string]any)
	if scores["workflow_analyst"].(float64) != 0.8 {
		t.Fatalf("Scores: %v", scores)
	}

	e.set[core.SettingLiquidAPIKey] = ""
	in.Ordinal = 5
	in.HadQuestion = false
	off := e.s.evaluateDecisionGate(context.Background(), in)
	if !off.Fallback || !off.Triggered["workflow_analyst"] || !off.Triggered["schema_kurator"] || off.Scores != nil {
		t.Fatalf("Fallback: %+v", off)
	}

	e.set[core.SettingLiquidAPIKey] = "liquid_test"
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"error":"down"}`)
	}))
	defer fail.Close()
	e.set[core.SettingLiquidBaseURL] = fail.URL
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	in.Ordinal = 1
	in.Unknown = nil
	in.HadQuestion = true
	broken := e.s.evaluateDecisionGate(ctx, in)
	if !broken.Fallback || !broken.Triggered["workflow_analyst"] || broken.Triggered["schema_kurator"] {
		t.Fatalf("API-Fehler: %+v", broken)
	}
}

func TestSchemaAcceptStartsAnalyst(t *testing.T) {
	e := newEnv(t, llm.Text("Prüf-Äste bleiben wie sie sind."))
	p := Proposal{
		ID: "prop_schema", Kind: "schema", Target: "rechnung", Status: statusOffen,
		Author: "agent:schema-kurator", Reason: "Kundennummer fehlt im Schema", CreatedAt: now(),
		Payload: mustJSON(schemaOrder{Typ: "rechnung", Operationen: []schemaOp{{
			Art: "feld_hinzufuegen", Feld: "kundennummer", Label: "Kundennummer", Datentyp: "text",
		}}}),
	}
	if err := e.s.insertProposal(p); err != nil {
		t.Fatal(err)
	}
	res, body := e.post("/api/proposals/prop_schema/accept", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("Annehmen %d: %s", res.StatusCode, body)
	}
	var run runView
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		runs, err := e.s.listRuns(agentAnalyst, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) > 0 && runs[0].Status != "laeuft" {
			run = runs[0]
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if run.ID == "" || run.Trigger != schemaHandoff || run.Input != schemaHandoff {
		t.Fatalf("Analyst nach Schema: %+v", run)
	}

	e.set[core.SettingLLMAPIKey] = ""
	p.ID = "prop_schema_2"
	p.Status = statusOffen
	p.Payload = mustJSON(schemaOrder{Typ: "rechnung", Operationen: []schemaOp{{
		Art: "feld_hinzufuegen", Feld: "kostenstelle", Label: "Kostenstelle", Datentyp: "text",
	}}})
	if err := e.s.insertProposal(p); err != nil {
		t.Fatal(err)
	}
	res, body = e.post("/api/proposals/prop_schema_2/accept", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("zweites Annehmen %d: %s", res.StatusCode, body)
	}
	runs, err := e.s.listRuns(agentAnalyst, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("ohne Schlüssel kein weiterer Lauf: %+v", runs)
	}
}
