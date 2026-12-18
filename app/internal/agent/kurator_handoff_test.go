package agent

import (
	"net/http"
	"testing"
	"time"

	"skanu/app/internal/llm"
)

// Legt der Kurator selbst Typen an, startet danach genau ein Analyst-Lauf.
func TestKuratorTypAnlegenStartsAnalystOnce(t *testing.T) {
	typ := func(id string) string {
		return `{"typ":"` + id + `","begruendung":"Eigenständige Dokumentart im Sammeltyp","operationen":[{"art":"typ_anlegen","typ":"` + id + `","label":"X","neue_felder":[{"feld":"nummer","datentyp":"text"}]}]}`
	}
	e := newEnv(t,
		llm.Call("schema_aenderung_vorschlagen", typ("vertrag"), "schema_aenderung_vorschlagen", typ("lieferschein")),
		llm.Text("Zwei Typen angelegt."),
		llm.Text("Prüf-Äste bleiben."),
	)
	res, body := e.post("/api/agents/schema-kurator/run", map[string]any{})
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("Start %d: %s", res.StatusCode, body)
	}
	deadline := time.Now().Add(5 * time.Second)
	var runs []runView
	for time.Now().Before(deadline) {
		var err error
		runs, err = e.s.listRuns(agentAnalyst, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) > 0 && runs[0].Status != "laeuft" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	runs, _ = e.s.listRuns(agentAnalyst, 5)
	if len(runs) != 1 || runs[0].Trigger != schemaHandoff {
		t.Fatalf("erwartet genau einen Analyst-Lauf nach typ_anlegen, bekommen %+v", runs)
	}
	if _, ok := e.kb.schemas["vertrag"]; !ok {
		t.Fatal("Typ vertrag nicht angelegt")
	}
	if _, ok := e.kb.schemas["lieferschein"]; !ok {
		t.Fatal("Typ lieferschein nicht angelegt")
	}
}
