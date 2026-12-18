package workflow

import (
	"encoding/json"
	"strings"
	"testing"
)

type M = map[string]any

func codes(body map[string]any) string {
	var out []string
	vs, _ := body["violations"].([]any)
	for _, v := range vs {
		out = append(out, v.(map[string]any)["code"].(string))
	}
	return strings.Join(out, ",")
}

func errCode(body map[string]any) string {
	if m, ok := body["error"].(map[string]any); ok {
		return m["code"].(string)
	}
	s, _ := body["error"].(string)
	return s
}

func TestSeedAndRead(t *testing.T) {
	e := newTestEnv(t)
	st, body := e.do("GET", "/api/workflows", nil)
	if st != 200 || len(body["workflows"].([]any)) != 4 {
		t.Fatalf("workflows: %d %v", st, body)
	}
	st, body = e.do("GET", "/api/blocks", nil)
	if st != 200 || len(body["blocks"].([]any)) != 12 {
		t.Fatalf("blocks: %d %v", st, len(body["blocks"].([]any)))
	}
	st, body = e.do("GET", "/api/workflows/rechnung", nil)
	if st != 200 || body["version"].(float64) != 1 || body["author"] != "system" || len(body["nodes"].([]any)) != 10 {
		t.Fatalf("rechnung: %d %v", st, body)
	}
	st, body = e.do("GET", "/api/workflows/rechnung/versions", nil)
	v := body["versions"].([]any)[0].(map[string]any)
	if st != 200 || v["logEntryId"] == "" || v["author"] != "system" {
		t.Fatalf("versions: %d %v", st, body)
	}
	if st, _ := e.do("GET", "/api/workflows/gibtsnicht", nil); st != 404 {
		t.Fatalf("404 erwartet, %d", st)
	}
}

func TestChangeAcceptedWithDiff(t *testing.T) {
	e := newTestEnv(t)
	req := M{"baseVersion": 1, "author": "agent:workflow-analyst",
		"reason": "4 von 10 Rechnungen brauchten Rückfragen wegen blasser Scans.",
		"ops": []M{
			{"op": "insert_between", "from": "bereinigen.bild", "to": "text.bild", "in": "bild", "out": "bild",
				"node": M{"id": "bereinigen2", "type": "bereinigen", "params": M{"kontrast": 1.6}}},
			{"op": "set_params", "id": "felder", "params": M{"schwelle": 0.85}},
		}}
	// erst nur prüfen
	dry := M{}
	for k, v := range req {
		dry[k] = v
	}
	dry["dryRun"] = true
	st, body := e.do("POST", "/api/workflows/rechnung/changes", dry)
	if st != 200 || body["dryRun"] != true || body["risk"] != "niedrig" {
		t.Fatalf("dryRun: %d %v", st, body)
	}
	if _, cur := e.do("GET", "/api/workflows/rechnung", nil); cur["version"].(float64) != 1 {
		t.Fatal("dryRun hat gespeichert")
	}

	st, body = e.do("POST", "/api/workflows/rechnung/changes", req)
	if st != 201 || body["version"].(float64) != 2 || body["previousVersion"].(float64) != 1 || body["risk"] != "niedrig" || body["logEntryId"] == "" {
		t.Fatalf("change: %d %v", st, body)
	}
	b, _ := json.Marshal(body["diff"])
	want := `{"addedEdges":["bereinigen.bild-\u003ebereinigen2.bild","bereinigen2.bild-\u003etext.bild"],"addedNodes":["bereinigen2"],"changedParams":[{"after":0.85,"before":0.8,"node":"felder","param":"schwelle"}],"removedEdges":["bereinigen.bild-\u003etext.bild"],"removedNodes":[]}`
	if string(b) != want {
		t.Fatalf("diff:\n%s\n%s", b, want)
	}
	if got := e.bus.types(); got[len(got)-1] != "workflow.changed" {
		t.Fatalf("ereignis fehlt: %v", got)
	}
	if got := e.log.actions(); got[len(got)-1] != "workflow.change" {
		t.Fatalf("protokoll fehlt: %v", got)
	}
	// alte Fassung bleibt lesbar
	_, old := e.do("GET", "/api/workflows/rechnung?version=1", nil)
	_, cur := e.do("GET", "/api/workflows/rechnung", nil)
	if len(old["nodes"].([]any)) != 10 || len(cur["nodes"].([]any)) != 11 || old["latestVersion"].(float64) != 2 {
		t.Fatalf("fassungen: %v / %v", len(old["nodes"].([]any)), len(cur["nodes"].([]any)))
	}

	// veraltete Grundlage
	st, body = e.do("POST", "/api/workflows/rechnung/changes", req)
	if st != 409 || errCode(body) != "version_conflict" || body["currentVersion"].(float64) != 2 {
		t.Fatalf("konflikt: %d %v", st, body)
	}

	// wiederherstellen durch den Nutzer
	st, body = e.do("POST", "/api/workflows/rechnung/restore", M{"version": 1, "author": "user:peter", "reason": "Zweiter Kontrastschritt hat nichts gebracht."})
	if st != 201 || body["version"].(float64) != 3 {
		t.Fatalf("restore: %d %v", st, body)
	}
	_, cur = e.do("GET", "/api/workflows/rechnung", nil)
	if len(cur["nodes"].([]any)) != 10 || cur["version"].(float64) != 3 {
		t.Fatalf("nach restore: %v", cur)
	}
}

