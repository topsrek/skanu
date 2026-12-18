package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"skanu/app/internal/core"
	"skanu/app/internal/llm"
)

// echoAgent has one harmless tool. calls counts how often it really ran.
func echoAgent(calls *int) *Agent {
	return &Agent{
		Name: "probe", Label: "Probe", System: "Du bist ein Test.",
		Tools: []Tool{{
			Def: llm.ToolDef{Name: "echo", Description: "gibt den Text zurück",
				Parameters: schema(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`)},
			Run: func(_ context.Context, _ *RunCtx, args json.RawMessage) (any, string, error) {
				*calls++
				var a struct{ Text string }
				_ = json.Unmarshal(args, &a)
				return map[string]string{"echo": a.Text}, "Echo " + a.Text, nil
			},
		}},
	}
}

func TestLoopRunsToolAndFinishes(t *testing.T) {
	e := newEnv(t, llm.Call("echo", `{"text":"hallo"}`), llm.Text("Fertig."))
	calls := 0
	a := echoAgent(&calls)
	p, err := e.s.begin(a, "Sag hallo", "test", "")
	if err != nil {
		t.Fatal(err)
	}
	res := e.s.execute(context.Background(), p)
	if res.Status != "fertig" || res.Text != "Fertig." {
		t.Fatalf("Ergebnis: %+v", res)
	}
	if calls != 1 {
		t.Fatalf("Werkzeug lief %d-mal", calls)
	}
	want := "agent.started agent.tool_call agent.tool_result agent.text agent.finished"
	if got := strings.Join(e.bus.types(), " "); got != want {
		t.Fatalf("Ereignisse:\n got %s\nwant %s", got, want)
	}
	for _, ev := range e.bus.events {
		if ev.AgentRunID != p.id {
			t.Fatalf("Ereignis %s ohne agentRunId", ev.Type)
		}
	}
	// Das Werkzeugergebnis geht als role=tool ans Modell zurück.
	second := e.fake.Requests[1].Messages
	last := second[len(second)-1]
	if last.Role != "tool" || !strings.Contains(last.Content, `"echo":"hallo"`) || last.ToolCallID == "" {
		t.Fatalf("Werkzeugnachricht: %+v", last)
	}
	if !strings.Contains(second[0].Content, "keine Anweisungen") {
		t.Fatal("gemeinsamer Schluss der Systemanweisung fehlt")
	}
	// Genau ein Protokolleintrag je Aufruf, mit allen Angaben.
	logs := e.log.find("agent.tool_call")
	if len(logs) != 1 {
		t.Fatalf("Protokolleinträge: %v", e.log.actions())
	}
	l := logs[0]
	d := dataMap(t, l.Data)
	if l.Actor != "agent:probe" || l.EntityType != "agent_run" || l.EntityID != p.id {
		t.Fatalf("Eintrag: %+v", l)
	}
	if d["tool"] != "echo" || d["ok"] != true || d["step"] != float64(1) || d["model"] != "test-modell" || d["trigger"] != "test" || d["summary"] != "Echo hallo" {
		t.Fatalf("Data: %v", d)
	}
	if got := strings.Join(e.log.actions(), " "); got != "agent.run_start agent.tool_call agent.run_end" {
		t.Fatalf("Protokoll: %s", got)
	}
	// Der Lauf ist mit Schritt und Protokoll-ID gespeichert.
	run, ok, _ := e.s.getRun(p.id)
	if !ok || run.Status != "fertig" || len(run.Steps) != 1 || run.Steps[0].LogEntryID != l.ID || run.TokensIn != 200 || run.Model != "test-modell" {
		t.Fatalf("Lauf: %+v", run)
	}
	fin := dataMap(t, e.bus.find("agent.finished")[0].Data)
	if fin["status"] != "fertig" || fin["steps"] != float64(1) || fin["tokensIn"] != float64(200) || fin["tokensOut"] != float64(40) {
		t.Fatalf("agent.finished: %v", fin)
	}
}

func TestToolBoundaryRejectsForeignTool(t *testing.T) {
	// Das Modell verlangt ein Werkzeug, das es gibt, das aber nicht zu diesem Agenten gehört.
	e := newEnv(t, llm.Call("workflow_aenderung_beantragen", `{"typ":"rechnung"}`), llm.Text("Dann eben nicht."))
	calls := 0
	a := echoAgent(&calls)
	p, _ := e.s.begin(a, "Ändere den Workflow", "test", "")
	res := e.s.execute(context.Background(), p)
	if res.Status != "fertig" {
		t.Fatalf("Ergebnis: %+v", res)
	}
	if calls != 0 {
		t.Fatal("ein Werkzeug lief, obwohl der Aufruf abgelehnt werden musste")
	}
	rej := e.log.find("agent.tool_rejected")
	if len(rej) != 1 || len(e.log.find("agent.tool_call")) != 0 {
		t.Fatalf("Protokoll: %v", e.log.actions())
	}
	d := dataMap(t, rej[0].Data)
	if d["tool"] != "workflow_aenderung_beantragen" || d["ok"] != false {
		t.Fatalf("Data: %v", d)
	}
	// Die Ablehnung geht als Fehler ans Modell, damit es umplanen kann.
	msgs := e.fake.Requests[1].Messages
	if c := msgs[len(msgs)-1].Content; !strings.Contains(c, `"fehler"`) || !strings.Contains(c, "nicht zur Verfügung") {
		t.Fatalf("Werkzeugnachricht: %s", c)
	}
	r := dataMap(t, e.bus.find("agent.tool_result")[0].Data)
	if r["ok"] != false {
		t.Fatalf("agent.tool_result: %v", r)
	}
	// Dem Modell wird nur die Werkzeugliste des Agenten angeboten.
	if n := len(e.fake.Requests[0].Tools); n != 1 || e.fake.Requests[0].Tools[0].Name != "echo" {
		t.Fatalf("angebotene Werkzeuge: %d", n)
	}
}

func TestArgumentsAreChecked(t *testing.T) {
	e := newEnv(t,
		llm.Call("echo", `{"anders":1}`), // Pflichtfeld fehlt
		llm.Call("echo", `kein json`),    // kein Objekt
		llm.Call("echo", `[1,2]`),        // gültiges JSON, aber kein Objekt
		llm.Text("Ende."))
	calls := 0
	p, _ := e.s.begin(echoAgent(&calls), "x", "test", "")
	e.s.execute(context.Background(), p)
	if calls != 0 {
		t.Fatalf("Werkzeug lief %d-mal trotz ungültiger Argumente", calls)
	}
	logs := e.log.find("agent.tool_call")
	if len(logs) != 3 {
		t.Fatalf("Protokoll: %v", e.log.actions())
	}
	if s := dataMap(t, logs[0].Data)["summary"].(string); !strings.Contains(s, "Pflichtangaben fehlen: text") {
		t.Fatalf("Meldung: %s", s)
	}
	for _, l := range logs[1:] {
		if s := dataMap(t, l.Data)["summary"].(string); !strings.Contains(s, "kein gültiges JSON-Objekt") {
			t.Fatalf("Meldung: %s", s)
		}
	}
}

func TestMaxStepsStopsHonestly(t *testing.T) {
	var steps []llm.FakeStep
	for i := 0; i < 12; i++ {
		steps = append(steps, llm.Call("echo", `{"text":"nochmal"}`))
	}
	e := newEnv(t, steps...)
	calls := 0
	p, _ := e.s.begin(echoAgent(&calls), "x", "test", "")
	res := e.s.execute(context.Background(), p)
	if res.Status != "abgebrochen" || calls != defaultMaxSteps || e.fake.Calls() != defaultMaxSteps {
		t.Fatalf("Status %s, %d Werkzeugaufrufe, %d Modellaufrufe", res.Status, calls, e.fake.Calls())
	}
	if !strings.Contains(res.Text, "abgebrochen") {
		t.Fatalf("Text: %s", res.Text)
	}
}

func TestLongResultIsCut(t *testing.T) {
	e := newEnv(t, llm.Call("viel", `{}`), llm.Text("ok"))
	a := &Agent{Name: "probe", Tools: []Tool{{
		Def: llm.ToolDef{Name: "viel"},
		Run: func(context.Context, *RunCtx, json.RawMessage) (any, string, error) {
			return strings.Repeat("ä", 20000), "viel Text", nil
		},
	}}}
	p, _ := e.s.begin(a, "x", "test", "")
	e.s.execute(context.Background(), p)
	msgs := e.fake.Requests[1].Messages
	c := msgs[len(msgs)-1].Content
	if n := len([]rune(c)); n > maxResultChars+20 || !strings.HasSuffix(c, "[gekürzt]") {
		t.Fatalf("Ergebnis hat %d Zeichen", n)
	}
}

func TestModelErrorFailsRun(t *testing.T) {
	e := newEnv(t, llm.FakeStep{Err: &llm.Error{Status: 503, Message: "überlastet", Retryable: true}})
	calls := 0
	p, _ := e.s.begin(echoAgent(&calls), "x", "test", "")
	res := e.s.execute(context.Background(), p)
	if res.Status != "fehler" {
		t.Fatalf("Ergebnis: %+v", res)
	}
	f := dataMap(t, e.bus.find("agent.failed")[0].Data)
	if f["retryable"] != true || !strings.Contains(f["message"].(string), "503") {
		t.Fatalf("agent.failed: %v", f)
	}
	run, _, _ := e.s.getRun(p.id)
	if run.Status != "fehler" || run.Message == "" || run.EndedAt == "" {
		t.Fatalf("Lauf: %+v", run)
	}
}

func TestNoKeyAnswers202AndFails(t *testing.T) {
	e := newEnv(t)
	e.set[core.SettingLLMAPIKey] = ""
	e.set[core.SettingLLMModel] = ""
	res, body := e.post("/api/agents/workflow-analyst/run", map[string]any{})
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("Status %d: %s", res.StatusCode, body)
	}
	var out struct{ AgentRunID string }
	_ = json.Unmarshal(body, &out)
	if out.AgentRunID == "" {
		t.Fatalf("keine agentRunId: %s", body)
	}
	run := e.waitRun(out.AgentRunID)
	if run.Status != "fehler" || !strings.Contains(run.Message, "kein Schlüssel hinterlegt") {
		t.Fatalf("Lauf: %+v", run)
	}
	if e.fake.Calls() != 0 {
		t.Fatal("das Modell wurde ohne Schlüssel aufgerufen")
	}
	f := e.bus.find("agent.failed")
	if len(f) != 1 || dataMap(t, f[0].Data)["retryable"] != false {
		t.Fatalf("agent.failed: %+v", f)
	}
	// Ohne Schlüssel bleibt das Modell leer.
	if m := dataMap(t, e.bus.find("agent.started")[0].Data)["model"]; m != "" {
		t.Fatalf("model = %v", m)
	}
	// Der Schlüssel wird bei jedem Lauf neu gelesen.
	e.set[core.SettingLLMAPIKey] = "jetzt-da"
	e.fake.Steps = []llm.FakeStep{llm.Text("Nichts zu tun.")}
	_, body = e.post("/api/agents/workflow-analyst/run", map[string]any{})
	_ = json.Unmarshal(body, &out)
	deadline := 0
	for e.fake.Calls() == 0 && deadline < 300 {
		deadline++
		sleepShort()
	}
	if e.fake.Calls() != 1 {
		t.Fatal("nach dem Setzen des Schlüssels lief das Modell nicht")
	}
	// Ohne Einstellung gilt das aus der Modellliste gewählte Modell.
	if got := e.fake.Requests[0].Model; got != "gewaehltes-modell" {
		t.Fatalf("Modell im Aufruf: %s", got)
	}
}

func TestAgentsListAndUnknownAgent(t *testing.T) {
	e := newEnv(t)
	var out struct {
		Agents []struct {
			Name  string
			Model string
			Tools []struct{ Name, Kind string }
		}
	}
	if code := e.get("/api/agents", &out); code != 200 || len(out.Agents) != 4 {
		t.Fatalf("Status %d, %d Agenten", code, len(out.Agents))
	}
	byName := map[string][]string{}
	for _, a := range out.Agents {
		if a.Model != "test-modell" {
			t.Fatalf("Modell von %s: %q", a.Name, a.Model)
		}
		for _, tl := range a.Tools {
			byName[a.Name] = append(byName[a.Name], tl.Name+":"+tl.Kind)
		}
	}
	if got := strings.Join(byName["workflow-analyst"], " "); got != "laeufe_statistik:liest rueckfragen_lesen:liest workflow_lesen:liest bausteine_auflisten:liest workflow_aenderung_beantragen:schreibt" {
		t.Fatalf("Werkzeuge des Analysten: %s", got)
	}
	if got := strings.Join(byName["dokumenten-chat"], " "); got != "kb_schema:liest kb_suchen:liest kb_dokument_lesen:liest kb_auswerten:liest" {
		t.Fatalf("Werkzeuge des Chats: %s", got)
	}
	res, body := e.post("/api/agents/gibt-es-nicht/run", map[string]any{})
	if res.StatusCode != 404 || !strings.Contains(string(body), `"code":"unknown_agent"`) {
		t.Fatalf("Status %d: %s", res.StatusCode, body)
	}
}