func TestChangeRejected(t *testing.T) {
	e := newTestEnv(t)
	st, body := e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "agent:workflow-analyst", "reason": "kurz", "ops": []M{{"op": "remove_node", "id": "text"}}})
	if st != 400 || errCode(body) != "missing_author_reason" {
		t.Fatalf("author/reason: %d %v", st, body)
	}
	n := len(e.log.actions())
	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "agent:workflow-analyst",
		"reason": "Versuch mit mehreren Fehlern auf einmal.",
		"ops": []M{
			{"op": "connect", "from": "bereinigen.bild", "to": "felder.text"},
			{"op": "set_params", "id": "felder", "params": M{"schwelle": 85}},
			{"op": "add_node", "node": M{"id": "Zauber", "type": "shell_ausfuehren", "params": M{}}},
			{"op": "set_params", "id": "bereinigen", "params": M{"gamma": 2}},
			{"op": "disconnect", "from": "eingang.bild", "to": "ablegen.original"},
			{"op": "connect", "from": "ablegen.ablage", "to": "eingang.bild"},
		}})
	if st != 422 || body["error"] != "validation_failed" {
		t.Fatalf("422 erwartet: %d %v", st, body)
	}
	got := codes(body)
	for _, c := range []string{"port_type_mismatch", "invalid_param", "unknown_block", "invalid_id", "unknown_param", "missing_input", "unknown_port"} {
		if !strings.Contains(got, c) {
			t.Errorf("Verstoß %s fehlt in %s", c, got)
		}
	}
	first := body["violations"].([]any)
	for _, v := range first {
		m := v.(map[string]any)
		if m["code"] == "invalid_param" && (m["op"].(float64) != 1 || !strings.Contains(m["message"].(string), "zwischen 0 und 1")) {
			t.Errorf("invalid_param: %v", m)
		}
	}
	acts := e.log.actions()
	if len(acts) != n+1 || acts[n] != "workflow.change_rejected" || body["logEntryId"] == "" {
		t.Fatalf("Ablehnung nicht protokolliert: %v", acts)
	}
	if _, cur := e.do("GET", "/api/workflows/rechnung", nil); cur["version"].(float64) != 1 {
		t.Fatal("abgelehnter Auftrag hat eine Fassung erzeugt")
	}

	// Kreis
	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "user:peter", "reason": "Kreis zum Testen der Prüfung.",
		"ops": []M{{"op": "connect", "from": "bereinigen.bild", "to": "entzerren.bild"}}})
	if st != 422 || !strings.Contains(codes(body), "cycle") {
		t.Fatalf("cycle: %d %v", st, body)
	}
	// Knoten ohne Verbindung
	st, body = e.do("POST", "/api/workflows/rechnung/changes", M{"baseVersion": 1, "author": "user:peter", "reason": "Unverbundener Knoten zum Test.",
		"ops": []M{{"op": "add_node", "node": M{"id": "b2", "type": "bereinigen", "params": M{}}}}})
	if st != 422 || !strings.Contains(codes(body), "missing_input") || !strings.Contains(codes(body), "unreachable_node") {
		t.Fatalf("unverbunden: %d %v", st, body)
	}
}

func TestRiskAndConfirmation(t *testing.T) {
	e := newTestEnv(t)
	hoch := M{"baseVersion": 1, "author": "agent:workflow-analyst", "reason": "Texterkennung wird für Briefe nicht gebraucht.",
		"ops": []M{{"op": "disconnect", "from": "text.text", "to": "ablegen.text"}}}
	st, body := e.do("POST", "/api/workflows/brief/changes", hoch)
	if st != 409 || errCode(body) != "needs_confirmation" || body["risk"] != "hoch" || body["diff"] == nil {
		t.Fatalf("needs_confirmation: %d %v", st, body)
	}
	if _, cur := e.do("GET", "/api/workflows/brief", nil); cur["version"].(float64) != 1 {
		t.Fatal("unbestätigte Änderung gespeichert")
	}
	hoch["confirmedBy"] = "user:peter"
	st, body = e.do("POST", "/api/workflows/brief/changes", hoch)
	if st != 201 || body["risk"] != "hoch" {
		t.Fatalf("bestätigt: %d %v", st, body)
	}
	_, vs := e.do("GET", "/api/workflows/brief/versions", nil)
	v := vs["versions"].([]any)[0].(map[string]any)
	if v["confirmedBy"] != "user:peter" || v["parent"].(float64) != 1 || v["logEntryId"] == "" {
		t.Fatalf("versions: %v", v)
	}
	// Der Nutzer selbst braucht keine Bestätigung.
	st, body = e.do("POST", "/api/workflows/kassenbon/changes", M{"baseVersion": 1, "author": "user:peter", "reason": "Texterkennung nicht ablegen.",
		"ops": []M{{"op": "disconnect", "from": "text.text", "to": "ablegen.text"}}})
	if st != 201 || body["risk"] != "hoch" {
		t.Fatalf("nutzer: %d %v", st, body)
	}
}

func TestCreateWorkflow(t *testing.T) {
	e := newTestEnv(t)
	g := startGraph("lieferschein", "Lieferschein", 1.3, 0.8, false, "Bitte prüfen.")
	st, body := e.do("POST", "/api/workflows", M{"graph": g, "author": "user:peter", "reason": "Neuer Dokumententyp Lieferschein."})
	if st != 201 || body["version"].(float64) != 1 {
		t.Fatalf("create: %d %v", st, body)
	}
	st, body = e.do("POST", "/api/workflows", M{"graph": g, "author": "user:peter", "reason": "Neuer Dokumententyp Lieferschein."})
	if st != 409 {
		t.Fatalf("doppelt: %d %v", st, body)
	}
}
